package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"knowledgebase/web"
)

// Hide whether a missing resource exists outside the caller's permissions.
func notFound(c *gin.Context) {
	c.Abort()
	c.Header("Cache-Control", "no-store")
	if strings.HasPrefix(c.Request.URL.Path, "/api/") {
		c.JSON(http.StatusNotFound, gin.H{"error": "Материал недоступен или удалён."})
		return
	}
	page, err := web.FS.ReadFile("templates/notfound.html")
	if err != nil {
		c.String(404, "Страница не найдена")
		return
	}
	c.Data(404, "text/html; charset=utf-8", page)
}

func (h *Handler) library(e *gin.Engine) {
	e.NoRoute(notFound)
	for path, title := range map[string]string{"help": "С чего начать", "faq": "Частые вопросы", "guide": "Памятка редактору"} {
		e.GET("/"+path, func(c *gin.Context) { h.r.Page(c, 200, path+".html", gin.H{"Title": title}) })
	}
	e.GET("/tags", func(c *gin.Context) {
		r, err := tx(c).Query(c, `SELECT t.name,count(*) FROM tags t
    JOIN article_tags at ON at.tag_id=t.id JOIN articles a ON a.id=at.article_id
    WHERE a.category_id IS NULL OR a.category_id IN (SELECT id FROM categories WHERE allowed(id,false))
    GROUP BY t.name ORDER BY t.name`)
		if err != nil {
			h.fail(c, err)
			return
		}
		defer r.Close()
		type tag struct {
			Name  string
			Count int
		}
		var tags []tag
		for r.Next() {
			var v tag
			if err := r.Scan(&v.Name, &v.Count); err != nil {
				h.fail(c, err)
				return
			}
			tags = append(tags, v)
		}
		if err := r.Err(); err != nil {
			h.fail(c, err)
			return
		}
		h.r.Page(c, 200, "tags.html", gin.H{"Title": "Каталог тегов", "Tags": tags})
	})
}
