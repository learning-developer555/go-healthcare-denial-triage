# Project roadmap

The goal is a healthcare billing demo in which an analyst can investigate a
synthetic denial, review the supporting records, and own the final decision.

| Phase | Deliverable | Completion check |
| --- | --- | --- |
| 1. Domain and fixtures | Define the input records and evidence cases. | The documented examples have synthetic inputs, known outcomes, and known source IDs. |
| 2. Deterministic triage | Validate input, match records, and generate a stable review queue from the Go CLI. | Tests cover paid claims, denials, partial payments, unmatched records, duplicate rows, and missing evidence. |
| 3. Case API and storage | Add PostgreSQL migrations, a batch import endpoint, an analyst queue, and audit history. | Repeated imports preserve case identity and decisions survive a restart. |
| 4. Investigation agent | Add a model endpoint and bounded read-only tools for the current case, with structured citations and proposed next actions. | The service rejects citations outside retrieved evidence. Ambiguity and tool errors leave cases available for manual review. |
| 5. Analyst review UI | Show the queue, evidence, agent output, and analyst decision history. | A reviewer can walk through import, investigation, and decision in one demo. |
| 6. Evaluations | Add known-answer cases, grounding and abstention checks, and timeout and misleading-input scenarios. | The evaluation report separates deterministic gates from observed live-model behavior. |
| 7. Portfolio release | Add CI, Compose, a smoke test, and a repeatable public demo. | A fresh checkout reproduces the demo with synthetic data. |

Phases 1 and 2 use only Go and local CSV files. Phase 3 adds a dedicated
PostgreSQL service and case API. See the [API quickstart](case-api.md) to try
the workflow. Phase 4 adds an optional [Ollama investigation endpoint](investigation-agent.md). DevOps Manager
integration can follow once we need a shared way to operate the services.

The final two phases add the [labeled evaluation suite](evaluation.md) and
the [Docker release and demo walkthrough](release.md). The release is scoped
to a reproducible synthetic-data portfolio project.
