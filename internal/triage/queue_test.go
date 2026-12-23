package triage

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDemoQueue(t *testing.T) {
	openFixture := func(name string) *os.File {
		t.Helper()
		file, err := os.Open("../../testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = file.Close() })
		return file
	}
	batch, err := ReadBatch(openFixture("claims.csv"), openFixture("remittances.csv"), openFixture("authorizations.csv"))
	if err != nil {
		t.Fatal(err)
	}

	report := BuildQueue(batch)
	if report.PaidMatches != 1 || !slices.Equal(report.ClaimLinesWithoutRemittance, []string{"CL-104"}) {
		t.Fatalf("unexpected paid matches or claims without a remittance: %+v", report)
	}
	scenarios := []struct {
		id       string
		kind     string
		evidence []Evidence
	}{
		{"case-REM-102", "denial", []Evidence{{"authorization", "AUTH-102"}, {"claim_line", "CL-102"}, {"remittance_line", "REM-102"}}},
		{"case-REM-103", "denial", []Evidence{{"claim_line", "CL-103"}, {"possible_duplicate", "CL-104"}, {"remittance_line", "REM-103"}}},
		{"case-REM-105", "denial", []Evidence{{"claim_line", "CL-105"}, {"remittance_line", "REM-105"}}},
		{"case-REM-106", "partial_payment", []Evidence{{"claim_line", "CL-106"}, {"remittance_line", "REM-106"}}},
		{"case-REM-107", "unmatched_remittance", []Evidence{{"remittance_line", "REM-107"}}},
	}
	if len(report.Cases) != len(scenarios) {
		t.Fatalf("got %d cases, want %d", len(report.Cases), len(scenarios))
	}
	for i, scenario := range scenarios {
		item := report.Cases[i]
		if item.ID != scenario.id || item.Kind != scenario.kind || item.Status != "OPEN" ||
			!slices.Equal(item.Evidence, scenario.evidence) {
			t.Errorf("unexpected case at index %d: %+v", i, item)
		}
	}

	slices.Reverse(batch.Claims)
	slices.Reverse(batch.Remittances)
	slices.Reverse(batch.Authorizations)
	if got := BuildQueue(batch); !reflect.DeepEqual(got, report) {
		t.Fatal("changing row order changed the queue")
	}
}

func TestReadBatchRemittanceDuplicatesAndValidation(t *testing.T) {
	const claims = "claim_line_id,claim_id,member_id,service_code,service_date,submitted_cents,authorization_ref\nCL-1,C-1,M-1,SVC-A,2026-01-10,10000,\n"
	const remittances = "remittance_line_id,claim_line_id,outcome,paid_cents,reason_code\n"
	const auth = "authorization_id,member_id,service_code,valid_from,valid_to\n"
	const denial = "REM-1,CL-1,DENIED,0,DEMO-AUTH\n"

	for _, tc := range []struct {
		name    string
		rows    string
		wantErr string
	}{
		{name: "identical duplicate", rows: denial + denial},
		{name: "conflicting duplicate", rows: denial + "REM-1,CL-1,PAID,10000,\n", wantErr: "remittances line 3: conflicting row"},
		{name: "invalid amount", rows: "REM-1,CL-1,PAID,100.00,\n", wantErr: "remittances line 2: paid_cents"},
		{name: "denial missing reason", rows: "REM-1,CL-1,DENIED,0,\n", wantErr: "remittances line 2: DENIED requires"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch, err := ReadBatch(strings.NewReader(claims), strings.NewReader(remittances+tc.rows), strings.NewReader(auth))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want an error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if report := BuildQueue(batch); len(report.Cases) != 1 {
				t.Fatalf("duplicate source line created multiple cases: %+v", report)
			}
		})
	}
}

func TestPaidAmountMismatchRemainsOpen(t *testing.T) {
	report := BuildQueue(Batch{
		Claims:      []ClaimLine{{ID: "CL-1", SubmittedCents: 10000}},
		Remittances: []RemittanceLine{{ID: "REM-1", ClaimLineID: "CL-1", Outcome: "PAID", PaidCents: 9000}},
	})
	if len(report.Cases) != 1 || report.PaidMatches != 0 || report.Cases[0].Kind != "amount_mismatch" ||
		report.Cases[0].Status != "OPEN" || report.Cases[0].SubmittedCents == nil || *report.Cases[0].SubmittedCents != 10000 {
		t.Fatalf("unexpected mismatch report: %+v", report)
	}
}
