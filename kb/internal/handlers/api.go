package handlers

import (
	"crypto/rand"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"knowledgebase/internal/repo"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func rows(c *gin.Context, q string, args ...any) {
	r, err := tx(c).Query(c, q, args...)
	if err != nil {
		c.Status(400)
		return
	}
	v, err := pgx.CollectRows(r, pgx.RowToMap)
	if err != nil {
		c.Status(400)
		return
	}
	c.JSON(200, v)
}
func change(c *gin.Context, q string, args ...any) {
	r, err := tx(c).Exec(c, q, args...)
	if err != nil {
		c.Status(400)
		return
	}
	if r.RowsAffected() == 0 {
		c.Status(404)
		return
	}
	c.Status(204)
}
func api(e *gin.Engine, pool *pgxpool.Pool) {
	g := e.Group("/api")
	g.GET("/me", func(c *gin.Context) { c.JSON(200, gin.H{"id": c.GetString("uid"), "role": c.GetString("role")}) })
	g.GET("/tree", func(c *gin.Context) {
		rows(c, `select 'section' kind,id,parent,name,false archived,allowed(id,true) editable from categories where allowed(id,false)
union all select 'article',id,category_id,title,archived,(category_id is null and (select allowed(null,true)) or category_id in(select id from categories where allowed(id,true))) from articles where category_id is null or category_id in(select id from categories where allowed(id,false)) order by name`)
	})
	g.POST("/categories/:id", func(c *gin.Context) {
		id, parent, name := c.Param("id"), c.PostForm("parent"), strings.TrimSpace(c.PostForm("name"))
		if name == "" || len([]rune(name)) > 100 {
			c.Status(400)
			return
		}
		var dest any
		if parent != "" {
			if !yes(c, `with recursive ancestors as(select id,parent from categories where id=$1 union select c.id,c.parent from categories c join ancestors a on a.parent=c.id)
select exists(select from ancestors) and allowed($1,true) and not exists(select from ancestors where id=$2)`, parent, id) {
				c.Status(400)
				return
			}
			dest = parent
		}
		if yes(c, "select exists(select from categories where name=$1 and id<>$2)", name, id) {
			c.JSON(http.StatusConflict, gin.H{"error": duplicateCategory})
			return
		}
		// Moving a subtree changes inherited access. Require permission on every descendant.
		if !yes(c, `with recursive subtree as(select id from categories where id=$1 union select c.id from categories c join subtree s on c.parent=s.id)
select bool_and(allowed(id,true)) from subtree`, id) {
			c.Status(403)
			return
		}
		change(c, "update categories set parent=$2,name=$3 where id=$1", id, dest, name)
	})
	a := g.Group("/articles/:id")
	a.POST("/archive", func(c *gin.Context) {
		change(c, "update articles set archived=$2,updated_at=now() where id=$1", c.Param("id"), c.PostForm("archived"))
	})
	a.GET("/versions", func(c *gin.Context) {
		rows(c, "select * from versions where article=$1 order by id desc", c.Param("id"))
	})
	a.GET("/versions/compare", func(c *gin.Context) {
		rows(c, `select row_to_json(x) as before,row_to_json(y) as after,x.title<>y.title title_changed,x.body<>y.body body_changed,x.tags<>y.tags tags_changed from versions x join versions y on y.article=x.article where x.article=$1 and x.id=$2 and y.id=$3`, c.Param("id"), c.Query("from"), c.Query("to"))
	})
	a.POST("/versions/:version/restore", func(c *gin.Context) {
		id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
		var in repo.ArticleInput
		err := tx(c).QueryRow(c, "select v.title,v.body,v.tags,a.category_id from versions v join articles a on a.id=v.article where a.id=$1 and v.id=$2", id, c.Param("version")).Scan(&in.Title, &in.BodyMD, &in.Tags, &in.CategoryID)
		if err != nil {
			c.Status(404)
			return
		}
		if repo.NewArticles(pool).Update(c, id, in) != nil {
			c.Status(500)
			return
		}
		c.Status(204)
	})
	a.GET("/files", func(c *gin.Context) {
		rows(c, "select id,name,size from attachments where article=$1 order by id", c.Param("id"))
	})
	a.POST("/files", func(c *gin.Context) {
		f, h, err := c.Request.FormFile("file")
		if err != nil {
			c.Status(400)
			return
		}
		defer f.Close()
		if h.Size > 10<<20 {
			c.Status(413)
			return
		}
		b, err := io.ReadAll(f)
		if err != nil {
			c.Status(400)
			return
		}
		key, err := storeBlob(b)
		if err != nil {
			c.Status(500)
			return
		}
		rows(c, "insert into attachments(article,name,blob,size) values($1,$2,$3,$4) returning id", c.Param("id"), h.Filename, key, len(b))
	})
	a.GET("/files/:file", func(c *gin.Context) {
		var name string
		var key string
		if tx(c).QueryRow(c, "select name,blob from attachments where article=$1 and id=$2", c.Param("id"), c.Param("file")).Scan(&name, &key) != nil {
			c.Status(404)
			return
		}
		b, err := os.ReadFile(filepath.Join(folder(), key))
		if err != nil {
			c.Status(500)
			return
		}
		kind := http.DetectContentType(b)
		switch kind {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			kind = "application/octet-stream"
			c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		}
		c.Data(200, kind, b)
	})
	a.POST("/files/:file/delete", func(c *gin.Context) {
		change(c, "delete from attachments where article=$1 and id=$2", c.Param("id"), c.Param("file"))
	})
	admin(g.Group("/admin"))
}
func admin(g *gin.RouterGroup) {
	g.GET("/audit", func(c *gin.Context) {
		rows(c, "select * from audit where id<$1 order by id desc limit 100", c.DefaultQuery("before", "9223372036854775807"))
	})
	g.GET("/users", func(c *gin.Context) { rows(c, "select id,login,role,blocked from users order by id") })
	g.POST("/users", func(c *gin.Context) {
		login, p := strings.TrimSpace(c.PostForm("login")), c.PostForm("password")
		if login == "" || len(login) > 128 || !valid(p) {
			c.Status(400)
			return
		}
		rows(c, "insert into users(login,hash,role) values($1,$2,$3) returning id", login, digest(p, rand.Text()), c.PostForm("role"))
	})
	g.POST("/users/:id", func(c *gin.Context) {
		var hash any
		if p := c.PostForm("password"); p != "" {
			if !valid(p) {
				c.Status(400)
				return
			}
			hash = digest(p, rand.Text())
		}
		id := c.Param("id")
		change(c, `update users set role=coalesce(nullif($2,''),role),blocked=coalesce(nullif($3,'')::boolean,blocked),hash=coalesce($4,hash) where id=$1`, id, c.PostForm("role"), c.PostForm("blocked"), hash)
		if c.Writer.Status() != 204 {
			return
		}
		if !yes(c, "select exists(select from users where role='admin' and not blocked)") {
			c.Status(409)
			return
		}
		if _, err := tx(c).Exec(c, "delete from sessions where uid=$1", id); err != nil {
			c.Status(500)
		}
	})
	g.GET("/access", func(c *gin.Context) {
		rows(c, "select c.id,c.restricted,s.uid,s.level from categories c left join section_access s on s.section=c.id order by c.id")
	})
	g.POST("/categories/:id/restrict", func(c *gin.Context) {
		change(c, "update categories set restricted=$2 where id=$1", c.Param("id"), c.PostForm("restricted"))
	})
	g.POST("/categories/:id/access/:user", func(c *gin.Context) {
		id, u, l := c.Param("id"), c.Param("user"), c.PostForm("level")
		if l == "none" {
			change(c, "delete from section_access where section=$1 and uid=$2", id, u)
			return
		}
		change(c, "insert into section_access values($1,$2,$3) on conflict(section,uid) do update set level=excluded.level", id, u, l)
	})
}
