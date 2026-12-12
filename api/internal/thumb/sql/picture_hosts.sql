-- The hosts a page's pictures came from, as planque's browser saw them load
-- (row 24): each registration names the page's host and up to 10 image
-- hosts, for one account, and lives 30 minutes. KIFF fetches a product's
-- picture only from a host a live registration of the caller's account
-- holds. At most 50 live registrations an account: the oldest goes first.
-- Erased with the account; pruned once expired.
CREATE TABLE IF NOT EXISTS cloud_meta.picture_hosts (
    id          BIGSERIAL   PRIMARY KEY,
    tenant_id   TEXT        NOT NULL,
    page_host   TEXT        NOT NULL,
    hosts       TEXT[]      NOT NULL,
    made_at     TIMESTAMPTZ NOT NULL,
    expires_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS picture_hosts_live ON cloud_meta.picture_hosts (tenant_id, expires_at);
