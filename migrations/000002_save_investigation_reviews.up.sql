CREATE TABLE case_investigations (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id),
    result JSONB NOT NULL CHECK (jsonb_typeof(result) = 'object'),
    investigated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (case_id, id)
);

ALTER TABLE case_decisions
    ADD COLUMN investigation_id BIGINT,
    ADD COLUMN finding_review TEXT,
    ADD CONSTRAINT case_decision_investigation_fk
        FOREIGN KEY (case_id, investigation_id) REFERENCES case_investigations(case_id, id),
    ADD CONSTRAINT case_decision_finding_review_check CHECK (
        (investigation_id IS NULL AND finding_review IS NULL)
        OR (investigation_id IS NOT NULL AND finding_review IS NOT NULL AND finding_review IN ('AGREED', 'CORRECTED'))
    );
