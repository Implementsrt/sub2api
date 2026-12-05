-- A user can supply a complete Key for a panel that only returns masked values.
-- Keep only its fingerprint in the association; the Key stays on accounts.
ALTER TABLE fork_relay_bindings ADD COLUMN IF NOT EXISTS key_fingerprint TEXT NOT NULL DEFAULT '';
