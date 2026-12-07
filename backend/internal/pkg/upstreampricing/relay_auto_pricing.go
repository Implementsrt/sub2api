package upstreampricing

import (
	"context"
	"time"
)

func relayMetadataGroup(data map[string]any) *RelayKey {
	key := &RelayKey{ID: stringValue(data["id"]), Group: stringValue(data["group"]), GroupID: stringValue(data["group_id"])}
	if nested := object(data["group"]); nested != nil {
		key.Group = stringValue(nested["name"])
		if key.GroupID == "" {
			key.GroupID = stringValue(nested["id"])
		}
	}
	if key.GroupID == "0" {
		key.GroupID = ""
	}
	return key
}

func (r *Remote) relayPricingKey(ctx context.Context, c Config, id, apiKey, fingerprint string) (*RelayKey, error) {
	if id == "" {
		if c.Provider == "newapi" {
			return r.findNewAPIKey(ctx, c, "", apiKey)
		}
		for page := 1; page <= 100; page++ {
			keys, err := r.relayKeys(ctx, c, page)
			if err != nil {
				return nil, err
			}
			for _, key := range keys.Items {
				if sameRelayKey(key.maskedKey, apiKey) {
					return &key, nil
				}
			}
			if int64(page*50) >= keys.Total {
				break
			}
		}
		return nil, safeError("请在上游 Key 列表中确认此调用账号对应的 Key")
	}
	if !validRemoteKeyID(id) || (fingerprint != "" && fingerprint != relayKeyFingerprint(apiKey)) {
		return nil, ErrConflict
	}
	path := "/api/v1/keys/" + id
	if c.Provider == "newapi" {
		path = "/api/token/" + id
	}
	v, err := r.get(ctx, c, path)
	if err != nil {
		return nil, err
	}
	data := object(v["data"])
	if stringValue(data["id"]) != id {
		return nil, safeError("上游 Key 已不存在，请重新确认绑定")
	}
	remoteKey := stringValue(data["key"])
	if fingerprint == "" {
		if !sameRelayKey(remoteKey, apiKey) {
			remoteKey, err = r.relayKeySecret(ctx, c, id)
			if err != nil {
				return nil, err
			}
		}
		if !sameRelayKey(remoteKey, apiKey) {
			return nil, safeError("上游 Key 与本地账号不匹配，请重新绑定")
		}
	} else if remoteKey != "" && !maskedRelayKeyMatches(remoteKey, apiKey) {
		return nil, safeError("上游 Key 已变化，请重新确认绑定")
	}
	return relayMetadataGroup(data), nil
}

func selectRelayPricingGroup(key *RelayKey, groups []Group) (*Group, error) {
	var selected *Group
	for i := range groups {
		matches := key.Group != "" && groups[i].Name == key.Group
		if key.GroupID != "" {
			matches = groups[i].ID == key.GroupID
		}
		if matches {
			if selected != nil {
				return nil, safeError("上游 Key 分组不唯一，请手动选择")
			}
			selected = &groups[i]
		}
	}
	if selected == nil || selected.Name == "auto" {
		return nil, safeError("无法确定此 Key 的上游计费分组，请手动选择")
	}
	return selected, nil
}

