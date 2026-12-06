package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"knowledgebase/internal/db"
	"knowledgebase/internal/render"
	"knowledgebase/internal/repo"
	"knowledgebase/web"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	if valid("short") || digest("password", "abc") == digest("password", "def") {
		t.Fatal("password policy")
	}
}
func TestCore(t *testing.T) {
	url := os.Getenv("KB_TEST_DB")
	if url == "" {
		t.Skip("set KB_TEST_DB")
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := pgxpool.New(ctx, url)
	must(err)
	defer root.Close()
	schema := "test_" + strings.ToLower(rand.Text())
	_, err = root.Exec(ctx, "create schema "+schema)
	must(err)
	defer root.Exec(ctx, "drop schema "+schema+" cascade")
	cfg := root.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer p.Close()
	must(db.Migrate(ctx, p))
	gin.SetMode(gin.TestMode)
	e := gin.New()
	pass := rand.Text()
	t.Setenv("KB_ADMIN_PASSWORD", pass)
	t.Setenv("KB_FILES", t.TempDir())
	must(Secure(e, p))
	r, err := render.New(web.FS)
	must(err)
	New(repo.NewArticles(p), repo.NewCategories(p), r).Register(e)
	var session *http.Cookie
	call := func(path, form string, status int) string {
		t.Helper()
		method, kind := "GET", "application/x-www-form-urlencoded"
		if form != "" {
			method = "POST"
		}
		if form == "upload" {
			var b bytes.Buffer
			m := multipart.NewWriter(&b)
			f, err := m.CreateFormFile("file", "note.txt")
			must(err)
			_, err = f.Write([]byte("note"))
			must(err)
			must(m.Close())
			form = b.String()
			kind = m.FormDataContentType()
		}
		q := httptest.NewRequest(method, path, strings.NewReader(form))
		q.Header.Set("Content-Type", kind)
		if session != nil {
			q.AddCookie(session)
		}
		w := httptest.NewRecorder()
		e.ServeHTTP(w, q)
		if w.Code != status {
			t.Fatalf("%s got %d expected %d", path, w.Code, status)
		}
		for _, v := range w.Result().Cookies() {
			session = v
		}
		return w.Body.String()
	}
	has := func(body, s string, want bool) {
		t.Helper()
		if strings.Contains(body, s) != want {
			t.Fatalf("unexpected presence of %q: %s", s, body)
		}
	}
	call("/api/me", "", 401)
	has(call("/missing", "", 404), "Страница не найдена", true)
	has(call("/api/missing", "", 404), "<html", false)
	call("/faq", "", 303)
	call("/login", "login=admin&password="+pass, 303)
	boss := session
	home := call("/", "", 200)
	has(home, "faq-query", true)
	has(home, "Недавно обновлённые", false)
	has(call("/faq", "", 200), "id=\"topics\"", true)
	for route, marker := range map[string]string{"/faq": "faq-query", "/help": "С чего начать", "/guide": "sample-text", "/tags": "Каталог тегов", "/categories": "section-query", "/": "decision-title"} {
		has(call(route, "", 200), marker, true)
	}
	for _, route := range []string{"/articles/999999", "/articles/abc", "/?category=999999", "/404"} {
		has(call(route, "", 404), "Страница не найдена", true)
	}
	call("/api/admin/users/1", "blocked=true", 409)
	call("/api/admin/users", "login=r&role=reader&password="+pass, 200)
	call("/categories", "name=root", 303)
	call("/categories", "name=child", 303)
	duplicate := call("/categories", "name=+root+", 409)
	has(duplicate, duplicateCategory, true)
	has(duplicate, `value="root"`, true)
	has(call("/api/categories/2", "name=root", 409), duplicateCategory, true)
	call("/categories", "name=++", 400)
	var count int
	must(p.QueryRow(ctx, "select count(*) from categories").Scan(&count))
	if count != 2 {
		t.Fatal("unexpected category count", count)
	}
	call("/api/categories/2", "name=child&parent=1", 204)
	call("/api/categories/1", "name=root&parent=2", 400)
	call("/articles", "title=secret&body=инструкция&category_id=2&tags=one", 303)
	call("/articles/1", "title=changed&body=test&category_id=2", 303)
	a := "/api/articles/1/"
	has(call(a+"versions/compare?from=1&to=2", "", 200), "secret", true)
	call(a+"versions/1/restore", "x=1", 204)
	has(call(a+"versions", "", 200), `"id":3`, true)
	has(call("/articles/1", "", 200), "one", true)
	for _, route := range []string{"/?category=2", "/?tag=one"} {
		listing := call(route, "", 200)
		has(listing, "secret", true)
		has(listing, "faq-query", false)
	}
	search := "/search?q=инструкции"
	has(call(search, "", 200), "secret", true)
	call(a+"archive", "archived=true", 204)
	has(call(search, "", 200), "secret", false)
	call(a+"archive", "archived=false", 204)
	call(a+"files", "upload", 200)
	has(call(a+"files/1", "", 200), "note", true)
	has(call("/tags", "", 200), "#one", true)
	call("/api/admin/categories/1/restrict", "restricted=true", 204)
	session = nil
	call("/login", "login=r&password="+pass, 303)
	has(call("/tags", "", 200), "#one", false)
	has(call("/?category=2", "", 404), "Страница не найдена", true)
	reader := session
	home = call("/", "", 200)
	has(home, "<b>r</b> · Читатель", true)
	has(home, "/articles/new", false)
	call("/articles/new", "", 403)
	for _, path := range []string{"/", "/api/tree", search} {
		has(call(path, "", 200), "secret", false)
	}
	call("/articles/1", "", 404)
	call(a+"files/1", "", 404)
	call("/articles/1/delete", "x=1", 403)
	call("/api/admin/users", "", 403)
	session = boss
	call("/api/admin/categories/1/access/2", "level=read", 204)
	session = reader
	call("/articles/1", "", 200)
	session = boss
	call("/api/admin/categories/1/access/2", "level=edit", 204)
	session = reader
	has(call("/articles/1", "", 200), "Редактировать", false)
	call("/articles/1/edit", "", 403)
	call("/articles/1", "title=forbidden&body=test&category_id=2", 403)
	session = boss
	call("/api/admin/categories/1/access/2", "level=read", 204)
	call("/api/admin/users/2", "blocked=true", 204)
	has(call("/api/admin/audit", "", 200), "restore", true)
	session = reader
	call("/api/me", "", 401)
	session = boss
	call("/api/admin/users/2", "role=editor&blocked=false&password="+pass+"2", 204)
	session = nil
	call("/login", "login=r&password="+pass, 401)
	call("/login", "login=r&password="+pass+"2", 303)
	editor := session
	home = call("/", "", 200)
	has(home, "<b>r</b> · Редактор", true)
	has(home, "/articles/new", true)
	call("/articles/new", "", 200)
	call("/articles/1", "title=no&body=test", 404)
	call("/articles", "title=no&body=test&category_id=2", 403)
	session = boss
	call("/api/admin/categories/1/access/2", "level=edit", 204)
	session = editor
	has(call("/articles/1", "", 200), "Редактировать", true)
	call("/articles/1", "title=yes&body=test&category_id=2", 303)
	session = boss
	if os.Getenv("KB_LOAD") == "1" {
		_, err = p.Exec(ctx, `select set_config('kb.uid','1',true); insert into users(login,hash,role) select 'load'||i,'','reader' from generate_series(3,50)i; insert into articles(title,body_md) select 'Документ '||i,repeat('инструкция по монтажу оборудования. ',30) from generate_series(2,5000)i`)
		must(err)
		srv := httptest.NewTLSServer(e)
		defer srv.Close()
		tokens := make([]string, 20)
		for i := range tokens {
			tokens[i] = rand.Text()
			h := sha256.Sum256([]byte(tokens[i]))
			_, err = p.Exec(ctx, "insert into sessions(token,uid) values($1,$2)", h[:], i+3)
			must(err)
		}
		for _, path := range []string{"/search?q=инструкции", "/articles/2"} {
			times := make([]time.Duration, 200)
			var wg sync.WaitGroup
			for i, token := range tokens {
				wg.Go(func() {
					for j := 0; j < 10; j++ {
						req, _ := http.NewRequest("GET", srv.URL+path, nil)
						req.AddCookie(&http.Cookie{Name: "kb_session", Value: token})
						start := time.Now()
						res, err := srv.Client().Do(req)
						if err != nil {
							t.Error(err)
							return
						}
						b, err := io.ReadAll(res.Body)
						res.Body.Close()
						times[i*10+j] = time.Since(start)
						if err != nil || res.StatusCode != 200 || !bytes.Contains(b, []byte("Документ")) {
							t.Error("invalid response")
							return
						}
					}
				})
			}
			wg.Wait()
			sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
			fmt.Println(path, "p95", times[189], "max", times[199])
			if times[189] > time.Second || path == "/articles/2" && times[199] > 500*time.Millisecond {
				t.Error("latency")
			}
		}
	}
	call("/logout", "x=1", 303)
	session = boss
	call("/api/me", "", 401)
}
