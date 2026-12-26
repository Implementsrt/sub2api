package upstreampricing

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const aiComingCatalogFixture = `{"success":true,"data":[
	{"slug":"fixed","call_name":"fixed-稳定","billing_type":"token","input_price":0.1,"output_price":0.5,
	 "cache_price":0.010000000000000002,"cache_create_5m_price":0.125,"cache_create_1h_price":0.2,
	 "official_ratio":0.05,"official_ratio_detail":{"basis":"listing_usd_1to1","cny_ratio":0.0075}},
	{"slug":"routed","call_name":"routed-特惠","billing_type":"token","input_price":0.1,"output_price":0.5,
	 "aliases":["routed-alias"],"channel_offers":[
	  {"call_name":"routed-特惠-A","tier_call_name":"routed-特惠","input_price":0.1,"output_price":0.5},
	  {"call_name":"routed-特惠-B","tier_call_name":"routed-特惠","input_price":0.116,"output_price":0.58},
	  {"call_name":"routed-特惠-B","tier_call_name":"routed-特惠","input_price":0.12,"output_price":0.6}]},
	{"slug":"image","billing_type":"image","image_price":0.008,"price_tiers":[{"label":"1k","kind":"image","unit":"per_image","price":0.008}]},
	{"slug":"long","billing_type":"token","input_price":1.34,"output_price":6.7,
	 "price_tiers":[{"label":"≤272K","kind":"context","input_price":1.34,"output_price":6.7},
	                {"label":"272K 以上","kind":"context","input_price":2.68,"output_price":10.05}]}
]}`

type aiComingTestTransport func(*http.Request) (*http.Response, error)

func (f aiComingTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func aiComingTestResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func TestAIComingPublicPricesAndDiscounts(t *testing.T) {
	ctx := context.Background()
	r := &Remote{Client: &http.Client{Transport: aiComingTestTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, aiComingCatalogURL, req.URL.String())
		require.Empty(t, req.Header.Get("Authorization"))
		return aiComingTestResponse(aiComingCatalogFixture), nil
	})}}
	catalog, err := r.Fetch(ctx, Config{Provider: ProviderAIComing})
	require.NoError(t, err)
	require.Equal(t, "CNY", catalog.Currency)
	require.Equal(t, "1", catalog.Group.Multiplier)
	prices := map[string]Price{}
	for _, price := range catalog.Models {
		prices[price.Model] = price
	}
	fixed := prices["fixed"]
	require.Equal(t, &OfficialDiscount{Ratio: "0.05", CNYRatio: "0.0075", Basis: "listing_usd_1to1"}, fixed.OfficialDiscount)
	require.Equal(t, "0.010000000000000002", *fixed.CacheRead)
	require.Equal(t, "unavailable", prices["routed-特惠"].Mode)
	require.Equal(t, "0.1", *prices["routed-特惠-A"].Input)
	require.Nil(t, prices["routed-特惠-A"].OfficialDiscount)
	require.Equal(t, aiComingAmbiguousQuote, prices["routed-特惠-B"].Reason)
	require.NotContains(t, prices, "routed-alias")
	require.Equal(t, "unavailable", prices["image"].Mode)
	require.Equal(t, "0.008", *prices["image"].QuotedTiers[0].Price)
	require.Equal(t, "unavailable", prices["long"].Mode)
	require.Equal(t, "2.68", *prices["long"].QuotedTiers[1].Input)
	estimate := Calculate(catalog, Usage{Model: "fixed", Input: 1000000})
	require.Equal(t, "estimated", estimate.Status)
	require.Equal(t, "CNY", estimate.Currency)
	require.Equal(t, "0.1", *estimate.Amount)
}

