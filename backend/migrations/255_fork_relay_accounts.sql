-- Shared panel identities and wallets. Existing price versions remain intact.
CREATE TABLE IF NOT EXISTS fork_relay_accounts (
    id BIGSERIAL PRIMARY KEY,
    legacy_account_id BIGINT UNIQUE,
    name TEXT NOT NULL,
    provider TEXT NOT NULL CHECK (provider IN ('newapi','sub2api')),
    base_url TEXT NOT NULL,
    user_id TEXT NOT NULL DEFAULT '',
    credential TEXT NOT NULL,
    recharge_url TEXT NOT NULL DEFAULT '',
    pinned BOOLEAN NOT NULL DEFAULT true,
    sort_order INTEGER NOT NULL DEFAULT 0,
    low_balance TEXT NOT NULL DEFAULT '5',
    revision BIGINT NOT NULL DEFAULT 1,
    wallet_balance TEXT,
    wallet_checked_at TIMESTAMPTZ,
    wallet_attempt_at TIMESTAMPTZ,
    wallet_error TEXT NOT NULL DEFAULT '',
    next_wallet_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    wallet_force BOOLEAN NOT NULL DEFAULT true,
    lease_token TEXT,
    lease_until TIMESTAMPTZ,
    archived_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE IF NOT EXISTS fork_relay_bindings (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    relay_id BIGINT NOT NULL REFERENCES fork_relay_accounts(id),
    remote_key_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS idx_fork_relay_bindings_relay ON fork_relay_bindings(relay_id, account_id);
CREATE TABLE IF NOT EXISTS fork_relay_call_activity (
    account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    last_call_at TIMESTAMPTZ NOT NULL
);
-- A domain does not identify a wallet. Migrate each legacy configuration
-- separately; operators can explicitly rebind accounts sharing one login.
INSERT INTO fork_relay_accounts(legacy_account_id,name,provider,base_url,user_id,credential)
SELECT s.account_id,COALESCE(NULLIF(to_jsonb(a)->>'name',''),'已迁移账号 #' || s.account_id),s.config->>'provider',s.config->>'base_url',
       COALESCE(s.config->>'user_id',''),s.credential
FROM fork_upstream_pricing_sources s JOIN accounts a ON a.id=s.account_id WHERE s.credential<>'' AND a.deleted_at IS NULL
ON CONFLICT(legacy_account_id) DO NOTHING;
INSERT INTO fork_relay_bindings(account_id,relay_id)
SELECT legacy_account_id,id FROM fork_relay_accounts WHERE legacy_account_id IS NOT NULL
ON CONFLICT(account_id) DO NOTHING;
