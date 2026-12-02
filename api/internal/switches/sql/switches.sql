-- Kill switches: features KIFF and its services stop at runtime, with no
-- deploy. A row is a switch turned off (or back on) by an operator; no row
-- is a switch on. Each change is also in cloud_meta.operator_audit.
CREATE TABLE IF NOT EXISTS cloud_meta.switches (
    name       TEXT        PRIMARY KEY,
    is_on      BOOLEAN     NOT NULL,
    reason     TEXT        NOT NULL,
    changed_by TEXT        NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL
);
