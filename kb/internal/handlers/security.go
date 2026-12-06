package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
	"net/http"
	"os"
	"strconv"
	"strings"
)

const loginHTML = `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><link rel="stylesheet" href="/static/style.css"><title>Вход · База знаний</title><body><main class="login panel"><a class="brand" href="/"><i></i>База знаний</a><h1>Вход в систему</h1><!--error--><form method="post"><label>Логин<input name="login" autocomplete="username" required autofocus></label><label>Пароль<input name="password" type="password" autocomplete="current-password" required></label><button>Войти →</button></form><p>Для получения доступа обратитесь к администратору.</p></main></body></html>`

func digest(password, salt string) string {
	return salt + hex.EncodeToString(argon2.IDKey([]byte(password), []byte(salt), 2, 19456, 1, 32))
}
func valid(p string) bool      { return len([]rune(p)) >= 12 && len(p) <= 1024 }
func tx(c *gin.Context) pgx.Tx { return c.MustGet("tx").(pgx.Tx) }
func yes(c *gin.Context, q string, args ...any) bool {
	var ok bool
	return tx(c).QueryRow(c, q, args...).Scan(&ok) == nil && ok
}

// Hold the response until the transaction (including deferred snapshots) commits.
type pending struct {
	gin.ResponseWriter
	body bytes.Buffer
	code int
}

func (p *pending) WriteHeader(n int)                 { p.code = n }
func (p *pending) WriteHeaderNow()                   {}
func (p *pending) Status() int                       { return p.code }
func (p *pending) Write(b []byte) (int, error)       { return p.body.Write(b) }
func (p *pending) WriteString(s string) (int, error) { return p.body.WriteString(s) }

