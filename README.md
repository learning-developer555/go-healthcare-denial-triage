# Healthcare Claim Denial Triage

A Go application that helps a fictional clinic's billing analyst investigate
denied insurance claims. Import synthetic claims, payer remittances, and
authorization records, then review the source evidence in one workspace.
An optional local AI agent proposes a finding and cites the records it used.
The analyst records the final decision.

## What to look for in the demo

- **Supported finding.** The payer denied a $150 claim related to authorization.
  The agent finds a matching authorization and links it to the submitted claim
  and remittance. The analyst can verify whether the reference was submitted.
- **Insufficient evidence.** Another claim has an authorization-related denial,
  but the available authorizations are expired or cover a different service.
  The agent leaves the case for manual review.
- **Audit trail.** The app saves the investigation separately from the human
  decision. Refreshing the page shows both records and the analyst's note.

## Architecture

```mermaid
flowchart LR
    Files[Synthetic CSVs] --> Match[Go matching and triage]
    Match --> DB[(PostgreSQL)]
    Analyst[Billing analyst] <-->|Review evidence and save decisions| UI[Go analyst workspace]
    UI <-->|Cases and audit history| DB
    UI --> Agent[Investigation tools]
    DB -->|Case-scoped evidence| Agent
    Agent <-->|Tool calls and structured finding| Model[Local Ollama model]
    Agent -->|Verified citations and finding| DB
```

Go matches the records and opens review cases without a model. The model can
request read-only lookups for the selected case. Go checks the citations and
renders the explanation. Only an analyst's decision changes case status.

## Run locally

Start the Docker demo from the repository root.

```sh
docker compose --env-file .env.example --profile app build app
docker compose --env-file .env.example --profile app up --no-build -d --wait app
```

Open [localhost:8084](http://127.0.0.1:8084/) and choose **Import records →
Import sample batch**. This starts in manual-review mode. The
[release guide](docs/release.md) explains how to enable Ollama and walks
through the demo. The [VS Code guide](docs/analyst-workspace.md) covers the
native Go run commands.

For the deterministic CLI, use Go 1.26.1 or newer. The CLI requires no
background services.

```sh
go run ./cmd/triage \
  -claims testdata/claims.csv \
  -remittances testdata/remittances.csv \
  -authorizations testdata/authorizations.csv
```

The sample report includes one paid match, five open cases, and one submitted
claim line with no matching remittance.

## Verification and design notes

- [Agent evaluation](docs/evaluation.md) records a local Ollama run that passed
  six labeled synthetic cases, including three expected abstentions.
- [Case API](docs/case-api.md) documents import replay and decision history.
- [Data dictionary](docs/data-dictionary.md) describes the input records and
  expected outcomes.
- [GitHub Actions](.github/workflows/ci.yml) runs Go checks, PostgreSQL
  integration tests, and a containerized review smoke test.

This is a local portfolio demo. All records, identifiers, and codes are
fictional. Live payer submissions, clinical recommendations, and production
access controls are outside this release.
