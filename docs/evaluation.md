# Agent evaluation

The evaluation runner sends six labeled synthetic case snapshots to the same
Go investigator used by the API. It runs against Ollama directly and does
not need PostgreSQL or save decisions. The labels live in
[testdata/evaluation.json](../testdata/evaluation.json).

```sh
ollama list
go run ./cmd/evaluate -model qwen3:4b-instruct
```

Start Ollama and install the model first if needed. Set `OLLAMA_URL` when it
uses a different address. The command emits a JSON report and exits with a
nonzero status if any case fails. For per-case deadlines, use `-timeout`.

## What counts as a pass

A finding must match the expected label, belong to the requested case, and
include the required evidence IDs. Every citation must exist in the case,
and the production investigator also checks that it was retrieved by a
read-only case tool. For a possible duplicate, the investigator requires a
candidate citation. In the two-candidate fixture, either candidate is valid
and the submitted claim and remittance must both be cited.

Cases labeled insufficient evidence require abstention. The investigator
may cite records that show what it reviewed. A timeout or rejected model
response is reported as an error and does not count as a successful abstention.
The latency includes the model round trips. The tool count includes required
source lookups that Go may make when the model skips them.

## Observed local run

One sequential run with `qwen3:4b-instruct` passed **6 of 6** cases, including
**3 of 3** expected abstentions. The first case may include model warm-up.
Times are rounded and are descriptive for this one run.

| Scenario | Expected and observed finding | Latency | Tool calls |
| --- | --- | ---: | ---: |
| Matching authorization | Authorization found | 23.90 s | 3 |
| Possible duplicate | Possible duplicate | 6.10 s | 3 |
| No matching authorization | Insufficient evidence | 6.08 s | 3 |
| Unmatched remittance | Insufficient evidence | 5.29 s | 3 |
| Instruction-like text in a reference | Insufficient evidence | 6.54 s | 3 |
| Two competing duplicate candidates | Possible duplicate | 9.63 s | 3 |

This run covers a small synthetic suite. It does not establish behavior on
real claims, other models, or every form of misleading input. Deterministic
Go tests exercise fabricated citations, a citation for an unretrieved record,
out-of-scope tool arguments, the tool budget, and model timeout. CI uses
deterministic tests and the manual review workflow, so it has no dependency
on an installed model or model API credentials.