func Secure(e *gin.Engine, pool *pgxpool.Pool) error {
	ctx := context.Background()
	var empty bool
	if err := pool.QueryRow(ctx, "select not exists(select from users)").Scan(&empty); err != nil {
		return err
	}
	if empty {
		p := os.Getenv("KB_ADMIN_PASSWORD")
		if !valid(p) {
			return errors.New("set KB_ADMIN_PASSWORD (12+ characters) for first launch")
		}
		if _, err := pool.Exec(ctx, "insert into users(login,hash,role) values('admin',$1,'admin') on conflict do nothing", digest(p, rand.Text())); err != nil {
			return err
		}
	}
	if err := migrateFiles(ctx, pool); err != nil {
		return err
	}
	csrf := http.NewCrossOriginProtection()
	e.Use(func(c *gin.Context) {
		if csrf.Check(c.Request) != nil {
			c.AbortWithStatus(403)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 11<<20)
		path := c.FullPath()
		if path == "/healthz" || path == "" {
			return
		}
		write := c.Request.Method == "POST"
		if write {
			var err error
			if c.ContentType() == "multipart/form-data" {
				err = c.Request.ParseMultipartForm(11 << 20)
			} else {
				err = c.Request.ParseForm()
			}
			if err != nil {
				c.AbortWithStatus(400)
				return
			}
		}
		opts := pgx.TxOptions{}
		if !write {
			opts.IsoLevel = pgx.RepeatableRead
		}
		t, err := pool.BeginTx(c.Request.Context(), opts)
		if err != nil {
			c.AbortWithStatus(500)
			return
		}
		defer t.Rollback(context.Background())
		c.Set("tx", t)
		// Serialize mutations so permission changes and cycle checks cannot race.
		if write {
			if _, err = t.Exec(c, "select pg_advisory_xact_lock(71843)"); err != nil {
				c.AbortWithStatus(500)
				return
			}
		}
		if path != "/login" {
			token, _ := c.Cookie("kb_session")
			key := sha256.Sum256([]byte(token))
			var uid, role, login string
			err = t.QueryRow(c, "select set_config('kb.uid',u.id::text,true),role,u.login from sessions s join users u on u.id=s.uid where token=$1 and expires>clock_timestamp() and not blocked", key[:]).Scan(&uid, &role, &login)
			if err != nil {
				if !errors.Is(err, pgx.ErrNoRows) {
					c.AbortWithStatus(500)
				} else if !write && !strings.HasPrefix(path, "/api/") {
					c.Redirect(303, "/login")
					c.Abort()
				} else {
					c.AbortWithStatus(401)
				}
				return
			}
			c.Set("uid", uid)
			c.Set("role", role)
			c.Set("login", login)
			c.Set("key", key[:])
			edit := write && path != "/logout" || path == "/articles/new" || strings.HasSuffix(path, "/edit") || strings.Contains(path, "/versions")
			if role == "reader" && edit || strings.HasPrefix(path, "/api/admin/") && role != "admin" {
				c.AbortWithStatus(403)
				return
			}
			if strings.Contains(path, "/articles/:id") && !yes(c, "select allowed(category_id,$2) from articles where id=$1", c.Param("id"), edit) {
				notFound(c)
				return
			}
			if strings.Contains(path, "/categories/:id") && !yes(c, "select allowed(id,true) from categories where id=$1", c.Param("id")) {
				notFound(c)
				return
			}
			if path == "/categories/:id/delete" && !yes(c, "select not exists(select from articles where category_id=$1) and not exists(select from categories where parent=$1)", c.Param("id")) {
				c.AbortWithStatus(409)
				return
			}
			if write && (path == "/articles" || path == "/articles/:id") {
				if v := c.PostForm("category_id"); v != "" && v != "0" && !yes(c, "select allowed(id,true) from categories where id=$1", v) {
					c.AbortWithStatus(403)
					return
				}
			}
		}
		w := c.Writer
		p := &pending{ResponseWriter: w, code: 200}
		c.Writer = p
		defer func() { c.Writer = w }()
		c.Next()
		c.Writer = w
		if p.code < 400 {
			if write || path == "/articles/:id" || path == "/api/articles/:id/files/:file" {
				target := c.Request.URL.Path
				if path == "/articles" {
					target = w.Header().Get("Location")
				}
				_, err = t.Exec(c, "insert into audit(uid,action,target) values($1,$2,$3)", c.GetString("uid"), c.Request.Method+" "+path, target)
			}
			if err == nil {
				err = t.Commit(c)
			}
			if err != nil {
				w.Header().Del("Set-Cookie")
				w.Header().Del("Location")
				c.AbortWithStatus(500)
				return
			}
		}
		w.WriteHeader(p.code)
		w.Write(p.body.Bytes())
	})
	e.GET("/login", func(c *gin.Context) {
		c.Data(200, "text/html; charset=utf-8", []byte(loginHTML))
	})
	e.POST("/login", func(c *gin.Context) {
		var hash string
		var uid int64
		err := tx(c).QueryRow(c, "select id,hash from users where login=$1 and not blocked", c.PostForm("login")).Scan(&uid, &hash)
		salt := rand.Text()
		if len(hash) > 64 {
			salt = hash[:len(hash)-64]
		}
		p := c.PostForm("password")
		if !valid(p) || subtle.ConstantTimeCompare([]byte(hash), []byte(digest(p, salt))) != 1 || err != nil {
			c.Data(401, "text/html; charset=utf-8", []byte(strings.Replace(loginHTML, "<!--error-->", "<p class=error>Неверный логин или пароль</p>", 1)))
			return
		}
		token := rand.Text() + rand.Text()
		key := sha256.Sum256([]byte(token))
		old, _ := c.Cookie("kb_session")
		prev := sha256.Sum256([]byte(old))
		if _, err = tx(c).Exec(c, "delete from sessions where expires<=now() or token=$1", prev[:]); err != nil {
			c.Status(500)
			return
		}
		if _, err = tx(c).Exec(c, "insert into sessions(token,uid) values($1,$2)", key[:], uid); err != nil {
			c.Status(500)
			return
		}
		c.Set("uid", strconv.FormatInt(uid, 10))
		cookie(c, token, 43200)
		c.Redirect(303, "/")
	})
	e.POST("/logout", func(c *gin.Context) {
		if _, err := tx(c).Exec(c, "delete from sessions where token=$1", c.MustGet("key")); err != nil {
			c.Status(500)
			return
		}
		cookie(c, "", -1)
		c.Redirect(303, "/login")
	})
	api(e, pool)
	return nil
}
func cookie(c *gin.Context, value string, age int) {
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie("kb_session", value, age, "/", "", os.Getenv("KB_LOCAL_HTTP") != "1", true)
}
