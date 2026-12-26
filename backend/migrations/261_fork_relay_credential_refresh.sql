ALTER TABLE fork_relay_accounts
    ADD COLUMN IF NOT EXISTS refresh_credential text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS refresh_after timestamptz,
    ADD COLUMN IF NOT EXISTS refresh_error text NOT NULL DEFAULT '';
