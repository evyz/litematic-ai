package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/evyz/litematic-ai/services/api/internal/api"
	"github.com/evyz/litematic-ai/services/api/internal/cache"
	"github.com/evyz/litematic-ai/services/api/internal/files"
	"github.com/evyz/litematic-ai/services/api/internal/keycloak"
	"github.com/evyz/litematic-ai/services/api/internal/queue"
	"github.com/evyz/litematic-ai/services/api/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx)
	if err != nil {
		return err
	}
	db.TestWorld = true
	db.WelcomeTokens = 10000
	if value := os.Getenv("WELCOME_TOKENS"); value != "" {
		if db.WelcomeTokens, err = strconv.ParseInt(value, 10, 64); err != nil || db.WelcomeTokens < 0 {
			return errors.New("WELCOME_TOKENS must be a number of tokens, 0 or more")
		}
	}
	rabbitURL := os.Getenv("RABBITMQ_URL")
	if rabbitURL == "" {
		return errors.New("RABBITMQ_URL is not set")
	}
	keycloakURL, secret := os.Getenv("KEYCLOAK_URL"), os.Getenv("KEYCLOAK_CLIENT_SECRET")
	if keycloakURL == "" || secret == "" {
		return errors.New("KEYCLOAK_URL or KEYCLOAK_CLIENT_SECRET is not set")
	}
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		return errors.New("REDIS_URL is not set")
	}
	redis, err := cache.Open(redisURL)
	if err != nil {
		return err
	}
	bucket, err := files.FromEnv(ctx)
	if err != nil {
		return err
	}
	jobs := queue.New(db, rabbitURL)
	handler := api.New(ctx, db, jobs, keycloak.New(keycloakURL, secret), redis, api.WithFiles(bucket))
	go jobs.Run(ctx)

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("api started", "addr", srv.Addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// Let running requests, such as an import, finish.
	shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return srv.Close()
}
