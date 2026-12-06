package main

import (
	"context"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"knowledgebase/internal/config"
	"knowledgebase/internal/db"
	"knowledgebase/internal/handlers"
	"knowledgebase/internal/render"
	"knowledgebase/internal/repo"
	"knowledgebase/web"
)

func main() {
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("подключение к БД: %v", err)
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		log.Fatalf("миграции: %v", err)
	}

	renderer, err := render.New(web.FS)
	if err != nil {
		log.Fatalf("шаблоны: %v", err)
	}
	static, err := fs.Sub(web.FS, "static")
	if err != nil {
		log.Fatal(err)
	}

	engine := gin.New()
	engine.Use(gin.Logger(), gin.Recovery())
	engine.StaticFS("/static", http.FS(static))
	if err := handlers.Secure(engine, pool); err != nil {
		log.Fatal(err)
	}
	handlers.New(repo.NewArticles(pool), repo.NewCategories(pool), renderer).Register(engine)

	srv := &http.Server{Addr: cfg.Addr, Handler: engine, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Printf("сервер запущен на %s", cfg.Addr)
		var err error
		if cert := os.Getenv("KB_CERT"); cert != "" {
			err = srv.ListenAndServeTLS(cert, os.Getenv("KB_KEY"))
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("сервер: %v", err)
		}
	}()

	<-ctx.Done() // ждём Ctrl+C и завершаемся аккуратно
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
