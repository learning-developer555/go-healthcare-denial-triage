package casestore

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

type Investigation struct {
	ID             int64           `json:"investigation_id"`
	InvestigatedAt time.Time       `json:"investigated_at"`
	Result         json.RawMessage `json:"result"`
}

// SaveInvestigation records a verified suggestion without changing case status.
func (s *Store) SaveInvestigation(ctx context.Context, caseID string, result json.RawMessage) (Investigation, error) {
	record := Investigation{Result: result}
	err := s.db.QueryRow(ctx, `
		INSERT INTO case_investigations (case_id, result)
		VALUES ($1, $2) RETURNING id, investigated_at
	`, caseID, result).Scan(&record.ID, &record.InvestigatedAt)
	if err != nil {
		return Investigation{}, fmt.Errorf("save investigation: %w", err)
	}
	return record, nil
}
