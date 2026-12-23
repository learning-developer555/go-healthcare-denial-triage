package triage

import (
	"cmp"
	"slices"
)

type Evidence struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type Case struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Status         string     `json:"status"`
	ClaimLineID    string     `json:"claim_line_id"`
	RemittanceID   string     `json:"remittance_line_id"`
	ReasonCode     string     `json:"reason_code,omitempty"`
	PaidCents      int64      `json:"paid_cents"`
	SubmittedCents *int64     `json:"submitted_cents,omitempty"`
	Evidence       []Evidence `json:"evidence"`
}

type Report struct {
	ClaimLinesWithoutRemittance []string `json:"claim_lines_without_remittance"`
	PaidMatches                 int      `json:"paid_matches"`
	Cases                       []Case   `json:"cases"`
}

type memberService struct {
	memberID, serviceCode string
}

type serviceOccurrence struct {
	memberService
	date string
}

// BuildQueue is a pure batch operation. Evidence identifies records an
// analyst can inspect, and every exception stays open until human review.
func BuildQueue(batch Batch) Report {
	claimsByID := make(map[string]ClaimLine, len(batch.Claims))
	claimsByService := make(map[serviceOccurrence][]ClaimLine)
	for _, claim := range batch.Claims {
		claimsByID[claim.ID] = claim
		key := occurrence(claim)
		claimsByService[key] = append(claimsByService[key], claim)
	}
	authByService := make(map[memberService][]Authorization)
	for _, auth := range batch.Authorizations {
		key := memberService{auth.MemberID, auth.ServiceCode}
		authByService[key] = append(authByService[key], auth)
	}

	report := Report{Cases: []Case{}, ClaimLinesWithoutRemittance: []string{}}
	seenClaims := make(map[string]bool, len(batch.Claims))
	for _, remit := range batch.Remittances {
		claim, matched := claimsByID[remit.ClaimLineID]
		if matched {
			seenClaims[claim.ID] = true
			if remit.Outcome == "PAID" && remit.PaidCents == claim.SubmittedCents {
				report.PaidMatches++
				continue
			}
		}

		item := Case{
			ID: "case-" + remit.ID, Status: "OPEN", ClaimLineID: remit.ClaimLineID,
			RemittanceID: remit.ID, ReasonCode: remit.ReasonCode, PaidCents: remit.PaidCents,
			Evidence: []Evidence{{Type: "remittance_line", ID: remit.ID}},
		}
		switch {
		case !matched:
			item.Kind = "unmatched_remittance"
		case remit.Outcome == "DENIED":
			item.Kind = "denial"
		case remit.Outcome == "PARTIAL":
			item.Kind = "partial_payment"
		default:
			item.Kind = "amount_mismatch"
		}

		if matched {
			item.SubmittedCents = &claim.SubmittedCents
			item.Evidence = append(item.Evidence, Evidence{Type: "claim_line", ID: claim.ID})
			switch remit.ReasonCode {
			case "DEMO-AUTH":
				for _, auth := range authByService[occurrence(claim).memberService] {
					if !claim.ServiceDate.Before(auth.ValidFrom) && !claim.ServiceDate.After(auth.ValidTo) {
						item.Evidence = append(item.Evidence, Evidence{Type: "authorization", ID: auth.ID})
					}
				}
			case "DEMO-DUP":
				for _, candidate := range claimsByService[occurrence(claim)] {
					if candidate.ClaimID != claim.ClaimID {
						item.Evidence = append(item.Evidence, Evidence{Type: "possible_duplicate", ID: candidate.ID})
					}
				}
			}
		}
		slices.SortFunc(item.Evidence, func(a, b Evidence) int {
			if order := cmp.Compare(a.Type, b.Type); order != 0 {
				return order
			}
			return cmp.Compare(a.ID, b.ID)
		})
		report.Cases = append(report.Cases, item)
	}

	for _, claim := range batch.Claims {
		if !seenClaims[claim.ID] {
			report.ClaimLinesWithoutRemittance = append(report.ClaimLinesWithoutRemittance, claim.ID)
		}
	}
	slices.Sort(report.ClaimLinesWithoutRemittance)
	slices.SortFunc(report.Cases, func(a, b Case) int { return cmp.Compare(a.ID, b.ID) })
	return report
}

func occurrence(claim ClaimLine) serviceOccurrence {
	return serviceOccurrence{memberService{claim.MemberID, claim.ServiceCode}, claim.ServiceDate.Format("2006-01-02")}
}
