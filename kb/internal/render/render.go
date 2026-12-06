// Package render собирает HTML-шаблоны: общий layout + страница + фрагменты.
package render

import (
	"bytes"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"time"

	"github.com/gin-gonic/gin"

	"knowledgebase/internal/mdown"
)

type Renderer struct {
	pages map[string]*template.Template
}

var funcs = template.FuncMap{
	"date":    func(t time.Time) string { return t.Local().Format("02.01.2006 15:04") },
	"snippet": mdown.Snippet,
	"deref":   func(p *int64) int64 { return *p },
}

func New(fsys fs.FS) (*Renderer, error) {
	files, err := fs.Glob(fsys, "templates/pages/*.html")
	if err != nil {
		return nil, err
	}
	r := &Renderer{pages: map[string]*template.Template{}}
	for _, f := range files {
		t, err := template.New("").Funcs(funcs).ParseFS(fsys,
			"templates/layout.html", "templates/partials/*.html", f)
		if err != nil {
			return nil, err
		}
		r.pages[path.Base(f)] = t
	}
	return r, nil
}

// Page отдаёт страницу целиком, внутри layout.
func (r *Renderer) Page(c *gin.Context, status int, page string, data gin.H) {
	data["Login"] = c.GetString("login")
	data["Role"] = c.GetString("role")
	data["UID"] = c.GetString("uid")
	data["Page"] = page
	r.exec(c, status, page, "layout", data)
}

// Partial отдаёт только именованный фрагмент — для запросов HTMX.
func (r *Renderer) Partial(c *gin.Context, page, block string, data gin.H) {
	r.exec(c, http.StatusOK, page, block, data)
}

func (r *Renderer) exec(c *gin.Context, status int, page, block string, data gin.H) {
	t, ok := r.pages[page]
	if !ok {
		c.String(http.StatusInternalServerError, "шаблон %s не найден", page)
		return
	}
	if data == nil {
		data = gin.H{}
	}
	if _, ok := data["Query"]; !ok {
		data["Query"] = "" // поле поиска в шапке есть на каждой странице
	}
	// сначала в буфер, чтобы при ошибке не отдать половину страницы
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, block, data); err != nil {
		c.String(http.StatusInternalServerError, "ошибка шаблона: %v", err)
		return
	}
	c.Data(status, "text/html; charset=utf-8", buf.Bytes())
}
