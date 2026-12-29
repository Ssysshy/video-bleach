package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"video-bleach/apps/backend/internal/config"
	"video-bleach/apps/backend/internal/handler"
	"video-bleach/apps/backend/internal/repository"
	"video-bleach/apps/backend/internal/service"
)

func main() {
	if err := run(); err != nil {
		slog.Error("服务启动失败", "error", err)
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load("../../.env", ".env")
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := repository.Open(cfg.SQLitePath)
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	secrets, err := service.NewSecrets(cfg.Secret)
	if err != nil {
		return err
	}
	pipe := service.NewPipeline(db, cfg, secrets)
	app := handler.New(pipe)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stopped)

	errCh := make(chan error, 1)
	go func() {
		slog.Info("口播洗稿服务已启动", "address", cfg.Addr, "data_dir", cfg.DataDir)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-stopped:
	case err := <-errCh:
		if err != http.ErrServerClosed {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}
