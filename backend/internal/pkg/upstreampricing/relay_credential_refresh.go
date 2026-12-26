package upstreampricing

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func validRelayRefreshToken(token string) bool {
	return len(token) > len("rt_") && len(token) <= 16384 && strings.HasPrefix(token, "rt_") && !strings.ContainsAny(token, " \r\n\t\x00")
}

func (m *Manager) relayRefreshCredential(v RelayAccount, old *RelayAccount, accessCredential string) (string, error) {
	if v.RefreshToken == nil {
		if v.Provider == "sub2api" && old != nil && old.Provider == v.Provider && old.BaseURL == v.BaseURL && old.UserID == v.UserID && old.Credential == accessCredential {
			return old.RefreshCredential, nil
		}
		return "", nil
	}
	refresh := strings.TrimSpace(*v.RefreshToken)
	if refresh == "" {
		return "", nil
	}
	if v.Provider != "sub2api" || !validRelayRefreshToken(refresh) {
		return "", safeError("请填写 Sub2API 登录返回的刷新令牌（rt_ 开头）")
	}
	access, err := m.Cipher.Decrypt(accessCredential)
	if err != nil {
		return "", safeError("无法读取面板访问令牌，请同时填写同一登录会话的访问令牌和刷新令牌")
	}
	if _, _, ok := browserJWTIdentity(access, time.Now(), false); !ok {
		return "", safeError("请同时提供同一 Sub2API 登录会话的有效 JWT 访问令牌")
	}
	return m.Cipher.Encrypt(refresh)
}

func (r *Remote) refreshSub2APICredential(ctx context.Context, c Config, refresh string) (access, nextRefresh string, err error) {
	body, err := json.Marshal(map[string]string{"refresh_token": refresh})
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/auth/refresh", bytes.NewReader(body))
	if err != nil {
		return "", "", safeError("无法构造凭证续期请求")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Sub2API-Fork-Pricing/1")
	reply, err := r.forWallet().readJSON(req, false)
	if err != nil {
		return "", "", err
	}
	data := object(reply["data"])
	access, nextRefresh = stringValue(data["access_token"]), stringValue(data["refresh_token"])
	if access == "" || !validRelayRefreshToken(nextRefresh) {
		return "", "", safeError("续期接口未返回完整的访问令牌和刷新令牌")
	}
	return access, nextRefresh, nil
}

// Hold the relay row lock across token rotation so concurrent syncs and edits
// cannot use the same one-time refresh token or overwrite a newly saved pair.
func (m *Manager) renewRelayCredential(ctx context.Context, v *RelayAccount, lease string, now time.Time) error {
	if v.Provider != "sub2api" || v.RefreshAfter == nil || v.RefreshAfter.After(now) {
		return nil
	}
	tx, err := m.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM fork_relay_accounts WHERE id=$1 AND revision=$2 AND lease_token=$3 AND archived_at IS NULL FOR UPDATE`, v.ID, v.Revision, lease).Scan(&id)
	if err == sql.ErrNoRows {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	access, refresh, expires, renewalErr := m.fetchRenewedRelayCredential(ctx, v, now)
	if renewalErr != nil {
		message, _ := PublicMessage(renewalErr)
		if _, err := tx.ExecContext(ctx, `UPDATE fork_relay_accounts SET refresh_error=$2,refresh_after=$3 WHERE id=$1`, id, "/api/v1/auth/refresh · "+message, now.Add(5*time.Minute)); err != nil {
			return err
		}
		return tx.Commit()
	}
	// Use a fraction of the remaining lifetime for sites issuing short sessions.
	renewAt := expires.Add(-min(10*time.Minute, expires.Sub(now)/5))
	if _, err := tx.ExecContext(ctx, `UPDATE fork_relay_accounts SET credential=$2,refresh_credential=$3,refresh_after=$4,refresh_error='',
 revision=revision+1,updated_at=clock_timestamp() WHERE id=$1`, id, access, refresh, renewAt); err != nil {
		return err
	}
	if err := updateRelayPricingCredential(ctx, tx, id, access); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	v.Credential = access
	v.Revision++
	v.WalletForce = true
	return nil
}

func (m *Manager) fetchRenewedRelayCredential(ctx context.Context, v *RelayAccount, now time.Time) (string, string, time.Time, error) {
	old, err := m.Cipher.Decrypt(v.Credential)
	if err != nil {
		return "", "", time.Time{}, safeError("面板访问令牌无法解密，请重新保存登录凭证")
	}
	owner, _, ok := browserJWTIdentity(old, now, false)
	if !ok {
		return "", "", time.Time{}, safeError("无法确认原面板登录身份，请重新保存登录凭证")
	}
	refresh, err := m.Cipher.Decrypt(v.RefreshCredential)
	if err != nil || !validRelayRefreshToken(refresh) {
		return "", "", time.Time{}, safeError("刷新令牌无法读取，请重新保存登录凭证")
	}
	access, nextRefresh, err := m.Remote.refreshSub2APICredential(ctx, v.config(), refresh)
	if err != nil {
		return "", "", time.Time{}, err
	}
	newOwner, exp, ok := browserJWTIdentity(access, now, true)
	if !ok || newOwner != owner {
		return "", "", time.Time{}, safeError("续期结果的登录身份或有效期不匹配，请重新保存同一会话的凭证")
	}
	accessCredential, err := m.Cipher.Encrypt(access)
	if err != nil {
		return "", "", time.Time{}, err
	}
	refreshCredential, err := m.Cipher.Encrypt(nextRefresh)
	return accessCredential, refreshCredential, time.Unix(exp, 0), err
}
