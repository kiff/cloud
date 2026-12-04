-- A stated rate for one account, set in /ops (row 33.7): a percentage off the
-- plan, the packs, or both, until an end date. Never a code: Stripe holds one
-- coupon per rate, and no promotion code is ever made for it.
CREATE TABLE IF NOT EXISTS cloud_meta.billing_discounts (
    id          text PRIMARY KEY,
    tenant_id   text NOT NULL REFERENCES cloud_meta.tenants(id) ON DELETE CASCADE,
    rate        int  NOT NULL CHECK (rate BETWEEN 5 AND 50 AND rate % 5 = 0),
    covers      text NOT NULL CHECK (covers IN ('plan', 'packs', 'both')),
    starts_at   timestamptz NOT NULL,
    ends_at     timestamptz NOT NULL CHECK (ends_at > starts_at),
    ended_at    timestamptz,
    coupon_id   text NOT NULL DEFAULT '',
    why         text NOT NULL,
    set_by      text NOT NULL
);

-- One rate at a time per account: a second, while one hasn't been ended, is
-- refused by the database, not only by the handler.
CREATE UNIQUE INDEX IF NOT EXISTS billing_discounts_one_open
    ON cloud_meta.billing_discounts (tenant_id) WHERE ended_at IS NULL;
