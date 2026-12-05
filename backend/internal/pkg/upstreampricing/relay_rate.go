package upstreampricing

import (
	"context"
	"crypto/subtle"
	"strings"
)

// RelayRateGuard travels with one probe result; the repository locks and checks
// this binding before publishing the result alongside the account credential CAS.
type RelayRateGuard struct {
	AccountID      int64
	RelayID        int64
	Revision       int64
	RemoteKeyID    string
	KeyFingerprint string
}
type relayRateGuardKey struct{}

func WithRelayRateGuard(ctx context.Context, guard *RelayRateGuard) context.Context {
	return context.WithValue(ctx, relayRateGuardKey{}, guard)
}
func RelayRateGuardFrom(ctx context.Context) *RelayRateGuard {
	guard, _ := ctx.Value(relayRateGuardKey{}).(*RelayRateGuard)
	return guard
}

// NewAPIKeyRate reads the group of the actual inference Key, never a group
// selected for another Key on the same panel account. Sub2API uses its native
// per-Key billing endpoint in the existing probe runner.
func (m *Manager) NewAPIKeyRate(ctx context.Context, accountID int64, apiKey string) (*Group, *RelayRateGuard, error) {
	relay, err := m.Store.relayForAccount(ctx, accountID)
	if err != nil || relay == nil || relay.Provider != "newapi" {
		return nil, nil, err
	}
	guard := &RelayRateGuard{AccountID: accountID, RelayID: relay.ID, Revision: relay.Revision}
	if err := m.Store.DB.QueryRowContext(ctx, `SELECT remote_key_id,key_fingerprint FROM fork_relay_bindings WHERE account_id=$1 AND relay_id=$2`, accountID, relay.ID).Scan(&guard.RemoteKeyID, &guard.KeyFingerprint); err != nil {
		return nil, guard, err
	}
	c := relay.config()
	c.Token, err = m.Cipher.Decrypt(relay.Credential)
	if err != nil {
		return nil, guard, safeError("面板凭证无法解密")
	}
	var key *RelayKey
	if guard.RemoteKeyID != "" && guard.KeyFingerprint != "" {
		key, err = m.Remote.confirmedNewAPIKey(ctx, c, guard.RemoteKeyID, apiKey, guard.KeyFingerprint)
	} else {
		key, err = m.Remote.findNewAPIKey(ctx, c, guard.RemoteKeyID, apiKey)
	}
	if err != nil {
		return nil, guard, err
	}
	name := key.Group
	if name == "" {
		user, err := m.Remote.get(ctx, c, "/api/user/self")
		if err != nil {
			return nil, guard, err
		}
		name = stringValue(object(user["data"])["group"])
	}
	if !validName(name) || name == "auto" {
		return nil, guard, safeError("当前 Key 未声明固定计费分组，无法同步单一倍率")
	}
	groups, err := m.Remote.Groups(ctx, c)
	if err != nil {
		return nil, guard, err
	}
	for _, group := range groups {
		if group.Name != name {
			continue
		}
		if group.Multiplier == "" {
			prices, err := m.Remote.get(ctx, c, "/api/pricing")
			if err != nil {
				return nil, guard, err
			}
			ratio, err := number(object(prices["group_ratio"])[name])
			if err != nil || ratio == nil {
				return nil, guard, safeError("此 Key 的分组缺少有效倍率")
			}
			group.Multiplier = *ratio
		}
		if _, err := decimal(group.Multiplier); err != nil {
			return nil, guard, err
		}
		return &group, guard, nil
	}
	return nil, guard, safeError("此 Key 的实际分组不在登录账号可读分组中")
}

func sameRelayKey(a, b string) bool {
	a, b = strings.TrimPrefix(a, "sk-"), strings.TrimPrefix(b, "sk-")
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func maskedRelayKeyMatches(masked, full string) bool {
	masked, full = strings.TrimPrefix(masked, "sk-"), strings.TrimPrefix(full, "sk-")
	first, last := strings.IndexByte(masked, '*'), strings.LastIndexByte(masked, '*')
	if first < 0 {
		return sameRelayKey(masked, full)
	}
	// A mask is only a candidate filter. A full, constant-time comparison follows.
	return first >= 2 && len(masked)-last-1 >= 2 && strings.HasPrefix(full, masked[:first]) && strings.HasSuffix(full, masked[last+1:])
}

func (r *Remote) findNewAPIKey(ctx context.Context, c Config, keyID, apiKey string) (*RelayKey, error) {
	if keyID != "" {
		if !validRemoteKeyID(keyID) {
			return nil, safeError("上游 Key 标识无效")
		}
		value, err := r.get(ctx, c, "/api/token/"+keyID)
		if err != nil {
			return nil, err
		}
		data := object(value["data"])
		// Legacy panels return an unmasked Key with the metadata itself.
		secret := stringValue(data["key"])
		if !sameRelayKey(secret, apiKey) {
			secret, err = r.relayKeySecret(ctx, c, keyID)
			if err != nil {
				return nil, err
			}
		}
		if stringValue(data["id"]) != keyID || !sameRelayKey(secret, apiKey) {
			return nil, safeError("关联的上游 Key 与当前调用 Key 不一致，请重新绑定")
		}
		return &RelayKey{ID: keyID, Group: stringValue(data["group"])}, nil
	}
	// Legacy/manual associations do not have a remote ID. Find candidates by
	// masked metadata, then verify the full Key. No secret is sent in a URL.
	for page := 1; page <= 20; page++ {
		keys, err := r.relayKeys(ctx, c, page)
		if err != nil {
			return nil, err
		}
		for i := range keys.Items {
			key := &keys.Items[i]
			if !maskedRelayKeyMatches(key.maskedKey, apiKey) {
				continue
			}
			if sameRelayKey(key.maskedKey, apiKey) {
				return key, nil
			}
			secret, err := r.relayKeySecret(ctx, c, key.ID)
			if err != nil {
				return nil, err
			}
			if sameRelayKey(secret, apiKey) {
				return key, nil
			}
		}
		if int64(page*50) >= keys.Total {
			break
		}
	}
	return nil, safeError("未在中转站登录账号下确认此调用 Key，原倍率保留")
}
