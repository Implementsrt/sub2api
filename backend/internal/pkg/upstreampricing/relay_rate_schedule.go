package upstreampricing

import "context"

// A newly verified binding makes old unsupported/backoff timers obsolete.
// Keep the last successful rate and snapshot until the runner verifies a new one.
func (s *Store) ScheduleRelayKeyRate(ctx context.Context, relayID, accountID int64) error {
	result, err := s.DB.ExecContext(ctx, `WITH changed AS (
 UPDATE accounts a SET extra=a.extra #- '{upstream_billing_probe,next_probe_at}',updated_at=clock_timestamp()
 WHERE a.id=$2 AND a.deleted_at IS NULL AND a.type='apikey'
 AND a.extra @> '{"upstream_billing_probe_enabled":true,"upstream_billing_rate_sync_enabled":true}'::jsonb
 AND EXISTS(SELECT 1 FROM fork_relay_bindings b JOIN fork_relay_accounts r ON r.id=b.relay_id
 WHERE b.account_id=a.id AND b.relay_id=$1 AND r.archived_at IS NULL)
 RETURNING a.id
 ) INSERT INTO scheduler_outbox(event_type,account_id) SELECT 'account_changed',id FROM changed`, relayID, accountID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrConflict
	}
	return nil
}
