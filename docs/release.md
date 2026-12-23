# Run the portfolio release

The Go API serves the analyst workspace and talks to PostgreSQL. The Compose
`app` profile builds a shared image, waits for PostgreSQL, applies migrations
with a one-shot container, and starts the web app. The app port is bound to
loopback for this synthetic local demo.

## Start from a fresh checkout

With Docker Desktop or Docker Engine with Compose running, enter the
repository root.

```sh
docker compose --env-file .env.example --profile app build app
docker compose --env-file .env.example --profile app up --no-build -d --wait app
```

Open [the analyst workspace](http://127.0.0.1:8084/). If the port is in use,
export `APP_PORT` before startup and use that port in the browser. The sample
credentials in `.env.example` are only for local synthetic data. For a local
password that needs URL encoding, set a complete, correctly encoded
`CONTAINER_DATABASE_URL` with the Compose database hostname `postgres`.

## Demo walkthrough

1. Choose **Import records → Import sample batch**. A fresh database gets five
   cases. A repeat import keeps existing findings and decisions.
2. Open **case-REM-102**. Compare the submitted amount, payer denial, and
   authorization `AUTH-102`. Even with the model disabled, you can read the
   evidence and save a manual decision.
3. To demo AI, run the app with Ollama enabled as described below. Click
   **Investigate case**, then follow the citations back to the source records.
4. Open **case-REM-105** to show what happens when matching authorization
   evidence is missing. Keep it available for manual review.
5. Record a review note on the first case and refresh to show that the
   investigation and analyst decision are saved separately.

### Enable the optional model

On Docker Desktop, try the installed host Ollama model from the app
container. Keep Ollama running on your Mac.

```sh
export OLLAMA_MODEL=qwen3:4b-instruct
docker compose --env-file .env.example --profile app up --no-build -d --wait app
```

The container defaults to `http://host.docker.internal:11434`. If your setup
does not expose a reachable Ollama endpoint to the container, use the
[VS Code run commands](analyst-workspace.md) to run the Go API on the host
instead. Use a different web port or stop the containerized app first.

## Verify and stop

The smoke test writes a review into its target database. Use a fresh synthetic
database, as CI does.

```sh
python3 scripts/smoke.py
docker compose --env-file .env.example --profile app stop
```

Stopping services retains PostgreSQL data. The
[Actions workflow](../.github/workflows/ci.yml) runs Go checks, the
containerized smoke test, and the race-enabled suite against a separate test
database. The [evaluation report](evaluation.md) has the optional live-model
results.
