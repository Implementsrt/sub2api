package upstreampricing

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStandaloneWalletDoesNotFetchRequestDetails(t *testing.T) {
	dsn := os.Getenv("FORK_PRICING_TEST_DSN")
	if dsn == "" {
		t.Skip("set FORK_PRICING_TEST_DSN for isolated PostgreSQL tests")
	}
	root, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal("cannot open test database")
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	schema := "test_fork_activity_" + randomToken()
	_, err = root.ExecContext(ctx, `CREATE SCHEMA `+schema)
	require.NoError(t, err)
	defer func() { _, _ = root.ExecContext(context.Background(), `DROP SCHEMA `+schema+` CASCADE`) }()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("test DSN must be a PostgreSQL URL")
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := sql.Open("postgres", parsed.String())
	if err != nil {
		t.Fatal("cannot open isolated schema")
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `CREATE TABLE accounts(id bigint PRIMARY KEY,type text,platform text,credentials jsonb,deleted_at timestamptz);
 CREATE TABLE usage_logs(id bigint PRIMARY KEY,account_id bigint,user_id bigint,api_key_id bigint,request_id text,upstream_request_id text,model text,upstream_model text,created_at timestamptz,duration_ms bigint,first_token_ms bigint);`)
	require.NoError(t, err)
	for _, file := range []string{"252_fork_upstream_pricing.sql", "254_fork_upstream_activity.sql", "255_fork_relay_accounts.sql", "260_fork_relay_aicoming.sql", "261_fork_relay_credential_refresh.sql"} {
		body, readErr := os.ReadFile("../../../migrations/" + file)
		require.NoError(t, readErr)
		_, err = db.ExecContext(ctx, string(body))
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO accounts VALUES(1,'apikey','openai','{"base_url":"https://station.example","api_key":"synthetic-inference"}',NULL)`)
	require.NoError(t, err)
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, stationTimezone)
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs VALUES(1,1,1,1,'local-1','remote-1','m','m',$1,2000,300)`, now.Add(-time.Minute))
	require.NoError(t, err)
	store := &Store{DB: db}
	fp, err := store.AccountFingerprint(ctx, 1)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO fork_upstream_pricing_usage(usage_id,payload) VALUES(1,$1::jsonb)`, string(encoded(Usage{AccountID: 1, AccountFingerprint: fp, PricingAt: now.Add(-2 * time.Minute)})))
	require.NoError(t, err)
	detailCalls, walletCalls := 0, 0
	failWallet, mutate := false, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
		if r.URL.Path != "/api/v1/auth/me" {
			detailCalls++
			w.WriteHeader(http.StatusNotFound)
			return
		}
		walletCalls++
		if mutate {
			_, execErr := db.ExecContext(ctx, `UPDATE fork_upstream_pricing_sources SET revision=revision+1 WHERE account_id=1`)
			require.NoError(t, execErr)
		}
		if failWallet {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"balance":0}}`))
	}))
	defer server.Close()
	cfg := Config{Provider: "sub2api", BaseURL: server.URL, Group: "paid", GroupID: "1", IntervalMinutes: 60}
	_, err = db.ExecContext(ctx, `INSERT INTO fork_upstream_pricing_sources(account_id,revision,config,credential,account_fingerprint,active_version) VALUES(1,1,$1::jsonb,'fixture:synthetic-panel',$2,1)`, string(encoded(cfg)), fp)
	require.NoError(t, err)
	m := NewManager(store, NewRemote(""), timingTestCipher{})
	defer m.Stop()
	require.NoError(t, m.syncAccountWallet(ctx, 1, now))
	state, err := m.Activity(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "0", *state.WalletBalance)
	require.Equal(t, 1, walletCalls)
	require.ErrorIs(t, m.syncAccountWallet(ctx, 1, now.Add(2*time.Minute)), ErrBusy)
	require.NoError(t, m.syncAccountWallet(ctx, 1, now.Add(5*time.Minute)))
	require.Equal(t, 1, walletCalls, "idle cycles retain wallet without a remote request")
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs VALUES(2,1,1,1,'local-2','remote-2','m','m',$1,2500,300)`, now.Add(6*time.Minute))
	require.NoError(t, err)
	failWallet = true
	require.NoError(t, m.syncAccountWallet(ctx, 1, now.Add(10*time.Minute)))
	state, err = m.Activity(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "0", *state.WalletBalance)
	require.NotEmpty(t, state.WalletError)
	require.Equal(t, now.Unix(), state.WalletCheckedAt.Unix())
	failWallet = false
	require.NoError(t, m.syncAccountWallet(ctx, 1, now.Add(15*time.Minute)))
	state, err = m.Activity(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, state.WalletError)
	require.Equal(t, now.Add(15*time.Minute).Unix(), state.WalletCheckedAt.Unix())
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs VALUES(3,1,1,1,'local-3','remote-3','m','m',$1,2500,300)`, now.Add(19*time.Minute))
	require.NoError(t, err)
	mutate = true
	require.ErrorIs(t, m.syncAccountWallet(ctx, 1, now.Add(20*time.Minute)), ErrConflict)
	require.Zero(t, detailCalls, "only wallet endpoints are allowed even when local requests exist")
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM fork_upstream_activity_records`).Scan(&count))
	require.Zero(t, count, "removed detail synchronization cannot persist any new upstream records")
}
