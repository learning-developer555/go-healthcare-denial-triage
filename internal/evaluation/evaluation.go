package evaluation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/learning-developer555/go-healthcare-denial-triage/internal/agent"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/casestore"
	"github.com/learning-developer555/go-healthcare-denial-triage/internal/triage"
)

const abstention = "insufficient_evidence"

type Scenario struct {
	Name     string               `json:"name"`
	Case     casestore.CaseDetail `json:"case"`
	Expected string               `json:"expected_finding"`
	Required []triage.Evidence    `json:"required_evidence"`
}

type Outcome struct {
	Name      string   `json:"name"`
	Expected  string   `json:"expected_finding"`
	Actual    string   `json:"actual_finding,omitempty"`
	Problems  []string `json:"problems"`
	LatencyMS int64    `json:"latency_ms"`
	ToolCalls int      `json:"tool_calls"`
}

type Report struct {
	Model               string    `json:"model"`
	Cases               int       `json:"cases"`
	Passed              int       `json:"passed"`
	FindingMatches      int       `json:"finding_matches"`
	ExpectedAbstentions int       `json:"expected_abstentions"`
	CorrectAbstentions  int       `json:"correct_abstentions"`
	Outcomes            []Outcome `json:"outcomes"`
}

func Load(source io.Reader) ([]Scenario, error) {
	decoder := json.NewDecoder(source)
	decoder.DisallowUnknownFields()
	var scenarios []Scenario
	if err := decoder.Decode(&scenarios); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return nil, fmt.Errorf("expected a single scenario array")
	}

	names := map[string]bool{}
	for _, scenario := range scenarios {
		if scenario.Name == "" || names[scenario.Name] || scenario.Case.ID == "" {
			return nil, fmt.Errorf("each scenario needs a unique name and a case ID")
		}
		names[scenario.Name] = true
		switch scenario.Expected {
		case "authorization_found", "possible_duplicate":
			if len(scenario.Required) == 0 {
				return nil, fmt.Errorf("%q requires evidence labels", scenario.Name)
			}
		case abstention:
		default:
			return nil, fmt.Errorf("%q has an unknown expected finding", scenario.Name)
		}

		available := evidenceSet(scenario)
		if len(available) != len(scenario.Case.EvidenceRecords) {
			return nil, fmt.Errorf("%q contains duplicate source records", scenario.Name)
		}
		for _, required := range scenario.Required {
			if !available[required] {
				return nil, fmt.Errorf("%q requires a record outside its case", scenario.Name)
			}
		}
	}
	if len(scenarios) == 0 {
		return nil, fmt.Errorf("scenario array is empty")
	}
	return scenarios, nil
}

func Run(ctx context.Context, investigator *agent.Investigator, model string, scenarios []Scenario, timeout time.Duration) Report {
	report := Report{Model: model, Cases: len(scenarios), Outcomes: make([]Outcome, 0, len(scenarios))}
	for _, scenario := range scenarios {
		start := time.Now()
		caseCtx, cancel := context.WithTimeout(ctx, timeout)
		result, err := investigator.Investigate(caseCtx, scenario.Case)
		cancel()
		outcome := score(scenario, result, err)
		outcome.LatencyMS = time.Since(start).Milliseconds()
		if len(outcome.Problems) == 0 {
			report.Passed++
		}
		if outcome.Actual == outcome.Expected {
			report.FindingMatches++
		}
		if scenario.Expected == abstention {
			report.ExpectedAbstentions++
			if len(outcome.Problems) == 0 {
				report.CorrectAbstentions++
			}
		}
		report.Outcomes = append(report.Outcomes, outcome)
	}
	return report
}

func score(scenario Scenario, result agent.Result, err error) Outcome {
	outcome := Outcome{
		Name: scenario.Name, Expected: scenario.Expected, Actual: result.Finding,
		Problems: []string{}, ToolCalls: len(result.ToolCalls),
	}
	if err != nil {
		outcome.Problems = append(outcome.Problems, err.Error())
		return outcome
	}
	if result.CaseID != scenario.Case.ID {
		outcome.Problems = append(outcome.Problems, "result case ID did not match the input")
	}
	if result.Finding != scenario.Expected {
		outcome.Problems = append(outcome.Problems, "finding did not match the label")
	}
	available := evidenceSet(scenario)
	cited := map[triage.Evidence]bool{}
	for _, ref := range result.Evidence {
		if !available[ref] || cited[ref] {
			outcome.Problems = append(outcome.Problems, fmt.Sprintf("unknown or repeated citation %s:%s", ref.Type, ref.ID))
		}
		cited[ref] = true
	}
	for _, ref := range scenario.Required {
		if !cited[ref] {
			outcome.Problems = append(outcome.Problems, fmt.Sprintf("missing citation %s:%s", ref.Type, ref.ID))
		}
	}
	return outcome
}

func evidenceSet(scenario Scenario) map[triage.Evidence]bool {
	set := make(map[triage.Evidence]bool, len(scenario.Case.EvidenceRecords))
	for _, record := range scenario.Case.EvidenceRecords {
		set[record.Evidence] = true
	}
	return set
}
