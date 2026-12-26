package upstreampricing

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"
)

// Wallet checks have their own loop so slow detail downloads cannot delay them.
func (m *Manager) relayWalletLoop() {
	defer m.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		m.relayWalletCycle()
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) relayWalletCycle() {
	m.flushRelayCalls()
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	rows, err := m.Store.DB.QueryContext(ctx, `SELECT id FROM fork_relay_accounts WHERE archived_at IS NULL
 AND (next_wallet_at<=clock_timestamp() OR refresh_after<=clock_timestamp())
 AND (lease_until IS NULL OR lease_until<clock_timestamp()) ORDER BY LEAST(next_wallet_at,refresh_after) LIMIT 20`)
	ids := []int64{}
	if err == nil {
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	cancel()
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, id := range ids {
		if m.ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		workers.Add(1)
		go func(id int64) {
			defer workers.Done()
			defer func() { <-slots }()
			ctx, cancel := context.WithTimeout(m.ctx, 40*time.Second)
			defer cancel()
			_ = m.SyncRelayWallet(ctx, id, false, time.Now())
		}(id)
	}
	workers.Wait()
}

// A wallet is queried once per panel identity, regardless of how many local
// accounts share it. Manual refresh is the explicit exception to idle skipping.
func (m *Manager) SyncRelayWallet(ctx context.Context, id int64, manual bool, now time.Time) error {
	v, err := m.Store.Relay(ctx, id)
	if err != nil {
		return err
	}
	cutoff := v.NextWalletAt.Add(-5 * time.Minute)
	token := randomToken()
	res, err := m.Store.DB.ExecContext(ctx, `UPDATE fork_relay_accounts SET lease_token=$2,lease_until=$3,
 next_wallet_at=$4,wallet_force=false WHERE id=$1 AND archived_at IS NULL AND (lease_until IS NULL OR lease_until<=$5)
 AND (next_wallet_at<=$5 OR refresh_after<=$5 OR $6) AND revision=$7`, id, token, now.Add(time.Minute), now.Add(5*time.Minute), now, manual, v.Revision)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return ErrBusy
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = m.Store.DB.ExecContext(cleanup, `UPDATE fork_relay_accounts SET lease_token=NULL,lease_until=NULL WHERE id=$1 AND lease_token=$2`, id, token)
	}()
	if err := m.renewRelayCredential(ctx, v, token, now); err != nil {
		return err
	}
	if !manual && !v.WalletForce && v.WalletCheckedAt != nil {
		var active bool
		// Query only this cycle's local calls, never "since last success".
		err = m.Store.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM fork_relay_bindings b JOIN accounts local_account ON local_account.id=b.account_id AND local_account.deleted_at IS NULL
 WHERE b.relay_id=$1 AND (EXISTS(SELECT 1 FROM usage_logs u WHERE u.account_id=b.account_id AND u.created_at>$2 AND u.created_at<=$3)
 OR EXISTS(SELECT 1 FROM fork_relay_call_activity a WHERE a.account_id=b.account_id AND a.last_call_at>$2 AND a.last_call_at<=$3)))`, id, cutoff, now).Scan(&active)
		if err != nil {
			return err
		}
		if !active {
			return nil
		}
	}
	c := v.config()
	if err = ValidateConfig(&c); err != nil {
		return err
	}
	if c.Provider == ProviderAIComing {
		return m.syncAIComingWallet(ctx, v, token, now)
	}
	c.Token, err = m.Cipher.Decrypt(v.Credential)
	message := ""
	var balance *string
	if err != nil {
		message = "面板凭证无法解密，请重新保存面板访问令牌"
	} else {
		value, err := m.Remote.wallet(ctx, c)
		if err != nil {
			message, _ = PublicMessage(err)
		} else {
			balance = &value
		}
	}
	if balance != nil {
		// Missing statistics must never prevent publishing a valid wallet balance.
		spendCtx, spendCancel := context.WithTimeout(ctx, 5*time.Second)
		if spent, spendErr := m.Remote.relayTodaySpend(spendCtx, c, now); spendErr == nil {
			_ = m.Store.saveRelayWalletSpend(ctx, *v, token, spent, now)
		}
		spendCancel()
	}
	res, publishErr := m.Store.DB.ExecContext(ctx, `UPDATE fork_relay_accounts SET wallet_balance=COALESCE($3,wallet_balance),
 wallet_checked_at=CASE WHEN $3::text IS NOT NULL THEN $4 ELSE wallet_checked_at END,
 wallet_attempt_at=$4,wallet_error=$5,lease_token=NULL,lease_until=NULL
 WHERE id=$1 AND lease_token=$2 AND revision=$6 AND archived_at IS NULL`, id, token, balance, now, message, v.Revision)
	if publishErr != nil {
		return publishErr
	}
	n, _ = res.RowsAffected()
	if n != 1 {
		return ErrConflict
	}
	if message != "" {
		return safeError(message)
	}
	return nil
}

func (m *Manager) syncAIComingWallet(ctx context.Context, relay *RelayAccount, lease string, now time.Time) error {
	var base, key, identity string
	err := m.Store.DB.QueryRowContext(ctx, `SELECT COALESCE(a.credentials->>'base_url',''),COALESCE(a.credentials->>'api_key',''),COALESCE(`+aiComingWalletKeyIdentity+`,'')`+aiComingWalletBindingsPrefix+`$1`+aiComingWalletBindingsOrder, relay.ID).Scan(&base, &key, &identity)
	if err == nil {
		if _, ok := aiComingGateway(base); !ok {
			err = safeError("绑定账号需要填写 AIComing 官方 Base URL")
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		return safeError("请先绑定 AIComing 调用账号")
	}
	var balance *string
	message := ""
	if err == nil {
		value, fetchErr := m.Remote.aiComingWallet(ctx, relay.BaseURL, key)
		err = fetchErr
		if err == nil {
			balance = &value
		}
	}
	if err != nil {
		message, _ = PublicMessage(err)
	}
	result, err := m.Store.DB.ExecContext(ctx, `UPDATE fork_relay_accounts SET
 wallet_balance=COALESCE($3,CASE WHEN wallet_key_identity=$7 THEN wallet_balance END),
 wallet_checked_at=CASE WHEN $3::text IS NOT NULL THEN $4 WHEN wallet_key_identity=$7 THEN wallet_checked_at END,
 wallet_attempt_at=$4,wallet_error=$5,wallet_key_identity=$7,lease_token=NULL,lease_until=NULL
 WHERE id=$1 AND lease_token=$2 AND revision=$6 AND archived_at IS NULL AND $7=`+currentAIComingWalletIdentity,
		relay.ID, lease, balance, now, message, relay.Revision, identity)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return ErrConflict
	}
	if message != "" {
		return safeError(message)
	}
	return nil
}

// The inference path only records a timestamp in memory. Bounded database
// writes happen on the background loop, never on a model request's latency.
func (m *Manager) MarkRelayCall(accountID int64) {
	if accountID > 0 {
		m.relayCalls.Store(accountID, time.Now())
	}
}
func (m *Manager) flushRelayCalls() {
	ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
	defer cancel()
	m.relayCalls.Range(func(key, value any) bool {
		if ctx.Err() != nil {
			return false
		}
		value, ok := m.relayCalls.LoadAndDelete(key)
		if !ok {
			return true
		}
		_, err := m.Store.DB.ExecContext(ctx, `INSERT INTO fork_relay_call_activity(account_id,last_call_at)
 SELECT $1,$2 WHERE EXISTS(SELECT 1 FROM fork_relay_bindings WHERE account_id=$1)
 ON CONFLICT(account_id) DO UPDATE SET last_call_at=GREATEST(fork_relay_call_activity.last_call_at,EXCLUDED.last_call_at)`, key, value)
		if err != nil {
			m.relayCalls.LoadOrStore(key, value)
		}
		return true
	})
}
