package main

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/apple-watch-assistant/internal/config"
	"example.com/apple-watch-assistant/internal/httpapi"
	"example.com/apple-watch-assistant/internal/openai"
	"example.com/apple-watch-assistant/internal/repository"
	"example.com/apple-watch-assistant/internal/service"
)

//go:embed web/*
var assets embed.FS

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	c, err := config.Load()
	if err != nil {
		log.Error("configuration", "error", err)
		os.Exit(1)
	}
	store, err := repository.Open(c.DBPath)
	if err != nil {
		log.Error("database", "error", err)
		os.Exit(1)
	}
	defer store.DB.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	svc := service.New(store, openai.New(c.OpenAIKey, c.OpenAIURL, c.RequestTimeout), c, log)
	if err = svc.Start(ctx); err != nil {
		log.Error("workers", "error", err)
		os.Exit(1)
	}
	web, _ := fs.Sub(assets, "web")
	srv := &http.Server{Addr: c.Addr, Handler: httpapi.New(svc, c.APIKey, c.RatePerMinute, log).Handler(http.FileServer(http.FS(web))), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		log.Info("listening", "addr", c.Addr)
		if e := srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			log.Error("server", "error", e)
			cancel()
		}
	}()
	<-ctx.Done()
	stop, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	_ = srv.Shutdown(stop)
	svc.Wait()
	log.Info("stopped")
}
