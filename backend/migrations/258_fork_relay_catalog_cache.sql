-- Public catalog metadata only. Full inference Keys are never cached here.
CREATE TABLE IF NOT EXISTS fork_relay_catalog_cache (
    relay_id BIGINT NOT NULL REFERENCES fork_relay_accounts(id),
    kind TEXT NOT NULL CHECK (kind IN ('keys','groups')),
    page INTEGER NOT NULL DEFAULT 0,
    revision BIGINT NOT NULL,
    document JSONB,
    checked_at TIMESTAMPTZ,
    attempted_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (relay_id, kind, page)
);
