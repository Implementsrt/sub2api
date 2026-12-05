package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Use the probe writer's transaction so rebind/archive/credential changes cannot
// publish a result fetched with an earlier station identity.
func (r *accountRepository) lockRelayBillingGuard(ctx context.Context, accountID int64) error {
	guard := upstreampricing.RelayRateGuardFrom(ctx)
	if guard == nil {
		return nil
	}
	if guard.AccountID != accountID {
		return service.ErrUpstreamBillingProbeIdentityChanged
	}
	rows, err := clientFromContext(ctx, r.client).QueryContext(ctx, `SELECT r.revision, b.remote_key_id, b.key_fingerprint
 FROM fork_relay_bindings b JOIN fork_relay_accounts r ON r.id=b.relay_id AND r.archived_at IS NULL
 WHERE b.account_id=$1 AND r.id=$2 FOR SHARE OF b,r`, accountID, guard.RelayID)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return service.ErrUpstreamBillingProbeIdentityChanged
	}
	var revision int64
	var remoteKeyID, keyFingerprint string
	if err := rows.Scan(&revision, &remoteKeyID, &keyFingerprint); err != nil {
		return err
	}
	if revision != guard.Revision || remoteKeyID != guard.RemoteKeyID || keyFingerprint != guard.KeyFingerprint {
		return service.ErrUpstreamBillingProbeIdentityChanged
	}
	return rows.Err()
}
