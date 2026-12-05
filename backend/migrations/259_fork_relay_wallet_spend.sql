-- Upstream daily actual spend follows the existing activity-gated wallet cycle.
CREATE TABLE IF NOT EXISTS fork_relay_wallet_spend (
    relay_id BIGINT PRIMARY KEY REFERENCES fork_relay_accounts(id),
    identity TEXT NOT NULL,
    day TEXT NOT NULL,
    amount TEXT NOT NULL,
    checked_at TIMESTAMPTZ NOT NULL
);
