package upstreampricing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type RelayKey struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	GroupID   string `json:"group_id"`
	Status    string `json:"status"`
	KeyHint   string `json:"key_hint,omitempty"`
	KeyFormat string `json:"key_format"`
	maskedKey string
}
type RelayKeys struct {
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	Items     []RelayKey `json:"items"`
	Page      int        `json:"page"`
	Total     int64      `json:"total"`
}

func (m *Manager) relayConfig(ctx context.Context, id int64) (Config, *RelayAccount, error) {
	v, err := m.Store.Relay(ctx, id)
	if err != nil {
		return Config{}, nil, err
	}
	c := v.config()
	if err = ValidateConfig(&c); err != nil || c.Provider == ProviderAIComing {
		return c, v, err
	}
	c.Token, err = m.Cipher.Decrypt(v.Credential)
	if err != nil {
		return c, v, safeError("面板凭证无法解密，请重新保存中转站账号")
	}
	return c, v, nil
}
func (m *Manager) RelayKeys(ctx context.Context, id int64, page int) (*RelayKeys, error) {
	return m.CachedRelayKeys(ctx, id, page, false)
}
func (r *Remote) relayKeys(ctx context.Context, c Config, page int) (*RelayKeys, error) {
	if page < 1 || page > 100000 {
		return nil, safeError("Key 页码无效")
	}
	if c.Provider == ProviderAIComing {
		return &RelayKeys{Items: []RelayKey{}, Page: page}, nil
	}
	q := url.Values{"page_size": {"50"}}
	path := "/api/v1/keys"
	if c.Provider == "newapi" {
		path = "/api/token/"
		q.Set("p", strconv.Itoa(page))
	} else {
		q.Set("page", strconv.Itoa(page))
	}
	v, err := r.get(ctx, c, path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	data := object(v["data"])
	items, ok := data["items"].([]any)
	total := timingInteger(data["total"])
	if !ok || total == nil || *total < 0 || len(items) > 50 {
		return nil, safeError("站点 Key 列表格式不兼容")
	}
	result := &RelayKeys{Items: []RelayKey{}, Page: page, Total: *total}
	for _, item := range items {
		raw := object(item)
		id := stringValue(raw["id"])
		if !validRemoteKeyID(id) {
			return nil, safeError("站点返回了无效的 Key 标识")
		}
		groupID := stringValue(raw["group_id"])
		if groupID == "0" {
			groupID = ""
		}
		group := stringValue(raw["group"])
		if nested, ok := raw["group"].(map[string]any); ok {
			group = stringValue(nested["name"])
			if groupID == "" {
				groupID = stringValue(nested["id"])
			}
		}
		key := stringValue(raw["key"])
		hint, format := relayKeyHint(key)
		result.Items = append(result.Items, RelayKey{ID: id, Name: cleanRelayText(stringValue(raw["name"])), Group: cleanRelayText(group), GroupID: groupID, Status: cleanRelayText(stringValue(raw["status"])), KeyHint: hint, KeyFormat: format, maskedKey: key})
	}
	return result, nil
}

// Only expose already-masked, short hints. Complete secrets remain server-side.
func relayKeyHint(key string) (string, string) {
	if key == "" {
		return "", "missing"
	}
	if !strings.ContainsAny(key, "*…") && !strings.Contains(key, "...") {
		return "", "full"
	}
	visible := 0
	for _, ch := range key {
		if ch != '*' && ch != '…' && ch != '.' {
			visible++
		}
		if ch < 33 || ch == 127 {
			return "", "masked"
		}
	}
	if len(key) > 128 || visible > 20 {
		return "", "masked"
	}
	return key, "masked"
}
func cleanRelayText(v string) string {
	v = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, v)
	r := []rune(v)
	if len(r) > 200 {
		r = r[:200]
	}
	return string(r)
}
func validRemoteKeyID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}
func (m *Manager) RelayKeySecret(ctx context.Context, id int64, keyID string) (string, error) {
	if !validRemoteKeyID(keyID) {
		return "", safeError("Key 标识无效")
	}
	c, _, err := m.relayConfig(ctx, id)
	if err != nil {
		return "", err
	}
	return m.Remote.relayKeySecret(ctx, c, keyID)
}
func (r *Remote) relayKeySecret(ctx context.Context, c Config, id string) (string, error) {
	if c.Provider == ProviderAIComing {
		return "", safeError("请先创建 AIComing 调用账号，再手动绑定")
	}
	path := "/api/v1/keys/" + id
	method := http.MethodGet
	if c.Provider == "newapi" {
		path = "/api/token/" + id + "/key"
		method = http.MethodPost
	}
	v, err := r.request(ctx, c, method, path)
	revealErr := err
	// Older New API panels expose the full Key in the authenticated detail
	// response and do not implement the dedicated reveal endpoint yet.
	if err != nil && c.Provider == "newapi" {
		v, err = r.get(ctx, c, "/api/token/"+id)
	}
	if err != nil {
		return "", safeError("无法读取完整 Key，请检查面板令牌权限或站点限制；也可手动创建账号后绑定")
	}
	key := stringValue(object(v["data"])["key"])
	if len(key) < 8 || len(key) > 16384 || strings.ContainsAny(key, "*… \r\n\t") || strings.Contains(key, "...") {
		if revealErr != nil {
			message, _ := PublicMessage(revealErr)
			return "", safeError("无法读取完整 Key：" + message + "；详情未返回完整 Key，请检查面板 Key 读取权限或站点版本")
		}
		return "", safeError("站点未返回完整 Key，不能将脱敏值导入为账号")
	}
	if c.Provider == "newapi" && !strings.HasPrefix(key, "sk-") {
		key = "sk-" + key
	}
	return key, nil
}
