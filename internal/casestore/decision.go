package casestore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type Decision struct {
	ID              int64     `json:"id"`
	CaseID          string    `json:"case_id"`
	Analyst         string    `json:"analyst"`
	Note            string    `json:"note"`
	FromStatus      string    `json:"from_status"`
	ToStatus        string    `json:"to_status"`
	DecidedAt       time.Time `json:"decided_at"`
	InvestigationID *int64    `json:"investigation_id,omitempty"`
	FindingReview   string    `json:"finding_review,omitempty"`
}

type DecisionInput struct {
	Analyst         string `json:"analyst"`
	Note            string `json:"note"`
	ToStatus        string `json:"to_status"`
	InvestigationID *int64 `json:"investigation_id,omitempty"`
	FindingReview   string `json:"finding_review,omitempty"`
}

func (s *Store) RecordDecision(ctx context.Context, caseID string, input DecisionInput) (Decision, error) {
	input.Analyst = strings.TrimSpace(input.Analyst)
	input.Note = strings.TrimSpace(input.Note)
	if input.Analyst == "" || utf8.RuneCountInString(input.Analyst) > 100 || strings.ContainsRune(input.Analyst, 0) {
		return Decision{}, fmt.Errorf("%w: analyst must contain 1 to 100 characters and no null bytes", ErrInvalidInput)
	}
	if input.Note == "" || utf8.RuneCountInString(input.Note) > 2000 || strings.ContainsRune(input.Note, 0) {
		return Decision{}, fmt.Errorf("%w: note must contain 1 to 2000 characters and no null bytes", ErrInvalidInput)
	}
	if input.ToStatus != StatusResolved && input.ToStatus != StatusNeedsReview {
		return Decision{}, fmt.Errorf("%w: to_status must be RESOLVED or NEEDS_REVIEW", ErrInvalidInput)
	}
	if input.InvestigationID == nil && input.FindingReview != "" ||
		input.InvestigationID != nil && (*input.InvestigationID <= 0 ||
			(input.FindingReview != "AGREED" && input.FindingReview != "CORRECTED")) {
		return Decision{}, fmt.Errorf("%w: link an investigation with an AGREED or CORRECTED finding review", ErrInvalidInput)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Decision{}, fmt.Errorf("begin decision: %w", err)
	}
	defer rollback(tx)

	decision := Decision{
		CaseID: caseID, Analyst: input.Analyst, Note: input.Note, ToStatus: input.ToStatus,
		InvestigationID: input.InvestigationID, FindingReview: input.FindingReview,
	}
	err = tx.QueryRow(ctx, "SELECT status FROM cases WHERE id = $1 FOR UPDATE", caseID).Scan(&decision.FromStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Decision{}, ErrNotFound
	}
	if err != nil {
		return Decision{}, fmt.Errorf("lock case for decision: %w", err)
	}
	if decision.FromStatus != StatusOpen && !(decision.FromStatus == StatusNeedsReview && input.ToStatus == StatusResolved) {
		return Decision{}, fmt.Errorf("%w: cannot move case from %s to %s", ErrConflict, decision.FromStatus, input.ToStatus)
	}
	if input.InvestigationID != nil {
		var exists bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM case_investigations WHERE case_id = $1 AND id = $2)
		`, caseID, input.InvestigationID).Scan(&exists)
		if err != nil {
			return Decision{}, fmt.Errorf("verify investigation: %w", err)
		}
		if !exists {
			return Decision{}, fmt.Errorf("%w: investigation does not belong to this case", ErrInvalidInput)
		}
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO case_decisions (case_id, analyst, note, from_status, to_status, investigation_id, finding_review)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''))
		RETURNING id, decided_at
	`, caseID, input.Analyst, input.Note, decision.FromStatus, input.ToStatus,
		input.InvestigationID, input.FindingReview).Scan(&decision.ID, &decision.DecidedAt)
	if err != nil {
		return Decision{}, fmt.Errorf("insert decision: %w", err)
	}
	if _, err := tx.Exec(ctx, "UPDATE cases SET status = $2 WHERE id = $1", caseID, input.ToStatus); err != nil {
		return Decision{}, fmt.Errorf("update case status: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Decision{}, fmt.Errorf("commit decision: %w", err)
	}
	return decision, nil
}
