ALTER TABLE fork_relay_accounts
    DROP CONSTRAINT fork_relay_accounts_provider_check,
    ADD CONSTRAINT fork_relay_accounts_provider_check CHECK (provider IN ('newapi','sub2api','aicoming')),
    ADD COLUMN wallet_key_identity TEXT NOT NULL DEFAULT '';
