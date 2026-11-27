package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"uchet-trat/internal/config"
	"uchet-trat/internal/handlers"
	"uchet-trat/internal/repository"
)

func Open(ctx context.Context, cfg config.Config) (http.Handler, func() error, error) {
	repo, err := repository.Open(ctx, cfg.DBPath, cfg.RemoteURL, cfg.RemoteToken)
	if err != nil {
		return nil, nil, err
	}
	handler, err := handlers.New(repo, cfg)
	if err != nil {
		_ = repo.Close()
		return nil, nil, err
	}
	return handler, repo.Close, nil
}

func Run() error {
	vercelEnv := os.Getenv("VERCEL_ENV")
	hosted := os.Getenv("APP_MODE") == "vercel" || vercelEnv == "production" || vercelEnv == "preview"
	cfg, err := config.Load(hosted)
	if err != nil {
		return err
	}
	startup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	handler, closeDB, err := Open(startup, cfg)
	cancel()
	if err != nil {
		return err
	}
	defer closeDB()

	server := &http.Server{
		Addr: ":" + cfg.Port, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errs := make(chan error, 1)
	log.Printf("Учёт личных трат доступен по адресу http://localhost:%s", cfg.Port)
	go func() { errs <- server.ListenAndServe() }()

	select {
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("HTTP-сервер: %w", err)
	case <-signals.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
