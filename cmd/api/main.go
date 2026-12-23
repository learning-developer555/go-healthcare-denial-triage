package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/agent"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/caseapi"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/casestore"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	db, err := pgxpool.New(startup, dsn)
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	defer db.Close()
	if err := db.Ping(startup); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}

	var investigator *agent.Investigator
	if model := strings.TrimSpace(os.Getenv("OLLAMA_MODEL")); model != "" {
		ollamaURL := os.Getenv("OLLAMA_URL")
		if ollamaURL == "" {
			ollamaURL = "http://127.0.0.1:11434"
		}
		provider, err := agent.NewOllama(ollamaURL, model)
		if err != nil {
			return err
		}
		investigator = agent.New(provider)
		log.Printf("case investigation enabled with model %q", model)
	}

	server := &http.Server{
		Addr: addr, Handler: caseapi.Handler(casestore.New(db), investigator),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 110 * time.Second, IdleTimeout: 60 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("case API listening on %s", addr)
		serverErrors <- server.ListenAndServe()
	}()
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return fmt.Errorf("shutdown case API: %w", err)
		}
		return nil
	}
}
