# Demo data dictionary

CSVs use the exact headers in the fixtures. Blank lines are ignored, and field
values are trimmed. IDs are case-sensitive. Date fields use `YYYY-MM-DD`.
Money uses integer US cents. Fields are required unless indicated below.

| File | Fields |
| --- | --- |
| `claims.csv` | `claim_line_id` uniquely identifies the submitted line. `claim_id` groups lines on the same claim. `member_id` is a synthetic member identifier. `service_code` is a fictional code. `service_date` is the date of service. `submitted_cents` is positive. `authorization_ref` is the reference transmitted with the claim when present and can be blank. |
| `remittances.csv` | `remittance_line_id` uniquely identifies the payer response line. `claim_line_id` is the submitted reference. `outcome` is `PAID`, `PARTIAL`, or `DENIED`. `paid_cents` is greater than zero for paid and partial lines and zero for denials. `reason_code` is required for partial payments and denials. |
| `authorizations.csv` | `authorization_id` identifies a synthetic administrative record. `member_id` and `service_code` identify who and what it covers. `valid_from` and `valid_to` define an inclusive date range. |

## Matching rules

- Join each remittance to a submitted claim line by exact ID. Keep unmatched
  remittances in the queue and list submitted lines that lack a remittance.
- The synthetic scenarios use a full-payment rule. A paid response equal to the
  submitted amount is counted as a match. A paid response with a different
  amount is flagged for review. In a real claims system, an allowed amount or
  contract adjustment would be required to interpret that difference.
- Denials and partial payments go to review. `DEMO-AUTH` gathers potential
  authorizations for the same member and service on the date of service.
  `DEMO-DUP` gathers claim lines on other submitted claims for the same member,
  service, and date. These records are candidates for review.
- Repeated identical rows are collapsed. A reused ID with different data fails
  validation before a report is emitted. Case IDs are derived from remittance
  line IDs. The CLI generates a fresh deterministic report for each run and
  leaves persistence and cross-batch deduplication to the case API phase.

## Expected fixture outcomes

| Remittance | Expected result | Evidence of interest |
| --- | --- | --- |
| `REM-101` | Exact paid match, no case | `CL-101` |
| `REM-102` | Open authorization denial | `AUTH-102` matches the service date and `CL-102` has no submitted authorization reference |
| `REM-103` | Open possible duplicate denial | `CL-104` matches member, service, and date but belongs to another claim and has a different submitted amount |
| `REM-105` | Open denial with insufficient evidence | One authorization expired and the other covers a different service. Neither is returned as supporting evidence. |
| `REM-106` | Open partial payment | `CL-106` shows 20,000 cents submitted and the remittance shows 13,000 cents paid |
| `REM-107` | Open unmatched remittance | The referenced claim line `CL-999` is missing |
