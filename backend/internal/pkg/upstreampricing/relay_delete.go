package upstreampricing

import (
	"context"
	"database/sql"
	"errors"
)

// DeleteRelay removes an unused panel login and its cached wallet/catalog data.
// Per-account pricing and historical usage belong to the local Key accounts.
func (s *Store) DeleteRelay(ctx context.Context, id, revision int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// BindRelay locks this same row, so a new binding cannot slip past the check.
	var currentRevision int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM fork_relay_accounts WHERE id=$1 AND archived_at IS NULL FOR UPDATE`, id).Scan(&currentRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return safeError("中转站账号不存在或已删除")
	}
	if err != nil {
		return err
	}
	if currentRevision != revision {
		return ErrConflict
	}
	var bound bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM fork_relay_bindings b JOIN accounts a ON a.id=b.account_id WHERE b.relay_id=$1 AND a.deleted_at IS NULL)`, id).Scan(&bound); err != nil {
		return err
	}
	if bound {
		return safeError("请先解除全部 Key 绑定后再删除中转站账号")
	}
	// Only bindings to already deleted local accounts can remain at this point.
	for _, statement := range []string{
		`DELETE FROM fork_relay_bindings WHERE relay_id=$1`,
		`DELETE FROM fork_relay_catalog_cache WHERE relay_id=$1`,
		`DELETE FROM fork_relay_wallet_spend WHERE relay_id=$1`,
		`DELETE FROM fork_relay_accounts WHERE id=$1`,
	} {
		if _, err = tx.ExecContext(ctx, statement, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
