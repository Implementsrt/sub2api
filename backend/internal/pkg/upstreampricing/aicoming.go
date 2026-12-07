package upstreampricing

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

const (
	ProviderAIComing    = "aicoming"
	aiComingDefaultBase = "https://api.gptcoming.cn"
	aiComingCatalogURL  = "https://aicoming.top/api/v1/models"
	aiComingRechargeURL = "https://aicoming.top/console.html#billing"
)

var aiComingGroup = Group{Name: "AIComing 公开定价", Multiplier: "1"}

func aiComingGateway(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", false
	}
	host := strings.ToLower(u.Host)
	if host != "api.gptcoming.cn" && host != "api.aicoming.top" {
		return "", false
	}
	switch strings.TrimRight(u.EscapedPath(), "/") {
	case "", "/v1", "/v1beta":
		return "https://" + host, true
	}
	return "", false
}

func validateAIComingConfig(c *Config) error {
	if c.BaseURL == "" {
		c.BaseURL = aiComingDefaultBase
	}
	base, ok := aiComingGateway(c.BaseURL)
	if !ok {
		return safeError("请选择 AIComing 官方线路 api.gptcoming.cn 或 api.aicoming.top")
	}
	if c.Token != "" || c.UserID != "" || c.BrowserImportID != "" {
		return safeError("AIComing 使用绑定账号的调用 Key，请清空面板凭证和用户 ID")
	}
	if (c.Group != "" && c.Group != aiComingGroup.Name) || c.GroupID != "" {
		return safeError("请选择 AIComing 公开定价")
	}
	c.BaseURL = base
	return nil
}