func TestAIComingWalletRejectsForeignGatewayAndCurrency(t *testing.T) {
	ctx := context.Background()
	calls := 0
	body := `{"object":"balance","balance":117.0714,"currency":"CNY"}`
	r := &Remote{Client: &http.Client{Transport: aiComingTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, aiComingDefaultBase+"/v1/balance", req.URL.String())
		require.Equal(t, "Bearer sk-synthetic-call", req.Header.Get("Authorization"))
		return aiComingTestResponse(body), nil
	})}}
	for _, base := range []string{"https://api.gptcoming.cn.other.test", "http://api.gptcoming.cn", "https://api.gptcoming.cn/private"} {
		_, err := r.aiComingWallet(ctx, base, "sk-synthetic-call")
		require.Error(t, err)
	}
	require.Zero(t, calls)
	balance, err := r.aiComingWallet(ctx, aiComingDefaultBase+"/v1/", "sk-synthetic-call")
	require.NoError(t, err)
	require.Equal(t, "117.0714", balance)
	body = `{"object":"balance","balance":117.0714,"currency":"USD"}`
	_, err = r.aiComingWallet(ctx, aiComingDefaultBase, "sk-synthetic-call")
	require.Error(t, err)
}

func TestAIComingRelayIntegration(t *testing.T) {
	dsn := os.Getenv("FORK_PRICING_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer root.Close()
	schema := "test_aicoming_" + randomToken()
	_, err = root.ExecContext(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	defer root.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer db.Close()
	_, err = db.ExecContext(ctx, `CREATE TABLE accounts(id bigint PRIMARY KEY,name text,type text,platform text,credentials jsonb,deleted_at timestamptz);
	 CREATE TABLE usage_logs(id bigint PRIMARY KEY,account_id bigint,created_at timestamptz);
	 INSERT INTO accounts VALUES(1,'one','apikey','openai','{"api_key":"sk-synthetic-first","base_url":"https://api.gptcoming.cn"}',NULL),
	 (2,'other','apikey','openai','{"api_key":"sk-synthetic-other","base_url":"https://example.test"}',NULL);`)
	require.NoError(t, err)
	for _, name := range []string{"252_fork_upstream_pricing", "254_fork_upstream_activity", "255_fork_relay_accounts", "257_fork_relay_key_confirmation", "260_fork_relay_aicoming", "261_fork_relay_credential_refresh"} {
		migration, err := os.ReadFile("../../../migrations/" + name + ".sql")
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	balanceKey := "Bearer sk-synthetic-first"
	r := &Remote{Client: &http.Client{Transport: aiComingTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == aiComingCatalogURL {
			require.Empty(t, req.Header.Get("Authorization"))
			return aiComingTestResponse(aiComingCatalogFixture), nil
		}
		require.Equal(t, aiComingDefaultBase+"/v1/balance", req.URL.String())
		require.Equal(t, balanceKey, req.Header.Get("Authorization"))
		return aiComingTestResponse(`{"object":"balance","balance":23.4567,"currency":"CNY"}`), nil
	})}}
	m := NewManager(&Store{DB: db}, r, nil)
	relay, err := m.SaveRelay(ctx, RelayAccount{Name: "AIComing", Provider: ProviderAIComing, LowBalance: "5"})
	require.NoError(t, err)
	require.False(t, relay.HasCredential)
	require.Error(t, m.BindRelay(ctx, relay.ID, 2, ""))
	require.NoError(t, m.BindRelay(ctx, relay.ID, 1, ""))
	require.NoError(t, m.autoRelayPricing(ctx, 1))
	require.NoError(t, m.SyncRelayWallet(ctx, relay.ID, true, time.Now()))
	state, err := m.Activity(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "CNY", state.WalletCurrency)
	require.Equal(t, "23.4567", *state.WalletBalance)
	result, err := m.Store.Comparison(ctx, "fixed", 1, 1, 50)
	require.NoError(t, err)
	require.Equal(t, "CNY", result.Items[0].Currency)
	_, err = m.Sync(ctx, 1, "manual")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE accounts SET credentials=jsonb_set(credentials,'{api_key}','"sk-synthetic-rotated"') WHERE id=1`)
	require.NoError(t, err)
	relay, err = m.Store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	require.Nil(t, relay.WalletBalance)
	balanceKey = "Bearer sk-synthetic-rotated"
	require.NoError(t, m.SyncRelayWallet(ctx, relay.ID, true, time.Now()))
	relay, err = m.Store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	require.Equal(t, "23.4567", *relay.WalletBalance)
}
