-- Existing station associations also opt into the per-Key periodic runner.
-- Preserve the current multiplier until a verified upstream read succeeds.
WITH changed AS (
    UPDATE accounts a
    SET extra = COALESCE(a.extra, '{}'::jsonb) ||
            CASE WHEN jsonb_typeof(a.extra -> 'upstream_billing_probe') = 'object'
                THEN jsonb_build_object('upstream_billing_probe', (a.extra -> 'upstream_billing_probe') - 'next_probe_at')
                ELSE '{}'::jsonb END ||
            '{"upstream_billing_probe_enabled":true,"upstream_billing_rate_sync_enabled":true}'::jsonb,
        updated_at = NOW()
    WHERE a.deleted_at IS NULL AND a.type = 'apikey'
        AND EXISTS (SELECT 1 FROM fork_relay_bindings b JOIN fork_relay_accounts r ON r.id = b.relay_id
            WHERE b.account_id = a.id AND r.archived_at IS NULL)
    RETURNING a.id
)
INSERT INTO scheduler_outbox(event_type, account_id)
SELECT 'account_changed', id FROM changed;