func (r *Remote) aiComingWallet(ctx context.Context, base, key string) (string, error) {
	base, ok := aiComingGateway(base)
	if !ok {
		return "", safeError("AIComing 余额查询需要官方线路")
	}
	if key == "" || strings.ContainsAny(key, " \r\n\t") {
		return "", safeError("请绑定一个填写了完整 AIComing 调用 Key 的账号")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/balance", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	value, err := r.forWallet().readAIComingJSON(req)
	if err != nil {
		return "", safeError("/v1/balance · " + err.Error())
	}
	balance := parseWalletNumber(stringValue(value["balance"]))
	if value["object"] != "balance" || value["currency"] != "CNY" || balance == nil {
		return "", safeError("/v1/balance · HTTP 200 · AIComing 未返回有效的人民币余额")
	}
	return format(balance, 4), nil
}

func (r *Remote) fetchAIComing(ctx context.Context, overrides []Price) (Catalog, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, aiComingCatalogURL, nil)
	if err != nil {
		return Catalog{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", "https://aicoming.top/models")
	v, err := r.readAIComingJSON(req)
	if err != nil {
		return Catalog{}, err
	}
	return normalizeAIComing(v, overrides)
}

// Try the general client first so container deployments do not depend on a
// proxy bound to the desktop loopback address.
func (r *Remote) readAIComingJSON(req *http.Request) (map[string]any, error) {
	remote := *r
	remote.walletClient = nil
	v, err := remote.readJSON(req, false)
	if err != nil && r.walletClient != nil && req.Context().Err() == nil {
		remote.Client = r.walletClient
		if viaProxy, proxyErr := remote.readJSON(req, false); proxyErr == nil {
			return viaProxy, nil
		}
	}
	return v, err
}

// Discounts are the site's model-level public comparison. They are never
// multiplied into the advertised unit prices or copied to individual channels.
type OfficialDiscount struct {
	Ratio    string `json:"ratio"`
	CNYRatio string `json:"cny_ratio,omitempty"`
	Basis    string `json:"basis"`
}

type QuotedTier struct {
	Label  string  `json:"label"`
	Unit   string  `json:"unit,omitempty"`
	Input  *string `json:"input,omitempty"`
	Output *string `json:"output,omitempty"`
	Price  *string `json:"price,omitempty"`
}

func aiComingTiers(tiers []any) []QuotedTier {
	var result []QuotedTier
	for _, row := range tiers {
		tier := object(row)
		p := QuotedTier{Label: cleanRelayText(stringValue(tier["label"])), Unit: cleanRelayText(stringValue(tier["unit"]))}
		if tier["kind"] == "context" {
			p.Input, _ = number(tier["input_price"])
			p.Output, _ = number(tier["output_price"])
		} else if p.Unit == "per_call" || p.Unit == "per_image" || p.Unit == "per_second" {
			p.Price, _ = number(tier["price"])
		}
		if p.Label != "" && (p.Input != nil || p.Output != nil || p.Price != nil) {
			result = append(result, p)
		}
	}
	return result
}

func aiComingDiscount(model map[string]any) *OfficialDiscount {
	detail := object(model["official_ratio_detail"])
	basis := stringValue(detail["basis"])
	if basis != "listing_usd_1to1" && basis != "cny_fx" {
		return nil
	}
	ratio, _ := number(model["official_ratio"])
	if ratio == nil {
		return nil
	}
	d := &OfficialDiscount{Ratio: *ratio, Basis: basis}
	if cny, _ := number(detail["cny_ratio"]); cny != nil {
		d.CNYRatio = *cny
	}
	return d
}

func normalizeAIComing(v map[string]any, overrides []Price) (Catalog, error) {
	models := array(v["data"])
	if v["success"] != true || len(models) == 0 || len(models) > 10000 {
		return Catalog{}, safeError("AIComing 公开模型目录结构不兼容")
	}
	prices := make(map[string]Price)
	add := func(p Price) {
		if !validName(p.Model) || p.Model == "*" {
			return
		}
		if prior, exists := prices[p.Model]; exists {
			if p.OfficialDiscount == nil {
				p.OfficialDiscount = prior.OfficialDiscount
			}
			if !sameAIComingQuote(prior, p) || prior.Reason == aiComingAmbiguousQuote ||
				valueOrEmpty(prior.CacheRead) != valueOrEmpty(p.CacheRead) ||
				valueOrEmpty(prior.CacheWrite) != valueOrEmpty(p.CacheWrite) ||
				valueOrEmpty(prior.CacheWrite1h) != valueOrEmpty(p.CacheWrite1h) ||
				(prior.QuotedTiers != nil && p.QuotedTiers != nil && string(encoded(prior.QuotedTiers)) != string(encoded(p.QuotedTiers))) {
				p.Mode, p.Reason = "unavailable", aiComingAmbiguousQuote
				p.Input, p.Output, p.CacheRead, p.CacheWrite, p.CacheWrite1h, p.Request = nil, nil, nil, nil, nil, nil
				p.QuotedTiers = nil
			} else if prior.Mode == "unavailable" {
				p.Mode, p.Reason = prior.Mode, prior.Reason
			}
		}
		prices[p.Model] = p
	}
	for _, row := range models {
		model := object(row)
		slug := stringValue(model["slug"])
		if !validName(slug) || slug == "*" {
			return Catalog{}, safeError("AIComing 公布了无效的模型标识")
		}
		mode := stringValue(model["billing_type"])
		offers := array(model["channel_offers"])
		primary := stringValue(model["call_name"])
		tiers := array(model["price_tiers"])
		price := aiComingPrice(slug, mode, model, tiers)
		primaryPrice := price
		for _, row := range offers {
			offer := object(row)
			name := stringValue(offer["call_name"])
			tierName := stringValue(offer["tier_call_name"])
			quote := aiComingPrice(name, mode, offer, nil)
			if len(tiers) != 0 {
				quote.Mode, quote.Reason = "unavailable", "公开渠道参考价，按规格的报价请查看 AIComing"
			}
			add(quote)
			// A tier can route to several channels. Retain the published quote
			// only when each occurrence has the same billing fields.
			quote.Model = tierName
			if tierName != primary {
				add(quote)
			} else if !sameAIComingQuote(price, quote) {
				primaryPrice.Mode = "unavailable"
				primaryPrice.Reason = "公开参考价，实际渠道报价随路由变化"
			}
			if !sameAIComingQuote(price, quote) {
				price.Mode = "unavailable"
				price.Reason = "公开参考价，实际渠道报价随路由变化"
			}
		}
		price.OfficialDiscount = aiComingDiscount(model)
		if quoted := aiComingTiers(tiers); len(quoted) != 0 {
			price.QuotedTiers = quoted
		}
		add(price)
		if primary != slug {
			primaryPrice.Model = primary
			add(primaryPrice)
		}
		// Aliases describe a model family, and may select a different tier.
		// The catalog only attaches prices to explicitly quoted call names.
	}
	cat := Catalog{Currency: "CNY", PricingSource: ProviderAIComing, Group: aiComingGroup, Models: make([]Price, 0, len(prices))}
	for _, price := range prices {
		cat.Models = append(cat.Models, price)
	}
	manual := append([]Price(nil), overrides...)
	for i := range manual {
		manual[i].OfficialDiscount = prices[manual[i].Model].OfficialDiscount
		manual[i].QuotedTiers = nil
	}
	if err := finalize(&cat, manual); err != nil {
		return Catalog{}, err
	}
	return cat, nil
}

const aiComingAmbiguousQuote = "调用名对应多份不同报价"

func sameAIComingQuote(a, b Price) bool {
	for _, pair := range [][2]*string{{a.Input, b.Input}, {a.Output, b.Output}, {a.Request, b.Request}} {
		if valueOrEmpty(pair[0]) != valueOrEmpty(pair[1]) {
			return false
		}
	}
	return true
}

func valueOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func aiComingPrice(name, billing string, row map[string]any, tiers []any) Price {
	p := Price{Model: name, Mode: "unavailable"}
	p.Input, _ = number(row["input_price"])
	p.Output, _ = number(row["output_price"])
	p.Request, _ = number(row["call_price"])
	if billing != "token" {
		// An image, second or resolution tier cannot be inferred from token usage.
		p.Input, p.Output = nil, nil
		if p.Request != nil && *p.Request == "0" {
			p.Request = nil
		}
		if len(tiers) == 1 && object(tiers[0])["unit"] == "per_call" && stringValue(object(tiers[0])["height"]) == "0" && p.Request != nil {
			if price, _ := number(object(tiers[0])["price"]); valueOrEmpty(price) == *p.Request {
				p.Mode = "per_request"
				return p
			}
		}
		p.Reason = "按张数、时长或规格计费，请查看 AIComing 公布的报价"
		if p.Request == nil {
			if price, _ := number(row["image_price"]); price != nil && *price != "0" {
				p.QuotedTiers = []QuotedTier{{Label: "图像参考价", Unit: "per_image", Price: price}}
			}
		}
		return p
	}
	p.CacheRead, _ = number(row["cache_price"])
	p.CacheWrite, _ = number(row["cache_create_5m_price"])
	p.CacheWrite1h, _ = number(row["cache_create_1h_price"])
	switch {
	case p.Input == nil || p.Output == nil:
		p.Reason = "缺少输入或输出单价"
	case p.Request != nil && *p.Request != "0":
		p.Reason = "同时公布了按次和 Token 价格"
	case len(tiers) != 0:
		p.Reason = "公开参考价，实际单价可能随上下文和渠道变化"
	default:
		p.Mode = "token"
	}
	if p.Request != nil && *p.Request == "0" {
		p.Request = nil
	}
	return p
}

// Use a stable binding so two different wallets are never silently combined.
const aiComingWalletBindingsPrefix = ` FROM fork_relay_bindings b
 JOIN accounts a ON a.id=b.account_id AND a.deleted_at IS NULL AND a.type='apikey'
 WHERE b.relay_id=`
const aiComingWalletBindingsOrder = ` ORDER BY b.created_at,b.account_id LIMIT 1`

const aiComingWalletKeyIdentity = `encode(sha256(convert_to(
 jsonb_build_array(b.account_id,a.credentials->>'base_url',a.credentials->>'api_key')::text, 'UTF8')), 'hex')`
