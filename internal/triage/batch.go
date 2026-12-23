package triage

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type ClaimLine struct {
	ID               string    `json:"claim_line_id"`
	ClaimID          string    `json:"claim_id"`
	MemberID         string    `json:"member_id"`
	ServiceCode      string    `json:"service_code"`
	ServiceDate      time.Time `json:"service_date"`
	SubmittedCents   int64     `json:"submitted_cents"`
	AuthorizationRef string    `json:"authorization_ref"`
}

type RemittanceLine struct {
	ID          string `json:"remittance_line_id"`
	ClaimLineID string `json:"claim_line_id"`
	Outcome     string `json:"outcome"`
	PaidCents   int64  `json:"paid_cents"`
	ReasonCode  string `json:"reason_code"`
}

type Authorization struct {
	ID          string    `json:"authorization_id"`
	MemberID    string    `json:"member_id"`
	ServiceCode string    `json:"service_code"`
	ValidFrom   time.Time `json:"valid_from"`
	ValidTo     time.Time `json:"valid_to"`
}

type Batch struct {
	Claims         []ClaimLine      `json:"claims"`
	Remittances    []RemittanceLine `json:"remittances"`
	Authorizations []Authorization  `json:"authorizations"`
}

// ReadBatch validates all inputs before any cases are produced.
func ReadBatch(claims, remittances, authorizations io.Reader) (Batch, error) {
	claimLines, err := readRows(claims, "claims", []string{
		"claim_line_id", "claim_id", "member_id", "service_code", "service_date", "submitted_cents", "authorization_ref",
	}, []int{0, 1, 2, 3}, parseClaim)
	if err != nil {
		return Batch{}, err
	}

	remittanceLines, err := readRows(remittances, "remittances", []string{
		"remittance_line_id", "claim_line_id", "outcome", "paid_cents", "reason_code",
	}, []int{0, 1}, parseRemittance)
	if err != nil {
		return Batch{}, err
	}

	authorizationLines, err := readRows(authorizations, "authorizations", []string{
		"authorization_id", "member_id", "service_code", "valid_from", "valid_to",
	}, []int{0, 1, 2}, parseAuthorization)
	if err != nil {
		return Batch{}, err
	}
	return Batch{Claims: claimLines, Remittances: remittanceLines, Authorizations: authorizationLines}, nil
}

func readRows[T any](source io.Reader, name string, expected []string, requiredIDs []int, parse func([]string) (T, error)) ([]T, error) {
	reader := csv.NewReader(source)
	reader.FieldsPerRecord = len(expected)
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("%s header: %w", name, err)
	}
	if !slices.Equal(header, expected) {
		return nil, fmt.Errorf("%s header: expected %s", name, strings.Join(expected, ","))
	}

	seen := make(map[string][]string)
	var result []T
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return result, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		line, _ := reader.FieldPos(0)
		for i := range row {
			if !utf8.ValidString(row[i]) || strings.ContainsRune(row[i], 0) {
				return nil, fmt.Errorf("%s line %d: %s must be valid UTF-8 without null bytes", name, line, expected[i])
			}
			row[i] = strings.TrimSpace(row[i])
		}
		for _, field := range requiredIDs {
			if row[field] == "" || len(row[field]) > 128 {
				return nil, fmt.Errorf("%s line %d: %s must contain 1 to 128 bytes", name, line, expected[field])
			}
		}
		if previous, exists := seen[row[0]]; exists {
			if slices.Equal(previous, row) {
				continue
			}
			return nil, fmt.Errorf("%s line %d: conflicting row for ID %q", name, line, row[0])
		}
		value, err := parse(row)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %w", name, line, err)
		}
		seen[row[0]] = row
		result = append(result, value)
	}
}

func parseClaim(row []string) (ClaimLine, error) {
	date, err := time.Parse(time.DateOnly, row[4])
	if err != nil {
		return ClaimLine{}, fmt.Errorf("service_date must use YYYY-MM-DD")
	}
	amount, err := parseCents(row[5], "submitted_cents")
	if err != nil {
		return ClaimLine{}, err
	}
	if amount == 0 {
		return ClaimLine{}, fmt.Errorf("submitted_cents must be positive")
	}
	return ClaimLine{
		ID: row[0], ClaimID: row[1], MemberID: row[2], ServiceCode: row[3],
		ServiceDate: date, SubmittedCents: amount, AuthorizationRef: row[6],
	}, nil
}

func parseRemittance(row []string) (RemittanceLine, error) {
	amount, err := parseCents(row[3], "paid_cents")
	if err != nil {
		return RemittanceLine{}, err
	}
	switch row[2] {
	case "PAID":
		if amount == 0 {
			return RemittanceLine{}, fmt.Errorf("PAID requires a positive paid_cents")
		}
	case "DENIED":
		if amount != 0 || row[4] == "" {
			return RemittanceLine{}, fmt.Errorf("DENIED requires zero paid_cents and a reason_code")
		}
	case "PARTIAL":
		if amount == 0 || row[4] == "" {
			return RemittanceLine{}, fmt.Errorf("PARTIAL requires positive paid_cents and a reason_code")
		}
	default:
		return RemittanceLine{}, fmt.Errorf("outcome must be PAID, PARTIAL, or DENIED")
	}
	return RemittanceLine{ID: row[0], ClaimLineID: row[1], Outcome: row[2], PaidCents: amount, ReasonCode: row[4]}, nil
}

func parseAuthorization(row []string) (Authorization, error) {
	from, startErr := time.Parse(time.DateOnly, row[3])
	to, endErr := time.Parse(time.DateOnly, row[4])
	if startErr != nil || endErr != nil || to.Before(from) {
		return Authorization{}, fmt.Errorf("authorization requires valid YYYY-MM-DD dates and valid_to on or after valid_from")
	}
	return Authorization{ID: row[0], MemberID: row[1], ServiceCode: row[2], ValidFrom: from, ValidTo: to}, nil
}

func parseCents(raw, field string) (int64, error) {
	amount, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || amount < 0 {
		return 0, fmt.Errorf("%s must be a nonnegative integer in cents", field)
	}
	return amount, nil
}
