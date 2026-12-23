package casestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
)

var (
	ErrNotFound     = errors.New("case not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalidInput = errors.New("invalid input")
)

const (
	StatusOpen        = "OPEN"
	StatusNeedsReview = "NEEDS_REVIEW"
	StatusResolved    = "RESOLVED"
)

type Store struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

type QueueItem struct {
	triage.Case
	ImportID  string    `json:"import_id"`
	CreatedAt time.Time `json:"created_at"`
}

type EvidenceRecord struct {
	triage.Evidence
	Record json.RawMessage `json:"record"`
}

type CaseDetail struct {
	QueueItem
	EvidenceRecords     []EvidenceRecord `json:"evidence_records"`
	Decisions           []Decision       `json:"decisions"`
	LatestInvestigation *Investigation   `json:"latest_investigation,omitempty"`
}

type caseSnapshot struct {
	Case            triage.Case      `json:"case"`
	EvidenceRecords []EvidenceRecord `json:"evidence_records"`
}

type CasePage struct {
	Cases     []QueueItem `json:"cases"`
	NextAfter string      `json:"next_after,omitempty"`
}

func (s *Store) ListCases(ctx context.Context, status, after string, limit int) (CasePage, error) {
	if limit < 1 || limit > 100 {
		return CasePage{}, fmt.Errorf("%w: limit must be between 1 and 100", ErrInvalidInput)
	}
	if status != "" && status != StatusOpen && status != StatusNeedsReview && status != StatusResolved {
		return CasePage{}, fmt.Errorf("%w: unknown case status", ErrInvalidInput)
	}
	rows, err := s.db.Query(ctx, `
		SELECT import_id, created_at, status, snapshot->'case'
		FROM cases
		WHERE id > $1 AND ($2 = '' OR status = $2)
		ORDER BY id
		LIMIT $3
	`, after, status, limit+1)
	if err != nil {
		return CasePage{}, fmt.Errorf("list cases: %w", err)
	}
	defer rows.Close()

	page := CasePage{Cases: []QueueItem{}}
	for rows.Next() {
		var item QueueItem
		var currentStatus string
		if err := rows.Scan(&item.ImportID, &item.CreatedAt, &currentStatus, &item.Case); err != nil {
			return CasePage{}, fmt.Errorf("scan case: %w", err)
		}
		if len(page.Cases) == limit {
			page.NextAfter = page.Cases[len(page.Cases)-1].ID
			break
		}
		item.Status = currentStatus
		page.Cases = append(page.Cases, item)
	}
	if err := rows.Err(); err != nil {
		return CasePage{}, fmt.Errorf("read cases: %w", err)
	}
	return page, nil
}

func (s *Store) GetCase(ctx context.Context, id string) (CaseDetail, error) {
	var item CaseDetail
	var snapshot caseSnapshot
	var currentStatus string
	err := s.db.QueryRow(ctx, `
		SELECT c.import_id, c.created_at, c.status, c.snapshot,
			COALESCE(
				(SELECT jsonb_agg(to_jsonb(d) ORDER BY d.id) FROM case_decisions d WHERE d.case_id = c.id),
				'[]'::jsonb
			),
			(SELECT jsonb_build_object('investigation_id', i.id, 'investigated_at', i.investigated_at, 'result', i.result)
			 FROM case_investigations i WHERE i.case_id = c.id ORDER BY i.id DESC LIMIT 1)
		FROM cases c WHERE c.id = $1
	`, id).Scan(&item.ImportID, &item.CreatedAt, &currentStatus, &snapshot, &item.Decisions, &item.LatestInvestigation)
	if errors.Is(err, pgx.ErrNoRows) {
		return CaseDetail{}, ErrNotFound
	}
	if err != nil {
		return CaseDetail{}, fmt.Errorf("get case: %w", err)
	}
	item.QueueItem.Case = snapshot.Case
	item.Status = currentStatus
	item.EvidenceRecords = snapshot.EvidenceRecords
	return item, nil
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}
