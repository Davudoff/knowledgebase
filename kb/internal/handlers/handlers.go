// Package handlers — HTTP-обработчики веб-приложения.
package handlers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"knowledgebase/internal/mdown"
	"knowledgebase/internal/render"
	"knowledgebase/internal/repo"
)

type Handler struct {
	articles   *repo.Articles
	categories *repo.Categories
	r          *render.Renderer
}

func New(a *repo.Articles, c *repo.Categories, r *render.Renderer) *Handler {
	return &Handler{articles: a, categories: c, r: r}
}

func (h *Handler) Register(e *gin.Engine) {
	h.library(e)
	e.GET("/", h.index)
	e.GET("/admin", func(c *gin.Context) {
		if c.GetString("role") != "admin" {
			c.Status(403)
			return
		}
		h.r.Page(c, 200, "admin.html", gin.H{"Title": "Управление"})
	})
	e.GET("/search", h.search)

	e.GET("/articles/new", h.newArticle)
	e.POST("/articles", h.createArticle)
	e.GET("/articles/:id", h.showArticle)
	e.GET("/articles/:id/edit", h.editArticle)
	e.POST("/articles/:id", h.updateArticle)
	e.POST("/articles/:id/delete", h.deleteArticle)

	e.GET("/categories", h.listCategories)
	e.POST("/categories", h.createCategory)
	e.POST("/categories/:id/delete", h.deleteCategory)

	e.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
}

// ---------- статьи ----------

func (h *Handler) index(c *gin.Context) {
	f := repo.ListFilter{Tag: strings.TrimSpace(c.Query("tag"))}
	if raw, ok := c.GetQuery("category"); ok {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || !yes(c, "select allowed(id,false) from categories where id=$1", id) {
			notFound(c)
			return
		}
		f.CategoryID = &id
	}
	if f.CategoryID == nil && f.Tag == "" {
		h.r.Page(c, http.StatusOK, "index.html", gin.H{"Title": "Главная"})
		return
	}
	articles, err := h.articles.List(c, f)
	if err != nil {
		h.fail(c, err)
		return
	}
	h.r.Page(c, http.StatusOK, "index.html", gin.H{
		"Title":    "Все статьи",
		"Articles": articles,

		"ActiveCat": f.CategoryID,
		"ActiveTag": f.Tag,
	})
}

func (h *Handler) showArticle(c *gin.Context) {
	a, ok := h.load(c)
	if !ok {
		return
	}
	body, err := mdown.ToHTML(a.BodyMD)
	if err != nil {
		h.fail(c, err)
		return
	}
	h.r.Page(c, http.StatusOK, "article.html", gin.H{"Title": a.Title, "Article": a, "Body": body, "Editable": yes(c, "select allowed(category_id,true) from articles where id=$1", a.ID), "Archived": yes(c, "select archived from articles where id=$1", a.ID)})
}

func (h *Handler) newArticle(c *gin.Context) {
	h.form(c, http.StatusOK, repo.Article{}, "", "")
}

func (h *Handler) editArticle(c *gin.Context) {
	a, ok := h.load(c)
	if !ok {
		return
	}
	h.form(c, http.StatusOK, a, strings.Join(a.Tags, ", "), "")
}

func (h *Handler) createArticle(c *gin.Context) {
	in, msg := readInput(c)
	if msg != "" {
		h.form(c, http.StatusBadRequest, draft(0, in), c.PostForm("tags"), msg)
		return
	}
	id, err := h.articles.Create(c, in)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/articles/"+strconv.FormatInt(id, 10))
}

