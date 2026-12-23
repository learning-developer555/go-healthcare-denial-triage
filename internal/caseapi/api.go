package caseapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/agent"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/casestore"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/caseui"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
	"github.com/learning-developer555/go-healthcare-denial-triage/testdata"
)

const (
	maxImportBytes   = 2 << 20
	maxRowsPerSource = 500
	maxDecisionBytes = 16 << 10
)

func Handler(store *casestore.Store, investigator *agent.Investigator) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "up"})
	})
	mux.HandleFunc("POST /api/v1/imports", func(w http.ResponseWriter, r *http.Request) {
		batch, err := readImport(w, r)
		if err != nil {
			writeError(w, err)
			return
		}
		importBatch(w, r, store, batch)
	})
	mux.HandleFunc("POST /api/v1/imports/sample", func(w http.ResponseWriter, r *http.Request) {
		batch, err := fixtures.SampleBatch()
		if err != nil {
			writeError(w, fmt.Errorf("load sample fixtures: %w", err))
			return
		}
		importBatch(w, r, store, batch)
	})
	mux.HandleFunc("GET /api/v1/cases", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		limit := 25
		if raw := query.Get("limit"); raw != "" {
			var err error
			limit, err = strconv.Atoi(raw)
			if err != nil {
				writeError(w, invalidInput("limit must be an integer"))
				return
			}
		}
		ctx, cancel := operationContext(r)
		defer cancel()
		page, err := store.ListCases(ctx, query.Get("status"), query.Get("after"), limit)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
	mux.HandleFunc("GET /api/v1/cases/{id}", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := operationContext(r)
		defer cancel()
		item, err := store.GetCase(ctx, r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, item)
	})
	mux.HandleFunc("POST /api/v1/cases/{id}/investigations", func(w http.ResponseWriter, r *http.Request) {
		if investigator == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "investigation is disabled; configure OLLAMA_MODEL"})
			return
		}
		ctx, cancel := operationContext(r)
		defer cancel()
		item, err := store.GetCase(ctx, r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		investigationCtx, stop := context.WithTimeout(r.Context(), 90*time.Second)
		defer stop()
		result, err := investigator.Investigate(investigationCtx, item)
		switch {
		case err == nil:
			raw, err := json.Marshal(result)
			if err != nil {
				writeError(w, err)
				return
			}
			saveCtx, finish := operationContext(r)
			defer finish()
			saved, err := store.SaveInvestigation(saveCtx, item.ID, raw)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, struct {
				agent.Result
				ID             int64     `json:"investigation_id"`
				InvestigatedAt time.Time `json:"investigated_at"`
			}{result, saved.ID, saved.InvestigatedAt})
		case errors.Is(err, context.DeadlineExceeded):
			writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": "investigation timed out; the case is available for manual review"})
		case errors.Is(err, agent.ErrInvalidFinding):
			log.Printf("investigate case %q: %v", item.ID, err)
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "investigation failed evidence validation; the case is available for manual review"})
		case errors.Is(err, agent.ErrModelUnavailable):
			log.Printf("investigate case %q: %v", item.ID, err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "investigation model unavailable; the case is available for manual review"})
		default:
			writeError(w, err)
		}
	})
	mux.HandleFunc("POST /api/v1/cases/{id}/decisions", func(w http.ResponseWriter, r *http.Request) {
		var input casestore.DecisionInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDecisionBytes))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeError(w, fmt.Errorf("%w: invalid decision JSON: %w", casestore.ErrInvalidInput, err))
			return
		}
		if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
			writeError(w, fmt.Errorf("%w: expected one decision object", errors.Join(casestore.ErrInvalidInput, err)))
			return
		}
		ctx, cancel := operationContext(r)
		defer cancel()
		decision, err := store.RecordDecision(ctx, r.PathValue("id"), input)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, decision)
	})
	mux.Handle("GET /{$}", caseui.Handler())
	mux.Handle("GET /assets/", caseui.Handler())
	return http.NewCrossOriginProtection().Handler(mux)
}

func importBatch(w http.ResponseWriter, r *http.Request, store *casestore.Store, batch triage.Batch) {
	ctx, cancel := operationContext(r)
	defer cancel()
	result, err := store.ImportBatch(ctx, batch)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, result)
}

func readImport(w http.ResponseWriter, r *http.Request) (triage.Batch, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		return triage.Batch{}, invalidInput("expected multipart/form-data")
	}
	files := make(map[string][]byte, 3)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return triage.Batch{}, fmt.Errorf("%w: read multipart data: %w", casestore.ErrInvalidInput, err)
		}
		name := part.FormName()
		if name != "claims" && name != "remittances" && name != "authorizations" {
			return triage.Batch{}, invalidInput("expected claims, remittances, and authorizations CSV fields")
		}
		if _, exists := files[name]; exists {
			return triage.Batch{}, invalidInput("each CSV field must appear once")
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return triage.Batch{}, fmt.Errorf("%w: read %s CSV: %w", casestore.ErrInvalidInput, name, err)
		}
		files[name] = data
	}
	if len(files) != 3 {
		return triage.Batch{}, invalidInput("all three CSV fields are required")
	}
	batch, err := triage.ReadBatch(bytes.NewReader(files["claims"]),
		bytes.NewReader(files["remittances"]), bytes.NewReader(files["authorizations"]))
	if err != nil {
		return triage.Batch{}, fmt.Errorf("%w: %w", casestore.ErrInvalidInput, err)
	}
	if max(len(batch.Claims), len(batch.Remittances), len(batch.Authorizations)) > maxRowsPerSource {
		return triage.Batch{}, fmt.Errorf("%w: each source may contain at most %d distinct rows", casestore.ErrInvalidInput, maxRowsPerSource)
	}
	return batch, nil
}

func operationContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 10*time.Second)
}

func invalidInput(message string) error {
	return fmt.Errorf("%w: %s", casestore.ErrInvalidInput, message)
}

func writeError(w http.ResponseWriter, err error) {
	var sizeError *http.MaxBytesError
	switch {
	case errors.As(err, &sizeError):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request too large"})
	case errors.Is(err, casestore.ErrInvalidInput):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, casestore.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, casestore.ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, context.DeadlineExceeded):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database operation timed out"})
	default:
		log.Printf("case API: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}
