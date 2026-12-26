package upstreampricing

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"time"
)

type RelayAccount struct {
	ID                int64          `json:"id"`
	Name              string         `json:"name"`
	Provider          string         `json:"provider"`
	BaseURL           string         `json:"base_url"`
	UserID            string         `json:"user_id"`
	Token             string         `json:"token,omitempty"`
	RefreshToken      *string        `json:"refresh_token,omitempty"`
	HasRefreshToken   bool           `json:"has_refresh_token"`
	RefreshAfter      *time.Time     `json:"refresh_after"`
	RefreshError      string         `json:"refresh_error"`
	RechargeURL       string         `json:"recharge_url"`
	Pinned            bool           `json:"pinned"`
	SortOrder         int            `json:"sort_order"`
	LowBalance        string         `json:"low_balance"`
	Revision          int64          `json:"revision"`
	HasCredential     bool           `json:"has_credential"`
	WalletBalance     *string        `json:"wallet_balance"`
	WalletTodaySpent  *string        `json:"wallet_today_spent"`
	WalletCheckedAt   *time.Time     `json:"wallet_checked_at"`
	WalletAttemptAt   *time.Time     `json:"wallet_attempt_at"`
	WalletError       string         `json:"wallet_error"`
	NextWalletAt      time.Time      `json:"next_wallet_at"`
	Bindings          []RelayBinding `json:"bindings"`
	Credential        string         `json:"-"`
	RefreshCredential string         `json:"-"`
	WalletForce       bool           `json:"-"`
}
type RelayBinding struct {
	PricingGroup string `json:"pricing_group"`
	PricingReady bool   `json:"pricing_ready"`
	PricingError string `json:"pricing_error"`
	AccountID    int64  `json:"account_id"`
	Name         string `json:"name"`
	Platform     string `json:"platform"`
	RemoteKeyID  string `json:"remote_key_id"`
}

func (v RelayAccount) config() Config {
	return Config{Provider: v.Provider, BaseURL: v.BaseURL, UserID: v.UserID, IntervalMinutes: 60}
}
func ValidateRelay(v *RelayAccount) error {
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" || len([]rune(v.Name)) > 120 || strings.ContainsAny(v.Name, "\r\n\x00") {
		return safeError("中转站账号名称无效")
	}
	c := v.config()
	c.Token = v.Token
	if err := ValidateConfig(&c); err != nil {
		return err
	}
	v.BaseURL = c.BaseURL
	v.Token = c.Token
	v.RechargeURL = strings.TrimSpace(v.RechargeURL)
	if v.RechargeURL != "" {
		u, err := url.Parse(v.RechargeURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(v.RechargeURL) > 2048 {
			return safeError("充值地址需为不含登录凭证的 HTTP 或 HTTPS 地址")
		}
	}
	if _, err := decimal(v.LowBalance); err != nil {
		return safeError("低余额阈值必须为非负数字")
	}
	if v.SortOrder < -100000 || v.SortOrder > 100000 {
		return safeError("显示顺序超出范围")
	}
	return nil
}

const currentAIComingWalletIdentity = `(SELECT ` + aiComingWalletKeyIdentity + aiComingWalletBindingsPrefix + `fork_relay_accounts.id` + aiComingWalletBindingsOrder + `)`
const matchingRelayWallet = `(provider <> 'aicoming' OR wallet_key_identity = ` + currentAIComingWalletIdentity + `)`
const relayColumns = `id,name,provider,base_url,user_id,credential,recharge_url,pinned,sort_order,low_balance,revision,
 CASE WHEN ` + matchingRelayWallet + ` THEN wallet_balance END,
 CASE WHEN ` + matchingRelayWallet + ` THEN wallet_checked_at END,
 wallet_attempt_at,wallet_error,next_wallet_at,wallet_force,refresh_credential,refresh_after,refresh_error`