func (h *Handler) updateArticle(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	in, msg := readInput(c)
	if msg != "" {
		h.form(c, http.StatusBadRequest, draft(id, in), c.PostForm("tags"), msg)
		return
	}
	if err := h.articles.Update(c, id, in); err != nil {
		h.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/articles/"+strconv.FormatInt(id, 10))
}

func (h *Handler) deleteArticle(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	if err := h.articles.Delete(c, id); err != nil {
		h.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/")
}

// ---------- поиск ----------

func (h *Handler) search(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	page, _ := strconv.Atoi(c.Query("page"))
	if page < 1 || page > 1000000 {
		page = 1
	}
	var results []repo.Article
	if q != "" {
		var err error
		if results, err = h.articles.Search(c, q, 31, (page-1)*30); err != nil {
			h.fail(c, err)
			return
		}
	}
	data := gin.H{"Title": "Поиск", "Query": q, "Prev": page - 1, "Next": page + 1, "More": len(results) > 30, "Results": results[:min(len(results), 30)]}
	// HTMX запрашивает только список результатов, без остальной страницы
	if c.GetHeader("HX-Request") == "true" {
		h.r.Partial(c, "search.html", "results", data)
		return
	}
	h.r.Page(c, http.StatusOK, "search.html", data)
}

// ---------- категории ----------

func (h *Handler) listCategories(c *gin.Context) {
	cats, err := h.categories.List(c)
	if err != nil {
		h.fail(c, err)
		return
	}
	h.r.Page(c, http.StatusOK, "categories.html", gin.H{"Title": "Разделы", "Categories": cats})
}

const duplicateCategory = "Раздел с таким названием уже существует. Выберите другое название."

func (h *Handler) createCategory(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))
	status, msg := http.StatusBadRequest, "Введите название длиной от 1 до 100 символов."
	if name != "" && utf8.RuneCountInString(name) <= 100 {
		err := h.categories.Create(c, name)
		switch {
		case err == nil:
			c.Redirect(http.StatusSeeOther, "/categories")
			return
		case errors.Is(err, repo.ErrCategoryExists):
			status, msg = http.StatusConflict, duplicateCategory
		default:
			h.fail(c, err)
			return
		}
	}
	h.r.Page(c, status, "categories.html", gin.H{"Title": "Разделы", "Name": name, "Error": msg})
}

func (h *Handler) deleteCategory(c *gin.Context) {
	id, ok := paramID(c)
	if !ok {
		return
	}
	if err := h.categories.Delete(c, id); err != nil {
		h.fail(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/categories")
}

// ---------- вспомогательное ----------

func (h *Handler) form(c *gin.Context, status int, a repo.Article, tags, msg string) {
	cats, err := h.categories.List(c)
	if err != nil {
		h.fail(c, err)
		return
	}
	title := "Новая статья"
	if a.ID != 0 {
		title = "Редактирование"
	}
	h.r.Page(c, status, "form.html", gin.H{
		"Title": title, "Article": a, "Tags": tags, "Categories": cats, "Error": msg,
	})
}

func (h *Handler) load(c *gin.Context) (repo.Article, bool) {
	id, ok := paramID(c)
	if !ok {
		return repo.Article{}, false
	}
	a, err := h.articles.Get(c, id)
	if errors.Is(err, repo.ErrNotFound) {
		notFound(c)
		return a, false
	}
	if err != nil {
		h.fail(c, err)
		return a, false
	}
	return a, true
}

func (h *Handler) fail(c *gin.Context, err error) {
	if errors.Is(err, repo.ErrNotFound) {
		notFound(c)
		return
	}
	log.Printf("%s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	c.String(http.StatusInternalServerError, "Внутренняя ошибка сервера")
}

func paramID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		notFound(c)
		return 0, false
	}
	return id, true
}

// readInput читает и проверяет поля формы; msg непуст, если данные неверны.
func readInput(c *gin.Context) (in repo.ArticleInput, msg string) {
	in.Title = strings.TrimSpace(c.PostForm("title"))
	in.BodyMD = c.PostForm("body")
	in.Tags = parseTags(c.PostForm("tags"))
	if id, err := strconv.ParseInt(c.PostForm("category_id"), 10, 64); err == nil && id > 0 {
		in.CategoryID = &id
	}
	switch {
	case in.Title == "":
		msg = "Укажите заголовок статьи"
	case utf8.RuneCountInString(in.Title) > 200:
		msg = "Заголовок длиннее 200 символов"
	}
	return in, msg
}

func draft(id int64, in repo.ArticleInput) repo.Article {
	return repo.Article{ID: id, Title: in.Title, BodyMD: in.BodyMD, CategoryID: in.CategoryID}
}

// parseTags разбирает строку «go, postgres, Поиск» в список без повторов.
func parseTags(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(s, ",") {
		t := strings.ToLower(strings.TrimSpace(part))
		if t == "" || utf8.RuneCountInString(t) > 50 || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
