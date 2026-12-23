package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/agent"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/evaluation"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://127.0.0.1:11434"
	}
	path := flag.String("cases", "testdata/evaluation.json", "labeled scenario file")
	model := flag.String("model", "qwen3:4b-instruct", "installed Ollama model")
	timeout := flag.Duration("timeout", 90*time.Second, "deadline per scenario")
	flag.Parse()
	if *timeout <= 0 {
		return errors.New("timeout must be positive")
	}
	file, err := os.Open(*path)
	if err != nil {
		return err
	}
	defer file.Close()

	scenarios, err := evaluation.Load(file)
	if err != nil {
		return fmt.Errorf("read evaluation cases: %w", err)
	}
	provider, err := agent.NewOllama(ollamaURL, *model)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report := evaluation.Run(ctx, agent.New(provider), *model, scenarios, *timeout)
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return err
	}
	if report.Passed != report.Cases {
		return fmt.Errorf("evaluation passed %d/%d cases", report.Passed, report.Cases)
	}
	return nil
}
