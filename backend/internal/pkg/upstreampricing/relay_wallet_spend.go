package upstreampricing

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

func relayWalletIdentity(relay RelayAccount) string {
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]string{relay.Provider, relay.BaseURL, relay.UserID, relay.Credential})))
}

// Daily spend is read from the panel, including calls made outside this proxy.
// Both providers use the same Asia/Shanghai day as the station usage extension.
func (r *Remote) relayTodaySpend(ctx context.Context, c Config, now time.Time) (string, error) {
	r = r.forWallet()
	start, _ := activityWindow(now, nil, false)
	day := start.Format("2006-01-02")
	if c.Provider == "sub2api" {
		query := url.Values{"start_date": {day}, "end_date": {day}, "timezone": {"Asia/Shanghai"}}
		value, err := r.get(ctx, c, "/api/v1/usage/stats?"+query.Encode())
		if err != nil {
			return "", err
		}
		amount := parseWalletNumber(stringValue(object(value["data"])["total_actual_cost"]))
		if amount == nil || amount.Sign() < 0 {
			return "", safeError("站点未返回有效的今日实际扣费")
		}
		return format(amount, 18), nil
	}
	query := url.Values{"type": {"2"}, "start_timestamp": {strconv.FormatInt(start.Unix(), 10)}, "end_timestamp": {strconv.FormatInt(now.Unix(), 10)}}
	value, err := r.get(ctx, c, "/api/log/self/stat?"+query.Encode())
	if err != nil {
		return "", err
	}
	quota := parseWalletNumber(stringValue(object(value["data"])["quota"]))
	if quota == nil || quota.Sign() < 0 || !quota.IsInt() {
		return "", safeError("New API 未返回有效的今日消耗额度")
	}
	status, err := r.get(ctx, c, "/api/status")
	if err != nil {
		return "", err
	}
	unit := parseWalletNumber(stringValue(object(status["data"])["quota_per_unit"]))
	if unit == nil || unit.Sign() <= 0 {
		return "", safeError("New API 未公布有效的额度换算比例")
	}
	return format(quota.Quo(quota, unit), 18), nil
}

func (s *Store) saveRelayWalletSpend(ctx context.Context, relay RelayAccount, token, amount string, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO fork_relay_wallet_spend(relay_id,identity,day,amount,checked_at)
 SELECT id,$3,$4,$5,$6 FROM fork_relay_accounts WHERE id=$1 AND lease_token=$2 AND revision=$7 AND archived_at IS NULL
 ON CONFLICT(relay_id) DO UPDATE SET identity=EXCLUDED.identity,day=EXCLUDED.day,amount=EXCLUDED.amount,checked_at=EXCLUDED.checked_at`,
		relay.ID, token, relayWalletIdentity(relay), now.In(stationTimezone).Format("2006-01-02"), amount, now, relay.Revision)
	return err
}

// List responses expose only today's snapshot for the current panel identity.
func (s *Store) LoadRelayWalletSpend(ctx context.Context, relays []RelayAccount, now time.Time) error {
	if len(relays) == 0 {
		return nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT relay_id,identity,amount FROM fork_relay_wallet_spend WHERE day=$1`, now.In(stationTimezone).Format("2006-01-02"))
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := make(map[int64]int, len(relays))
	for i := range relays {
		byID[relays[i].ID] = i
		relays[i].WalletTodaySpent = nil
	}
	for rows.Next() {
		var id int64
		var identity, amount string
		if err := rows.Scan(&id, &identity, &amount); err != nil {
			return err
		}
		if i, ok := byID[id]; ok && identity == relayWalletIdentity(relays[i]) {
			value := amount
			relays[i].WalletTodaySpent = &value
		}
	}
	return rows.Err()
}
