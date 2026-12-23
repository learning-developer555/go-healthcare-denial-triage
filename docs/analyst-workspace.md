# Run the analyst workspace

The workspace is served by the Go case API. There is no separate frontend
server. It uses PostgreSQL to save imports, investigation results, and review
decisions. Ollama is optional, so you can use the queue and review cases
manually if the model is unavailable.

## Start from VS Code

Run these commands in a terminal from the repository root. Open Ollama if
you plan to investigate with AI. The installed demo model is
`qwen3:4b-instruct`.

```sh
cd "$HOME/Golang Projects/go-healthcare-denial-triage"
export DATABASE_URL='postgres://triage:local-triage-demo@127.0.0.1:55432/denial_triage?sslmode=disable'

docker compose --env-file .env.example up -d --wait postgres &&
  "$(go env GOPATH)/bin/migrate" -path migrations -database "$DATABASE_URL" up &&
  HTTP_ADDR=127.0.0.1:8084 OLLAMA_MODEL='qwen3:4b-instruct' go run ./cmd/api
```

Open [the analyst workspace](http://127.0.0.1:8084/) in your browser. If the
default demo API from a previous phase is still running, it can stay on its
original port. The workspace uses `8084` in this example.

## Walk through the demo

1. Choose **Import records** and **Import sample batch**. The bundled fixtures
   produce five open cases in a fresh database. Reimporting preserves every
   existing case, including reviews already recorded.
2. Open **case-REM-102**. Compare the submitted claim, payer response, and
   `AUTH-102` authorization with the demo described in the
   [data dictionary](data-dictionary.md).
3. Click **Investigate case**. The model proposes a finding and the app displays
   links to the records it used. The status stays **Open**.
4. Enter an analyst name, select **Needs review**, and choose **Agree with the
   finding** or **Correct the finding**. Add a note, then click **Save decision**.
   You can also record a manual decision with no link to an AI finding.
5. Refresh the page, locate the case again, and check **Decision history**.
   The finding and the analyst’s decision are separate saved records.

For a second example, investigate **case-REM-105**. This sample has an
authorization-related denial without a matching authorization. The case needs
manual review.

## What changed in Phase 5

- The Go app serves the review workspace and static assets from
  `internal/caseui`. The screen uses the same case API as the CLI examples.
- Migration `000002` adds saved investigations and an optional link from an
  analyst decision to the finding they reviewed. Existing manual decisions
  retain their status and notes. Only a human decision changes case status.
- The demo remains local and uses only synthetic records. The analyst name is
  a caller-supplied label. It does not authenticate the reviewer.

The [case API guide](case-api.md) and [agent guide](investigation-agent.md)
still apply if you prefer to walk through the same flow with curl.
