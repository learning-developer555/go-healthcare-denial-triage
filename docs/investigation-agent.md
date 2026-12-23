# Run the investigation agent

Phase 4 adds optional AI investigation to the same Go case API. It uses
the PostgreSQL evidence already attached to a case. The current API also
requires migration `000002` to save verified findings for analyst review.
DevOps Manager configuration is unchanged.

## Terminal 1 — PostgreSQL and the API

Run these commands from the repository root in VS Code. Open the existing
Ollama app if it is closed, then use `ollama list` to check that
`qwen3:4b-instruct` is installed. Download a local copy with
`ollama pull qwen3:4b-instruct` only if it is missing.

```sh
cd "$HOME/Golang Projects/go-healthcare-denial-triage"
export DATABASE_URL='postgres://triage:local-triage-demo@127.0.0.1:55432/denial_triage?sslmode=disable'

docker compose --env-file .env.example up -d --wait postgres &&
  "$(go env GOPATH)/bin/migrate" -path migrations -database "$DATABASE_URL" up &&
  HTTP_ADDR=127.0.0.1:8083 OLLAMA_MODEL='qwen3:4b-instruct' go run ./cmd/api
```

The API defaults to Ollama at `http://127.0.0.1:11434`. Set `OLLAMA_URL` to
override that address. Leaving `OLLAMA_MODEL` unset disables investigation
while preserving the case API and CLI. Use a free `HTTP_ADDR` if 8083 is in use
and substitute that port in the commands below.

## Terminal 2 — Import and investigate

```sh
cd "$HOME/Golang Projects/go-healthcare-denial-triage"
curl --fail-with-body -sS \
  -F 'claims=@testdata/claims.csv' \
  -F 'remittances=@testdata/remittances.csv' \
  -F 'authorizations=@testdata/authorizations.csv' \
  http://127.0.0.1:8083/api/v1/imports

curl --fail-with-body -sS --max-time 95 -X POST \
  http://127.0.0.1:8083/api/v1/cases/case-REM-102/investigations

curl --fail-with-body -sS --max-time 95 -X POST \
  http://127.0.0.1:8083/api/v1/cases/case-REM-105/investigations

curl --fail-with-body -sS http://127.0.0.1:8083/api/v1/cases/case-REM-102
```

The authorization example should return `authorization_found` and cite
`CL-102`, `REM-102`, and `AUTH-102`. The missing-evidence example should
return `insufficient_evidence`. The possible-duplicate example is
`case-REM-103` and can return `possible_duplicate` with `CL-104` as a
candidate. That finding still calls for analyst review. The API saves verified
findings and returns their investigation IDs. Only an analyst decision can
change the case status.

## What the code verifies

- The model can read the current case's claim, remittance, matching
  authorizations, and possible duplicates. Tools take no arguments and the
  Go service bounds model calls and result sizes. If the model skips a
  submitted claim or remittance lookup, Go retrieves it through the same
  case tools before requesting the finding.
- An Ollama chat loop collects evidence through the tools. A final request
  asks for a structured finding and citation IDs. Go verifies the cited
  records came from that investigation and that positive findings have all
  required evidence types. Go renders the explanation and next action from
  the verified finding. [Ollama tool calling](https://docs.ollama.com/capabilities/tool-calling)
  · [Ollama structured outputs](https://docs.ollama.com/capabilities/structured-outputs)
- Invalid findings, missing model service, and timeouts return a clear error
  or an insufficient-evidence result. Analysts can still open and review any
  case. Investigation never records an analyst decision.

Run `go test -race ./...` for deterministic tests. Set the dedicated
`TEST_DATABASE_URL` from the [case API guide](case-api.md) to also exercise
the persisted queue and the read-only investigation endpoint.
