package evaluation

import (
	"os"
	"strings"
	"testing"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/agent"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
)

func TestLabelsAndScoring(t *testing.T) {
	source, err := os.Open("../../testdata/evaluation.json")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	scenarios, err := Load(source)
	if err != nil || len(scenarios) < 6 {
		t.Fatalf("expected the labeled demo suite, got %d scenarios and %v", len(scenarios), err)
	}

	item := scenarios[0]
	success := agent.Result{CaseID: item.Case.ID, Finding: item.Expected, Evidence: item.Required}
	if outcome := score(item, success, nil); len(outcome.Problems) != 0 {
		t.Fatalf("grounded answer failed: %+v", outcome)
	}

	for _, tc := range []struct {
		name   string
		change func(*agent.Result)
		want   string
	}{
		{"guess", func(r *agent.Result) { r.Finding = abstention }, "finding did not match"},
		{"missing citation", func(r *agent.Result) { r.Evidence = nil }, "missing citation"},
		{"other case citation", func(r *agent.Result) {
			r.Evidence = append(append([]triage.Evidence{}, r.Evidence...), triage.Evidence{Type: "authorization", ID: "AUTH-OTHER"})
		}, "unknown or repeated citation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := success
			tc.change(&result)
			outcome := score(item, result, nil)
			if !strings.Contains(strings.Join(outcome.Problems, " "), tc.want) {
				t.Fatalf("expected problem %q, got %+v", tc.want, outcome)
			}
		})
	}
}