// Initialize only unconfigured bindings. Existing applied or manual prices win.
func (m *Manager) autoRelayPricing(ctx context.Context, accountID int64) (err error) {
	src, err := m.Store.Source(ctx, accountID)
	if err != nil || src.RelayAccountID == 0 || src.ActiveVersion != nil || src.Config.Group != "" {
		return err
	}
	defer func() {
		if err != nil {
			message, _ := PublicMessage(err)
			cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = m.Store.DB.ExecContext(cleanup, `UPDATE fork_upstream_pricing_sources SET last_attempt=clock_timestamp(),last_error=$3 WHERE account_id=$1 AND revision=$2 AND active_version IS NULL`, accountID, src.Revision, "自动匹配未完成："+message)
		}
	}()
	c, relay, err := m.relayConfig(ctx, src.RelayAccountID)
	if err != nil {
		return err
	}
	var remoteID, fingerprint, apiKey string
	if err = m.Store.DB.QueryRowContext(ctx, `SELECT b.remote_key_id,b.key_fingerprint,a.credentials->>'api_key' FROM fork_relay_bindings b JOIN accounts a ON a.id=b.account_id AND a.deleted_at IS NULL WHERE b.account_id=$1 AND b.relay_id=$2`, accountID, relay.ID).Scan(&remoteID, &fingerprint, &apiKey); err != nil {
		return err
	}
	group := &aiComingGroup
	if c.Provider != ProviderAIComing {
		key, e := m.Remote.relayPricingKey(ctx, c, remoteID, apiKey, fingerprint)
		if e != nil {
			return e
		}
		if c.Provider == "newapi" && key.Group == "" {
			user, e := m.Remote.get(ctx, c, "/api/user/self")
			if e != nil {
				return e
			}
			key.Group = stringValue(object(user["data"])["group"])
		}
		groups, e := m.RelayGroups(ctx, relay.ID, false)
		if e != nil {
			return e
		}
		group, err = selectRelayPricingGroup(key, groups)
		if err != nil {
			return err
		}
	}
	c.Group, c.GroupID, c.Automatic, c.IntervalMinutes = group.Name, group.ID, src.Config.Automatic, src.Config.IntervalMinutes
	if c.IntervalMinutes == 0 {
		c.IntervalMinutes = 60
	}
	cat, err := m.Remote.Fetch(ctx, c)
	if err != nil {
		return err
	}
	if len(cat.Models) == 0 {
		return safeError("上游未公布模型价格，请手动处理")
	}
	fp, err := m.Store.AccountFingerprint(ctx, accountID)
	if err != nil {
		return err
	}
	tx, err := m.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var revision int64
	if err = tx.QueryRowContext(ctx, `SELECT revision FROM fork_relay_accounts WHERE id=$1 AND archived_at IS NULL FOR SHARE`, relay.ID).Scan(&revision); err != nil {
		return err
	}
	if revision != relay.Revision {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, -accountID); err != nil {
		return err
	}
	var actualID int64
	var actualRemote, actualFingerprint string
	if err = tx.QueryRowContext(ctx, `SELECT relay_id,remote_key_id,key_fingerprint FROM fork_relay_bindings WHERE account_id=$1 FOR SHARE`, accountID).Scan(&actualID, &actualRemote, &actualFingerprint); err != nil {
		return err
	}
	if actualID != relay.ID || actualRemote != remoteID || actualFingerprint != fingerprint {
		return ErrConflict
	}
	actual, err := accountFingerprint(ctx, tx, accountID, true)
	if err != nil {
		return err
	}
	if actual != fp || fp != src.AccountFingerprint {
		return ErrConflict
	}
	if err = tx.QueryRowContext(ctx, `SELECT revision FROM fork_upstream_pricing_sources WHERE account_id=$1 AND active_version IS NULL AND COALESCE(config->>'group','')='' FOR UPDATE`, accountID).Scan(&revision); err != nil {
		return err
	}
	if revision != src.Revision {
		return ErrConflict
	}
	if _, err = publish(ctx, tx, accountID, c, relay.Credential, fp, cat, revision, "relay_auto"); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *Manager) autoRelayPricingCycle() {
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	rows, err := m.Store.DB.QueryContext(ctx, `SELECT s.account_id FROM fork_upstream_pricing_sources s JOIN fork_relay_bindings b ON b.account_id=s.account_id JOIN accounts a ON a.id=s.account_id AND a.deleted_at IS NULL
 WHERE s.active_version IS NULL AND COALESCE(s.config->>'group','')='' AND (s.last_attempt IS NULL OR s.last_attempt<clock_timestamp()-interval '1 hour') ORDER BY s.account_id LIMIT 10`)
	if err != nil {
		cancel()
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	cancel()
	for _, id := range ids {
		if m.ctx.Err() != nil {
			return
		}
		ctx, cancel = context.WithTimeout(m.ctx, 60*time.Second)
		_ = m.autoRelayPricing(ctx, id)
		cancel()
	}
}
