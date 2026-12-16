package upstreampricing

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewAPITieredPricingFromCatalog(t *testing.T) {
	const formula = `v1:(len <= 272000 ? tier("short", p * 5 + c * 30 + cr * 0.5 + cc * 6.25) : tier("long", p * 10 + c * 45 + cr * 1 + cc * 12.5)) * (param("service_tier") == "priority" ? 2 : 1) * (param("service_tier") == "ultrafast" ? 6 : 1)`
	cat, err := NormalizeNewAPI(map[string]any{"data": []any{map[string]any{
		"model_name": "gpt-5.6-sol", "enable_groups": []any{"paid"}, "quota_type": json.Number("0"),
		"billing_mode": "tiered_expr", "billing_expr": formula, "model_ratio": json.Number("99"),
	}}}, Group{Name: "paid", Multiplier: "0.15"})
	require.NoError(t, err)
	require.Equal(t, 1, cat.Supported)
	require.Equal(t, formula, cat.Models[0].BillingExpr)
	encoded, err := json.Marshal(cat)
	require.NoError(t, err)
	var saved Catalog
	require.NoError(t, json.Unmarshal(encoded, &saved))

	u := Usage{Model: "gpt-5.6-sol", Input: 2000, CacheRead: 269900, CacheWrite: 100, Output: 100, RequestServiceTier: ptr("")}
	e := Calculate(saved, u)
	require.Equal(t, "estimated", e.Status, e.Reason)
	require.Equal(t, "short", e.MatchedTier)
	require.Equal(t, "0.02228625", *e.Amount)
	u.CacheRead++
	u.ServiceTier, u.RequestServiceTier = "default", ptr("priority")
	e = Calculate(saved, u)
	require.Equal(t, "estimated", e.Status, e.Reason)
	require.Equal(t, "long", e.MatchedTier)
	require.Equal(t, "0.0886953", *e.Amount)
	u.RequestServiceTier = nil
	e = Calculate(saved, u)
	require.Equal(t, "unavailable", e.Status)
	require.Nil(t, e.Amount)
}

func TestNewAPITieredPricingCacheFallback(t *testing.T) {
	cat := Catalog{Group: Group{Multiplier: "1"}, Models: []Price{
		{Model: "example", Mode: "tiered_expr", BillingExpr: "tier(\"base\", p * 2 + c * 4 + cc * 3)"},
	}}
	u := Usage{Model: "example", Input: 100, Output: 10, CacheRead: 200, CacheWrite: 100, CacheWrite30m: 20, CacheWrite12h: 60}
	e := Calculate(cat, u)
	require.Equal(t, "estimated", e.Status, e.Reason)
	require.Equal(t, "0.00112", *e.Amount)
	cat.Models[0].BillingExpr = "tier(\"base\", p * 2 + c * 4 + cc * 3 + cc12h * 5)"
	e = Calculate(cat, u)
	require.Equal(t, "estimated", e.Status, e.Reason)
	require.Equal(t, "0.00106", *e.Amount)
}

func TestNewAPITieredPricingUnsupportedExpression(t *testing.T) {
	for _, formula := range []string{
		"p * param(\"messages.0.content\")",
		"header(\"x-test\") == \"x\" ? p : c",
		"tier(\"base\", fixed(0.01))",
		"map([p, c], # * 2)[0]",
		"p + img",
	} {
		_, err := compileNewAPIExpression(formula)
		require.Error(t, err, formula)
	}
	cat := Catalog{Group: Group{Multiplier: "1"}, Models: []Price{{Model: "example", Mode: "tiered_expr", BillingExpr: "p / c"}}}
	e := Calculate(cat, Usage{Model: "example", Input: 100})
	require.Equal(t, "unavailable", e.Status)
	require.Nil(t, e.Amount)
}
