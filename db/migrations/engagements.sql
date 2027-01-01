-- Engagement record: who authorized testing of a client, when it may run, and
-- what it must never touch. A record is not edited. A correction is a new record
-- that supersedes the old one, so the history shows what was in force when.
CREATE TABLE IF NOT EXISTS engagements (
    id              BIGSERIAL PRIMARY KEY,
    company_id      BIGINT NOT NULL REFERENCES companies(id) ON DELETE RESTRICT,
    reference       TEXT NOT NULL,
    basis           TEXT NOT NULL CHECK (basis IN ('signed_document','owned_system')),
    signatory_name  TEXT NOT NULL CHECK (signatory_name <> ''),
    signatory_title TEXT NOT NULL DEFAULT '',
    document_name   TEXT NOT NULL DEFAULT '',
    document_sha256 TEXT NOT NULL DEFAULT '' CHECK (document_sha256 = '' OR document_sha256 ~ '^[0-9a-f]{64}$'),
    signed_on       DATE,
    valid_from      DATE NOT NULL,
    valid_until     DATE NOT NULL,
    timezone        TEXT NOT NULL,
    window_days     INT NOT NULL DEFAULT 127 CHECK (window_days BETWEEN 1 AND 127), -- bit 0 = Sunday
    window_start    INT CHECK (window_start BETWEEN 0 AND 1439), -- minutes after midnight
    window_end      INT CHECK (window_end BETWEEN 0 AND 1439),
    created_by      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at       TIMESTAMPTZ,
    closed_by       TEXT NOT NULL DEFAULT '',
    closed_reason   TEXT NOT NULL DEFAULT '',
    CHECK (valid_until >= valid_from),
    CHECK ((window_start IS NULL) = (window_end IS NULL)),
    CHECK (window_start IS NULL OR window_start <> window_end),
    CHECK (basis = 'owned_system' OR (document_name <> '' AND document_sha256 <> '' AND signed_on IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_engagements_active ON engagements(company_id) WHERE closed_at IS NULL;

-- Exclusions can be added to a record in force, never removed from it.
CREATE TABLE IF NOT EXISTS engagement_exclusions (
    id            BIGSERIAL PRIMARY KEY,
    engagement_id BIGINT NOT NULL REFERENCES engagements(id) ON DELETE RESTRICT,
    kind          TEXT NOT NULL CHECK (kind IN ('exact_domain','domain_suffix','exact_ip','cidr')),
    pattern       TEXT NOT NULL CHECK (pattern <> ''),
    note          TEXT NOT NULL DEFAULT '',
    created_by    TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (engagement_id, kind, pattern)
);

-- Clients whose record governs a task because the task that created it was
-- governed by them. Written from the verified calling task, not from parent_ref,
-- which the model fills in.
CREATE TABLE IF NOT EXISTS engagement_task_companies (
    task_id    BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    company_id BIGINT NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, company_id)
);

-- Append-only. company_id and task_id have no foreign key: the event outlives
-- a deleted task, and a refusal must not stop a client without a record from
-- being deleted.
CREATE TABLE IF NOT EXISTS engagement_events (
    id            BIGSERIAL PRIMARY KEY,
    at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    company_id    BIGINT,
    engagement_id BIGINT REFERENCES engagements(id) ON DELETE RESTRICT,
    task_id       BIGINT,
    event         TEXT NOT NULL,
    actor         TEXT NOT NULL,
    detail        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_engagement_events_company ON engagement_events(company_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_engagement_events_task ON engagement_events(task_id, at) WHERE task_id IS NOT NULL;

CREATE OR REPLACE FUNCTION engagement_keep_history() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'engagements' AND TG_OP = 'UPDATE' THEN
        IF OLD.closed_at IS NULL AND NEW.closed_at IS NOT NULL
           AND to_jsonb(NEW) - 'closed_at' - 'closed_by' - 'closed_reason'
             = to_jsonb(OLD) - 'closed_at' - 'closed_by' - 'closed_reason' THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION '% rows cannot be changed or deleted', TG_TABLE_NAME;
END $$;
DROP TRIGGER IF EXISTS engagements_keep ON engagements;
CREATE TRIGGER engagements_keep BEFORE UPDATE OR DELETE ON engagements
    FOR EACH ROW EXECUTE FUNCTION engagement_keep_history();
DROP TRIGGER IF EXISTS engagement_exclusions_keep ON engagement_exclusions;
CREATE TRIGGER engagement_exclusions_keep BEFORE UPDATE OR DELETE ON engagement_exclusions
    FOR EACH ROW EXECUTE FUNCTION engagement_keep_history();
DROP TRIGGER IF EXISTS engagement_events_keep ON engagement_events;
CREATE TRIGGER engagement_events_keep BEFORE UPDATE OR DELETE ON engagement_events
    FOR EACH ROW EXECUTE FUNCTION engagement_keep_history();
