package upstreampricing

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Covers the new metadata lifecycle against an isolated schema and synthetic panel.
func TestRelayCatalogPersistenceOrderingAndAutoPricing(t *testing.T) {
	dsn := os.Getenv("FORK_PRICING_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer root.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	schema := "test_relay_catalog_" + randomToken()
	_, err = root.ExecContext(ctx, `CREATE SCHEMA `+schema)
	require.NoError(t, err)
	defer func() { _, _ = root.ExecContext(context.Background(), `DROP SCHEMA `+schema+` CASCADE`) }()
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
 INSERT INTO accounts VALUES(1,'local','apikey','openai','{"api_key":"sk-abcd-synthetic-wxyz"}',NULL);`)
	require.NoError(t, err)
	for _, file := range []string{"252_fork_upstream_pricing.sql", "254_fork_upstream_activity.sql", "255_fork_relay_accounts.sql", "257_fork_relay_key_confirmation.sql", "258_fork_relay_catalog_cache.sql", "260_fork_relay_aicoming.sql", "261_fork_relay_credential_refresh.sql"} {
		b, e := os.ReadFile("../../../migrations/" + file)
		require.NoError(t, e)
		_, e = db.ExecContext(ctx, string(b))
		require.NoError(t, e)
	}
	keyCalls, groupCalls := 0, 0
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
		if fail {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/api/v1/keys":
			keyCalls++
			_, _ = w.Write([]byte(`{"data":{"items":[{"id":11,"name":"upstream","key":"sk-abcd-synthetic-wxyz","group":{"id":7,"name":"paid"}}],"total":1}}`))
		case "/api/v1/keys/11":
			_, _ = w.Write([]byte(`{"data":{"id":11,"key":"abcd********wxyz","group":{"id":7,"name":"paid"}}}`))
		case "/api/v1/groups/available":
			groupCalls++
			_, _ = w.Write([]byte(`{"data":[{"id":7,"name":"paid","rate_multiplier":0.5}]}`))
		case "/api/v1/groups/rates":
			_, _ = w.Write([]byte(`{"data":{}}`))
		case "/api/v1/model-plaza":
			w.WriteHeader(404)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	store := &Store{DB: db}
	m := NewManager(store, NewRemote(""), timingTestCipher{})
	defer m.Stop()
	m.Remote.OfficialPrices = func() []Price { return []Price{{Model: "known", Mode: "token", Input: ptr("2"), Output: ptr("8")}} }
	relay, err := m.SaveRelay(ctx, RelayAccount{Name: "station", Provider: "sub2api", BaseURL: server.URL, Token: "synthetic-panel", Pinned: true, LowBalance: "5"})
	require.NoError(t, err)
	second, err := m.SaveRelay(ctx, RelayAccount{Name: "second", Provider: "sub2api", BaseURL: server.URL, Token: "synthetic-panel", LowBalance: "5"})
	require.NoError(t, err)
	keys, err := m.CachedRelayKeys(ctx, relay.ID, 1, false)
	require.NoError(t, err)
	require.Equal(t, "7", keys.Items[0].GroupID)
	require.NotNil(t, keys.CheckedAt)
	require.Equal(t, 1, keyCalls)
	var document string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT document::text FROM fork_relay_catalog_cache WHERE relay_id=$1 AND kind='keys'`, relay.ID).Scan(&document))
	require.NotContains(t, document, "synthetic-wxyz", "full inference Key must not enter metadata storage")
	restarted := NewManager(store, NewRemote(""), timingTestCipher{})
	defer restarted.Stop()
	_, err = restarted.CachedRelayKeys(ctx, relay.ID, 1, false)
	require.NoError(t, err)
	require.Equal(t, 1, keyCalls, "a new manager serves the saved cache")
	_, err = m.RelayGroups(ctx, relay.ID, false)
	require.NoError(t, err)
	_, err = m.RelayGroups(ctx, relay.ID, false)
	require.NoError(t, err)
	require.Equal(t, 1, groupCalls)
	require.False(t, m.relayCatalogDue(ctx, relay, "keys", 1))
	fail = true
	retained, err := m.CachedRelayKeys(ctx, relay.ID, 1, true)
	require.NoError(t, err)
	require.Len(t, retained.Items, 1)
	require.NotEmpty(t, retained.LastError)
	fail = false
	require.NoError(t, store.ReorderRelays(ctx, []int64{second.ID, relay.ID}))
	relays, err := store.Relays(ctx)
	require.NoError(t, err)
	require.Equal(t, second.ID, relays[0].ID)
	_, err = m.CachedRelayKeys(ctx, relay.ID, 1, false)
	require.NoError(t, err)
	require.Equal(t, 1, keyCalls, "ordering preserves the cache")
	require.Error(t, store.ReorderRelays(ctx, []int64{relay.ID, relay.ID}))
	require.Error(t, store.ReorderRelays(ctx, []int64{relay.ID}))
	require.NoError(t, m.BindRelayKey(ctx, relay.ID, 1, "11", "sk-abcd-synthetic-wxyz"))
	require.NoError(t, m.autoRelayPricing(ctx, 1))
	source, err := store.Source(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "paid", source.Config.Group)
	require.Equal(t, "7", source.Config.GroupID)
	require.NotNil(t, source.ActiveVersion)
	require.True(t, source.Config.Automatic)
	require.False(t, source.RelayNeedsReview)
	var catalog Catalog
	var blob []byte
	require.NoError(t, db.QueryRowContext(ctx, `SELECT catalog FROM fork_upstream_pricing_versions WHERE id=$1`, *source.ActiveVersion).Scan(&blob))
	require.NoError(t, json.Unmarshal(blob, &catalog))
	require.Equal(t, "builtin", catalog.PricingSource)
	before := *source.ActiveVersion
	require.NoError(t, m.autoRelayPricing(ctx, 1))
	source, err = store.Source(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, before, *source.ActiveVersion, "configured prices are preserved")
	old, err := store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE fork_relay_accounts SET revision=revision+1 WHERE id=$1`, relay.ID)
	require.NoError(t, err)
	require.ErrorIs(t, store.beginRelayCatalog(ctx, old, "keys", 1), ErrConflict)
	require.ErrorIs(t, store.finishRelayCatalog(ctx, old, "keys", 1, keys, nil), ErrConflict)
}
