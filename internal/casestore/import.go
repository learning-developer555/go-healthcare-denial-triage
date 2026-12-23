package casestore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
)

type ImportResult struct {
	ID       string        `json:"id"`
	Replayed bool          `json:"replayed"`
	Report   triage.Report `json:"report"`
}

// ImportBatch stores the validated batch, cases and evidence in one transaction.
// Reordering source rows does not change the batch identity.
func (s *Store) ImportBatch(ctx context.Context, batch triage.Batch) (ImportResult, error) {
	if len(batch.Remittances) == 0 {
		return ImportResult{}, fmt.Errorf("%w: at least one remittance is required", ErrInvalidInput)
	}
	batch = sortedBatch(batch)
	source, err := json.Marshal(batch)
	if err != nil {
		return ImportResult{}, fmt.Errorf("encode source batch: %w", err)
	}
	digest := sha256.Sum256(source)
	result := ImportResult{ID: hex.EncodeToString(digest[:]), Report: triage.BuildQueue(batch)}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return ImportResult{}, fmt.Errorf("begin import: %w", err)
	}
	defer rollback(tx)

	tag, err := tx.Exec(ctx, `
		INSERT INTO imports (id, source, report) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO NOTHING
	`, result.ID, source, result.Report)
	if err != nil {
		return ImportResult{}, fmt.Errorf("insert batch: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if err := tx.QueryRow(ctx, "SELECT report FROM imports WHERE id = $1", result.ID).Scan(&result.Report); err != nil {
			return ImportResult{}, fmt.Errorf("read existing import: %w", err)
		}
		result.Replayed = true
		return result, nil
	}

	for _, remit := range batch.Remittances {
		tag, err := tx.Exec(ctx, `
			INSERT INTO imported_remittances (id, import_id) VALUES ($1, $2)
			ON CONFLICT (id) DO NOTHING
		`, remit.ID, result.ID)
		if err != nil {
			return ImportResult{}, fmt.Errorf("record remittance: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ImportResult{}, fmt.Errorf("%w: remittance %q belongs to another import", ErrConflict, remit.ID)
		}
	}

	evidence := indexEvidence(batch)
	for _, item := range result.Report.Cases {
		snapshot := caseSnapshot{Case: item, EvidenceRecords: make([]EvidenceRecord, 0, len(item.Evidence))}
		for _, ref := range item.Evidence {
			record, ok := evidence[ref]
			if !ok {
				return ImportResult{}, fmt.Errorf("missing source evidence for case %q", item.ID)
			}
			raw, err := json.Marshal(record)
			if err != nil {
				return ImportResult{}, fmt.Errorf("encode evidence record: %w", err)
			}
			snapshot.EvidenceRecords = append(snapshot.EvidenceRecords, EvidenceRecord{Evidence: ref, Record: raw})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cases (id, import_id, snapshot) VALUES ($1, $2, $3)`,
			item.ID, result.ID, snapshot); err != nil {
			return ImportResult{}, fmt.Errorf("insert case: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ImportResult{}, fmt.Errorf("commit import: %w", err)
	}
	return result, nil
}

func sortedBatch(batch triage.Batch) triage.Batch {
	batch.Claims = slices.Clone(batch.Claims)
	batch.Remittances = slices.Clone(batch.Remittances)
	batch.Authorizations = slices.Clone(batch.Authorizations)
	slices.SortFunc(batch.Claims, func(a, b triage.ClaimLine) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(batch.Remittances, func(a, b triage.RemittanceLine) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(batch.Authorizations, func(a, b triage.Authorization) int { return strings.Compare(a.ID, b.ID) })
	return batch
}

func indexEvidence(batch triage.Batch) map[triage.Evidence]any {
	evidence := make(map[triage.Evidence]any)
	for _, claim := range batch.Claims {
		evidence[triage.Evidence{Type: "claim_line", ID: claim.ID}] = claim
		evidence[triage.Evidence{Type: "possible_duplicate", ID: claim.ID}] = claim
	}
	for _, remit := range batch.Remittances {
		evidence[triage.Evidence{Type: "remittance_line", ID: remit.ID}] = remit
	}
	for _, auth := range batch.Authorizations {
		evidence[triage.Evidence{Type: "authorization", ID: auth.ID}] = auth
	}
	return evidence
}
