#!/usr/bin/env python3
"""Exercise the manual review workflow on a fresh synthetic demo database."""

import argparse
import json
from urllib.request import Request, urlopen


def send(base, path, method="GET", body=None):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
    with urlopen(Request(base + path, data=data, headers=headers, method=method), timeout=15) as response:
        return response.status, json.load(response)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def smoke(base):
    with urlopen(base + "/", timeout=15) as response:
        require(b"Review queue" in response.read(), "review workspace is missing")
    _, health = send(base, "/health")
    require(health.get("status") == "up", "API not healthy")

    status, imported = send(base, "/api/v1/imports/sample", "POST")
    require(status == 201 and len(imported["report"]["cases"]) == 5, "expected five new demo cases in a fresh database")
    status, replayed = send(base, "/api/v1/imports/sample", "POST")
    require(status == 200 and replayed["replayed"] and replayed["id"] == imported["id"], "sample import did not replay")

    case_path = "/api/v1/cases/case-REM-102"
    _, case = send(base, case_path)
    require(case["status"] == "OPEN" and any(r["id"] == "AUTH-102" for r in case["evidence_records"]),
            "open authorization case lacks its supporting record")
    note = "Verify the authorization reference on the synthetic submission."
    status, decision = send(base, case_path + "/decisions", "POST", {
        "analyst": "smoke-demo",
        "to_status": "NEEDS_REVIEW",
        "note": note,
    })
    require(status == 201 and decision["from_status"] == "OPEN", "analyst decision failed")
    _, reopened = send(base, case_path)
    require(reopened["status"] == "NEEDS_REVIEW" and reopened["decisions"][-1]["note"] == note,
            "status or decision history did not persist")
    print("Smoke test passed: workspace, sample import, replay, case evidence, and persisted analyst decision.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default="http://127.0.0.1:8084")
    smoke(parser.parse_args().url.rstrip("/"))
