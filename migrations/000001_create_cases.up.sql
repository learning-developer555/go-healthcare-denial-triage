CREATE TABLE imports (
    id TEXT PRIMARY KEY,
    source JSONB NOT NULL,
    report JSONB NOT NULL,
    imported_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE imported_remittances (
    id TEXT PRIMARY KEY,
    import_id TEXT NOT NULL REFERENCES imports(id)
);

CREATE TABLE cases (
    id TEXT PRIMARY KEY,
    import_id TEXT NOT NULL REFERENCES imports(id),
    status TEXT NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'NEEDS_REVIEW', 'RESOLVED')),
    snapshot JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX idx_cases_status_id ON cases (status, id);

CREATE TABLE case_decisions (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id),
    analyst TEXT NOT NULL CHECK (length(analyst) BETWEEN 1 AND 100),
    note TEXT NOT NULL CHECK (length(note) BETWEEN 1 AND 2000),
    from_status TEXT NOT NULL,
    to_status TEXT NOT NULL,
    decided_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK (
        (from_status = 'OPEN' AND to_status IN ('NEEDS_REVIEW', 'RESOLVED'))
        OR (from_status = 'NEEDS_REVIEW' AND to_status = 'RESOLVED')
    )
);

CREATE INDEX idx_case_decisions_case_id ON case_decisions (case_id, id);
