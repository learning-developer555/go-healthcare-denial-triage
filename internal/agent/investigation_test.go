package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/casestore"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
)

type modelFunc func(context.Context, []Message, []Tool, json.RawMessage) (Message, error)

func (m modelFunc) Chat(ctx context.Context, messages []Message, tools []Tool, format json.RawMessage) (Message, error) {
	return m(ctx, messages, tools, format)
}

func TestInvestigationEvidenceRules(t *testing.T) {
	const (
		claimID = "claim_line:CL-102"
		remitID = "remittance_line:REM-102"
		authID  = "authorization:AUTH-102"
	)
	for _, tc := range []struct {
		name      string
		tools     []string
		finding   string
		citations []string
		wantError bool
	}{
		{"grounded authorization", []string{"get_claim", "get_remittance", "find_authorizations"}, authorizationFound, []string{claimID, remitID, authID}, false},
		{"Go attaches retrieved baseline records", []string{"get_claim", "get_remittance", "find_authorizations"}, authorizationFound, []string{authID}, false},
		{"existing authorization was not retrieved", []string{"get_claim", "get_remittance"}, authorizationFound, []string{claimID, remitID, authID}, true},
		{"invented citation", []string{"get_remittance"}, insufficient, []string{"remittance_line:FAKE"}, true},
		{"agent skipped baseline claim lookup", []string{"get_remittance", "find_authorizations"}, authorizationFound, []string{remitID, authID}, false},
		{"abstains when supporting evidence is missing", []string{"get_claim", "get_remittance"}, insufficient, []string{claimID, remitID}, false},
		{"invalid tool", []string{"resolve_case"}, insufficient, []string{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			callCount := 0
			model := modelFunc(func(_ context.Context, history []Message, tools []Tool, schema json.RawMessage) (Message, error) {
				callCount++
				if callCount == 1 {
					var calls []ToolCall
					for _, tool := range tc.tools {
						calls = append(calls, namedCall(tool))
					}
					return Message{ToolCalls: calls}, nil
				}
				if len(tools) != 0 {
					return Message{Content: "This model prose is ignored."}, nil
				}
				if len(schema) == 0 || len(history) < 4 {
					t.Fatal("structured finding was not given the tool results")
				}
				response, err := json.Marshal(finding{Kind: tc.finding, EvidenceIDs: tc.citations})
				return Message{Content: string(response)}, err
			})
			result, err := New(model).Investigate(context.Background(), exampleCase())
			if tc.wantError {
				if !errors.Is(err, ErrInvalidFinding) {
					t.Fatalf("expected rejected model finding, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantCitations := len(tc.citations)
			if tc.finding == authorizationFound {
				wantCitations = 3
			}
			expectedTools := slices.Clone(tc.tools)
			for _, baseline := range []string{"get_claim", "get_remittance"} {
				if !slices.Contains(expectedTools, baseline) {
					expectedTools = append(expectedTools, baseline)
				}
			}
			if result.Finding != tc.finding || result.CaseID != "case-REM-102" ||
				len(result.Evidence) != wantCitations || !slices.Equal(result.ToolCalls, expectedTools) {
				t.Fatalf("unexpected investigation: %+v", result)
			}
		})
	}
}

func TestToolsAreCaseScopedAndBounded(t *testing.T) {
	item := exampleCase()
	withID := namedCall("get_claim")
	withID.Function.Arguments = map[string]any{"case_id": "another-case"}
	if _, err := readEvidence(item.EvidenceRecords, withID, nil); !errors.Is(err, ErrInvalidFinding) {
		t.Fatalf("expected injected case ID to be rejected, got %v", err)
	}

	m := modelFunc(func(_ context.Context, _ []Message, _ []Tool, _ json.RawMessage) (Message, error) {
		calls := make([]ToolCall, maxCalls+1)
		for index := range calls {
			calls[index] = namedCall("get_claim")
		}
		return Message{ToolCalls: calls}, nil
	})
	if _, err := New(m).Investigate(context.Background(), item); !errors.Is(err, ErrInvalidFinding) {
		t.Fatalf("expected tool budget to reject the request, got %v", err)
	}
}

func TestNoToolEvidenceAbstains(t *testing.T) {
	m := modelFunc(func(_ context.Context, _ []Message, _ []Tool, _ json.RawMessage) (Message, error) {
		return Message{Content: "I can confidently resolve this case."}, nil
	})
	result, err := New(m).Investigate(context.Background(), exampleCase())
	if err != nil || result.Finding != insufficient || len(result.Evidence) != 0 {
		t.Fatalf("expected ungrounded prose to be discarded, got %+v, %v", result, err)
	}
}

func exampleCase() casestore.CaseDetail {
	return casestore.CaseDetail{
		QueueItem: casestore.QueueItem{Case: triage.Case{
			ID: "case-REM-102", ClaimLineID: "CL-102", RemittanceID: "REM-102", ReasonCode: "DEMO-AUTH",
		}},
		EvidenceRecords: []casestore.EvidenceRecord{
			{Evidence: triage.Evidence{Type: "claim_line", ID: "CL-102"}, Record: json.RawMessage(`{"claim_line_id":"CL-102","authorization_ref":""}`)},
			{Evidence: triage.Evidence{Type: "remittance_line", ID: "REM-102"}, Record: json.RawMessage(`{"remittance_line_id":"REM-102","reason_code":"DEMO-AUTH"}`)},
			{Evidence: triage.Evidence{Type: "authorization", ID: "AUTH-102"}, Record: json.RawMessage(`{"authorization_id":"AUTH-102"}`)},
		},
	}
}

func TestModelDeadlineLeavesNoFinding(t *testing.T) {
	model := modelFunc(func(ctx context.Context, _ []Message, _ []Tool, _ json.RawMessage) (Message, error) {
		<-ctx.Done()
		return Message{}, ctx.Err()
	})
	ctx, cancel := context.WithDeadline(context.Background(), time.Now())
	defer cancel()
	result, err := New(model).Investigate(ctx, exampleCase())
	if !errors.Is(err, context.DeadlineExceeded) || result.Finding != "" {
		t.Fatalf("expected a timeout without a finding, got %+v, %v", result, err)
	}
}
