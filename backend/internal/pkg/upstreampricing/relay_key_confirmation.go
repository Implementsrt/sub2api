package upstreampricing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func relayKeyFingerprint(key string) string {
	key = strings.TrimPrefix(key, "sk-")
	if key == "" {
		return ""
	}
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}

// ResolveRelayKey accepts an explicit full Key for the selected remote row.
// Confirm the selected ID and visible characters without requiring reveal access.
func (m *Manager) ResolveRelayKey(ctx context.Context, relayID int64, keyID, supplied string) (string, error) {
	if supplied == "" {
		return m.RelayKeySecret(ctx, relayID, keyID)
	}
	key := strings.TrimSpace(supplied)
	if !validRemoteKeyID(keyID) || len(key) < 8 || len(key) > 16384 || strings.ContainsAny(key, "*… \r\n\t") || strings.Contains(key, "...") {
		return "", safeError("请补充完整的调用 Key，不能填写脱敏值")
	}
	c, _, err := m.relayConfig(ctx, relayID)
	if err != nil {
		return "", err
	}
	if c.Provider == ProviderAIComing {
		return "", safeError("请先创建 AIComing 调用账号，再手动绑定")
	}
	path := "/api/v1/keys/" + keyID
	if c.Provider == "newapi" {
		path = "/api/token/" + keyID
	}
	value, err := m.Remote.get(ctx, c, path)
	if err != nil {
		return "", err
	}
	data := object(value["data"])
	if stringValue(data["id"]) != keyID {
		return "", safeError("所选上游 Key 不存在，请刷新列表")
	}
	remote := stringValue(data["key"])
	if remote != "" && !maskedRelayKeyMatches(remote, key) {
		return "", safeError("补充的完整 Key 与所选上游 Key 不匹配，请检查首尾字符")
	}
	return key, nil
}

// Explicitly selected IDs are tied to the unchanged, user-confirmed full Key.
// Remote masks detect changed/replaced Keys; they never establish an association.
func (r *Remote) confirmedNewAPIKey(ctx context.Context, c Config, keyID, apiKey, fingerprint string) (*RelayKey, error) {
	if !validRemoteKeyID(keyID) || fingerprint == "" || fingerprint != relayKeyFingerprint(apiKey) {
		return nil, safeError("本地调用 Key 已变化，请重新确认上游 Key 关联")
	}
	value, err := r.get(ctx, c, "/api/token/"+keyID)
	if err != nil {
		return nil, err
	}
	data := object(value["data"])
	remote := stringValue(data["key"])
	if stringValue(data["id"]) != keyID || (remote != "" && !maskedRelayKeyMatches(remote, apiKey)) {
		return nil, safeError("上游 Key 已变化，请重新确认关联；原倍率保留")
	}
	return &RelayKey{ID: keyID, Group: stringValue(data["group"])}, nil
}
