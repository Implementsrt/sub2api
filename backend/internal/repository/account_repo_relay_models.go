package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) InitializeRelayModelMapping(ctx context.Context, account *service.Account, mapping map[string]string) error {
	expected, err := json.Marshal(account.Credentials)
	if err != nil {
		return err
	}
	models, err := json.Marshal(mapping)
	if err != nil {
		return err
	}
	result, err := r.sql.ExecContext(ctx, `
		WITH updated AS (
			UPDATE accounts AS a
			SET credentials = credentials || jsonb_build_object('model_mapping', $1::jsonb),
				updated_at = NOW()
			WHERE a.id = $2 AND a.deleted_at IS NULL AND a.platform = $3 AND a.type = 'apikey'
				AND a.credentials = $4::jsonb AND a.proxy_id IS NOT DISTINCT FROM $5
				AND NOT (a.credentials ? 'model_mapping')
			RETURNING a.id
		)
		INSERT INTO scheduler_outbox (event_type, account_id)
		SELECT $6, id FROM updated`, string(models), account.ID, account.Platform, string(expected),
		account.ProxyID, service.SchedulerOutboxEventAccountChanged)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err == nil && count > 0 {
		r.syncSchedulerAccountSnapshotDetached(ctx, account.ID)
	} else if err != nil {
		return err
	}
	return nil
}
