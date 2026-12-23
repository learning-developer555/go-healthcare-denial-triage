# Case API quickstart

Use synthetic CSVs with the [documented columns](data-dictionary.md). The API
is a local demo. It listens on loopback by default and has no authentication.
The caller supplies the analyst label, so it does not establish user identity.

## Start the services

From the repository root, use Docker Compose and the PostgreSQL-enabled
`golang-migrate` CLI. Use `.env.example` to run the demo without creating a local
`.env`. PostgreSQL uses port `55432` so it can coexist with the file processor.

```sh
docker compose --env-file .env.example up -d --wait postgres
export DATABASE_URL='postgres://triage:local-triage-demo@127.0.0.1:55432/denial_triage?sslmode=disable'
"$(go env GOPATH)/bin/migrate" -path migrations -database "$DATABASE_URL" up
go run ./cmd/api
```

If `migrate` is installed elsewhere, use that path. Override `HTTP_ADDR` to
change the API's default address of `127.0.0.1:8081`.

## Import and review

Run the following in another terminal.

```sh
curl --fail-with-body -sS \
  -F 'claims=@testdata/claims.csv' \
  -F 'remittances=@testdata/remittances.csv' \
  -F 'authorizations=@testdata/authorizations.csv' \
  http://127.0.0.1:8081/api/v1/imports

curl --fail-with-body -sS 'http://127.0.0.1:8081/api/v1/cases?status=OPEN&limit=25'
curl --fail-with-body -sS http://127.0.0.1:8081/api/v1/cases/case-REM-102
```

The first import returns HTTP 201 and the original triage report. Replaying
the same normalized records returns HTTP 200 with `replayed: true` and the
same import ID, even if CSV rows have been reordered. The stored report
represents the original triage outcome. Use the case endpoints to see current
decisions and status. The API accepts up to 2 MiB per import and up to 500
distinct rows per source. A different batch reusing an imported remittance
ID returns HTTP 409 and writes nothing. Replacements and corrections are
outside Phase 3.

To leave the authorization denial for further review:

```sh
curl --fail-with-body -sS -X POST \
  -H 'Content-Type: application/json' \
  -d '{"analyst":"demo-analyst","to_status":"NEEDS_REVIEW","note":"Verify the authorization reference on the submission."}' \
  http://127.0.0.1:8081/api/v1/cases/case-REM-102/decisions
```

A case can go from `OPEN` to `NEEDS_REVIEW` or directly to `RESOLVED`.
A case in `NEEDS_REVIEW` can move to `RESOLVED`. A resolved case is terminal
in this version. Case detail includes source evidence, the latest saved investigation, and the
ordered decision history. Each decision records the supplied analyst label, note, previous
status, next status, and timestamp. A decision may also include an
`investigation_id` from the same case and a `finding_review` of `AGREED` or
`CORRECTED`. The analyst workspace submits these fields for linked reviews.

| Method | Route | Purpose |
| --- | --- | --- |
| GET | `/health` | Check API process liveness |
| POST | `/api/v1/imports` | Import the three multipart CSV fields |
| GET | `/api/v1/cases` | List cases. Optional parameters are `status`, `limit` (1–100), and `after` (the previous page's `next_after`). |
| GET | `/api/v1/cases/:id` | Read a case, its evidence records, and review history |
| POST | `/api/v1/cases/:id/decisions` | Record an analyst decision and transition the case |

For browser-based review, see the [analyst workspace](analyst-workspace.md).
For the optional evidence investigation endpoint, see the
[agent quickstart](investigation-agent.md).

## Run live integration tests

Create the test database once. The integration test creates and cleans up an
isolated schema there. It exercises concurrent imports, replay, overlapping
batch rollback, audit history, and a new API handler and connection pool.

```sh
docker compose --env-file .env.example exec -T postgres createdb -U triage denial_triage_test
export TEST_DATABASE_URL='postgres://triage:local-triage-demo@127.0.0.1:55432/denial_triage_test?sslmode=disable'
go test -race -count=1 ./...
```

To stop PostgreSQL while retaining the data, run
`docker compose --env-file .env.example stop postgres`.