func scanRelay(row interface{ Scan(...any) error }) (*RelayAccount, error) {
	v := &RelayAccount{Bindings: []RelayBinding{}}
	err := row.Scan(&v.ID, &v.Name, &v.Provider, &v.BaseURL, &v.UserID, &v.Credential, &v.RechargeURL, &v.Pinned, &v.SortOrder, &v.LowBalance, &v.Revision,
		&v.WalletBalance, &v.WalletCheckedAt, &v.WalletAttemptAt, &v.WalletError, &v.NextWalletAt, &v.WalletForce,
		&v.RefreshCredential, &v.RefreshAfter, &v.RefreshError)
	v.HasCredential = v.Credential != ""
	v.HasRefreshToken = v.RefreshCredential != ""
	return v, err
}
func (s *Store) Relay(ctx context.Context, id int64) (*RelayAccount, error) {
	v, err := scanRelay(s.DB.QueryRowContext(ctx, `SELECT `+relayColumns+` FROM fork_relay_accounts WHERE id=$1 AND archived_at IS NULL`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, safeError("中转站账号不存在或已归档")
	}
	return v, err
}
func (s *Store) Relays(ctx context.Context) ([]RelayAccount, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+relayColumns+` FROM fork_relay_accounts WHERE archived_at IS NULL ORDER BY sort_order,id`)
	if err != nil {
		return nil, err
	}
	result := []RelayAccount{}
	for rows.Next() {
		v, e := scanRelay(rows)
		if e != nil {
			rows.Close()
			return nil, e
		}
		result = append(result, *v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	bindings, err := s.DB.QueryContext(ctx, `SELECT b.relay_id,b.account_id,a.name,a.platform,b.remote_key_id,COALESCE(s.config->>'group',''),s.active_version IS NOT NULL,COALESCE(s.last_error,'')
 FROM fork_relay_bindings b JOIN accounts a ON a.id=b.account_id AND a.deleted_at IS NULL LEFT JOIN fork_upstream_pricing_sources s ON s.account_id=b.account_id ORDER BY b.account_id`)
	if err != nil {
		return nil, err
	}
	defer bindings.Close()
	byID := map[int64]int{}
	for i, v := range result {
		byID[v.ID] = i
	}
	for bindings.Next() {
		var id int64
		var b RelayBinding
		if err = bindings.Scan(&id, &b.AccountID, &b.Name, &b.Platform, &b.RemoteKeyID, &b.PricingGroup, &b.PricingReady, &b.PricingError); err != nil {
			return nil, err
		}
		if i, ok := byID[id]; ok {
			result[i].Bindings = append(result[i].Bindings, b)
		}
	}
	return result, bindings.Err()
}
func (s *Store) relayForAccount(ctx context.Context, id int64) (*RelayAccount, error) {
	var relayID int64
	err := s.DB.QueryRowContext(ctx, `SELECT relay_id FROM fork_relay_bindings WHERE account_id=$1`, id).Scan(&relayID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.Relay(ctx, relayID)
}

func (m *Manager) SaveRelay(ctx context.Context, v RelayAccount) (*RelayAccount, error) {
	if err := ValidateRelay(&v); err != nil {
		return nil, err
	}
	credential := ""
	var old *RelayAccount
	var err error
	if v.ID > 0 {
		old, err = m.Store.Relay(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		if old.Revision != v.Revision {
			return nil, ErrConflict
		}
		credential = old.Credential
		if old.Provider != v.Provider || old.BaseURL != v.BaseURL || old.UserID != v.UserID {
			var bound bool
			if err = m.Store.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM fork_relay_bindings WHERE relay_id=$1)`, v.ID).Scan(&bound); err != nil {
				return nil, err
			}
			if bound {
				return nil, safeError("修改站点或登录身份前，请先解除已有账号绑定")
			}
			if v.Token == "" && v.Provider != ProviderAIComing {
				return nil, safeError("更换站点或登录身份时必须填写新的面板凭证")
			}
		}
	}
	if v.Token != "" {
		credential, err = m.Cipher.Encrypt(v.Token)
		if err != nil {
			return nil, err
		}
	}
	if v.Provider == ProviderAIComing {
		credential = ""
	} else if credential == "" {
		return nil, safeError("请填写面板访问令牌；它与模型调用 Key 分开保存")
	}
	refreshCredential, err := m.relayRefreshCredential(v, old, credential)
	if err != nil {
		return nil, err
	}
	tx, err := m.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if old != nil {
		var revision int64
		if err = tx.QueryRowContext(ctx, `SELECT revision FROM fork_relay_accounts WHERE id=$1 AND archived_at IS NULL FOR UPDATE`, v.ID).Scan(&revision); err != nil {
			return nil, err
		}
		if revision != v.Revision {
			return nil, ErrConflict
		}
		if old.Provider != v.Provider || old.BaseURL != v.BaseURL || old.UserID != v.UserID {
			var bound bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM fork_relay_bindings WHERE relay_id=$1)`, v.ID).Scan(&bound); err != nil {
				return nil, err
			}
			if bound {
				return nil, safeError("修改站点或登录身份前，请先解除已有账号绑定")
			}
		}
	}
	if v.ID == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO fork_relay_accounts(name,provider,base_url,user_id,credential,recharge_url,pinned,sort_order,low_balance,refresh_credential,refresh_after)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,CASE WHEN $10<>'' THEN clock_timestamp() END) RETURNING id`, v.Name, v.Provider, v.BaseURL, v.UserID, credential, v.RechargeURL, v.Pinned, v.SortOrder, v.LowBalance, refreshCredential).Scan(&v.ID)
	} else {
		var res sql.Result
		res, err = tx.ExecContext(ctx, `UPDATE fork_relay_accounts SET name=$2,provider=$3,base_url=$4,user_id=$5,credential=$6,
 recharge_url=$7,pinned=$8,sort_order=$9,low_balance=$10,revision=revision+1,updated_at=clock_timestamp(),
 wallet_balance=CASE WHEN credential=$6 AND (provider<>'aicoming' OR base_url=$4) THEN wallet_balance END,
 wallet_checked_at=CASE WHEN credential=$6 AND (provider<>'aicoming' OR base_url=$4) THEN wallet_checked_at END,
 wallet_error=CASE WHEN credential=$6 AND (provider<>'aicoming' OR base_url=$4) THEN wallet_error ELSE '' END,
 next_wallet_at=CASE WHEN credential=$6 AND refresh_credential=$12 AND (provider<>'aicoming' OR base_url=$4) THEN next_wallet_at ELSE clock_timestamp() END,
 wallet_force=wallet_force OR credential<>$6 OR (provider='aicoming' AND base_url<>$4) OR lease_token IS NOT NULL,
 refresh_after=CASE WHEN $12='' THEN NULL WHEN refresh_credential=$12 THEN refresh_after ELSE clock_timestamp() END,
 refresh_error=CASE WHEN refresh_credential=$12 THEN refresh_error ELSE '' END,refresh_credential=$12,
 lease_token=NULL,lease_until=NULL WHERE id=$1 AND revision=$11 AND archived_at IS NULL`, v.ID, v.Name, v.Provider, v.BaseURL, v.UserID, credential, v.RechargeURL, v.Pinned, v.SortOrder, v.LowBalance, v.Revision, refreshCredential)
		if err == nil {
			n, _ := res.RowsAffected()
			if n != 1 {
				return nil, ErrConflict
			}
		}
	}
	if err != nil {
		return nil, err
	}
	// Invalidate in-flight price publications when a shared panel credential rotates.
	if old != nil && credential != old.Credential {
		if err = updateRelayPricingCredential(ctx, tx, v.ID, credential); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return m.Store.Relay(ctx, v.ID)
}

func updateRelayPricingCredential(ctx context.Context, tx *sql.Tx, relayID int64, credential string) error {
	_, err := tx.ExecContext(ctx, `UPDATE fork_upstream_pricing_sources SET credential=$2,revision=revision+1,lease_token=NULL,lease_until=NULL
 WHERE account_id IN(SELECT account_id FROM fork_relay_bindings WHERE relay_id=$1)`, relayID, credential)
	return err
}

func (m *Manager) BindRelay(ctx context.Context, relayID, accountID int64, remoteKeyID string) error {
	return m.bindRelay(ctx, relayID, accountID, remoteKeyID, "")
}

func (m *Manager) BindRelayKey(ctx context.Context, relayID, accountID int64, remoteKeyID, confirmedKey string) error {
	return m.bindRelay(ctx, relayID, accountID, remoteKeyID, relayKeyFingerprint(confirmedKey))
}

func (m *Manager) bindRelay(ctx context.Context, relayID, accountID int64, remoteKeyID, keyFingerprint string) error {
	tx, err := m.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var provider string
	if err = tx.QueryRowContext(ctx, `SELECT provider FROM fork_relay_accounts WHERE id=$1 AND archived_at IS NULL FOR UPDATE`, relayID).Scan(&provider); err != nil {
		return safeError("中转站账号不存在")
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, -accountID); err != nil {
		return err
	}
	fp, err := accountFingerprint(ctx, tx, accountID, true)
	if err != nil {
		return err
	}
	if provider == ProviderAIComing {
		var base, key string
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(credentials->>'base_url',''),COALESCE(credentials->>'api_key','') FROM accounts WHERE id=$1`, accountID).Scan(&base, &key)
		if err != nil {
			return err
		}
		if _, ok := aiComingGateway(base); !ok || key == "" || remoteKeyID != "" {
			return safeError("请选择已填写调用 Key 和 AIComing 官方 Base URL 的本地 API Key 账号")
		}
	}
	// Binding itself changes neither inference credentials nor applied prices.
	_, err = tx.ExecContext(ctx, `INSERT INTO fork_relay_bindings(account_id,relay_id,remote_key_id,key_fingerprint) VALUES($1,$2,$3,$4)
 ON CONFLICT(account_id) DO UPDATE SET relay_id=EXCLUDED.relay_id,
	key_fingerprint=CASE WHEN fork_relay_bindings.relay_id=EXCLUDED.relay_id AND EXCLUDED.remote_key_id='' THEN fork_relay_bindings.key_fingerprint ELSE EXCLUDED.key_fingerprint END,
 remote_key_id=CASE WHEN fork_relay_bindings.relay_id=EXCLUDED.relay_id AND EXCLUDED.remote_key_id='' THEN fork_relay_bindings.remote_key_id ELSE EXCLUDED.remote_key_id END,
 created_at=CASE WHEN fork_relay_bindings.relay_id=EXCLUDED.relay_id THEN fork_relay_bindings.created_at ELSE clock_timestamp() END`, accountID, relayID, remoteKeyID, keyFingerprint)
	if err != nil {
		return err
	}
	config := Config{Provider: "newapi", Automatic: true, IntervalMinutes: 60}
	_, err = tx.ExecContext(ctx, `INSERT INTO fork_upstream_pricing_sources(account_id,revision,config,credential,account_fingerprint)
 VALUES($1,1,$2,'',$3) ON CONFLICT(account_id) DO UPDATE SET revision=fork_upstream_pricing_sources.revision+1,
 account_fingerprint=CASE WHEN $4 AND fork_upstream_pricing_sources.active_version IS NULL THEN EXCLUDED.account_fingerprint ELSE fork_upstream_pricing_sources.account_fingerprint END,
 lease_token=NULL,lease_until=NULL,last_attempt=NULL,last_error=''`, accountID, string(encoded(config)), fp, provider == ProviderAIComing)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE fork_relay_accounts SET next_wallet_at=clock_timestamp(),wallet_force=true WHERE id=$1`, relayID)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) UnbindRelay(ctx context.Context, relayID, accountID int64) error {
	// Keep the last applied per-account pricing configuration usable after unbinding.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, -accountID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM fork_relay_bindings WHERE relay_id=$1 AND account_id=$2`, relayID, accountID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		_, err = tx.ExecContext(ctx, `UPDATE fork_upstream_pricing_sources SET revision=revision+1,lease_token=NULL,lease_until=NULL WHERE account_id=$1`, accountID)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) ArchiveRelay(ctx context.Context, id, revision int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var locked int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM fork_relay_accounts WHERE id=$1 AND archived_at IS NULL FOR UPDATE`, id).Scan(&locked); err != nil {
		return safeError("中转站账号不存在或已归档")
	}
	// Soft-deleted local accounts are absent from the binding picker.
	if _, err = tx.ExecContext(ctx, `DELETE FROM fork_relay_bindings b USING accounts a WHERE b.relay_id=$1 AND b.account_id=a.id AND a.deleted_at IS NOT NULL`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE fork_relay_accounts SET archived_at=clock_timestamp(),revision=revision+1,lease_token=NULL,lease_until=NULL,
 refresh_credential='',refresh_after=NULL,refresh_error=''
 WHERE id=$1 AND revision=$2 AND archived_at IS NULL AND NOT EXISTS(SELECT 1 FROM fork_relay_bindings WHERE relay_id=$1)`, id, revision)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return safeError("请先解除全部绑定，或刷新中转站账号后重试")
	}
	return tx.Commit()
}
