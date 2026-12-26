package upstreampricing

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRelayDeleteRequiresUnbindingAndPreservesHistoryIntegration(t *testing.T) {
	dsn := os.Getenv("FORK_PRICING_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer root.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	schema := "test_relay_delete_" + randomToken()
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
INSERT INTO accounts VALUES (7,'active','apikey','openai','{}',NULL),(8,'deleted','apikey','openai','{}',NOW());
INSERT INTO usage_logs VALUES (1,7,NOW());`)
	require.NoError(t, err)
	for _, file := range []string{"252_fork_upstream_pricing.sql", "255_fork_relay_accounts.sql", "258_fork_relay_catalog_cache.sql", "259_fork_relay_wallet_spend.sql", "260_fork_relay_aicoming.sql", "261_fork_relay_credential_refresh.sql"} {
		body, readErr := os.ReadFile("../../../migrations/" + file)
		require.NoError(t, readErr)
		_, err = db.ExecContext(ctx, string(body))
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO fork_relay_accounts(id,name,provider,base_url,credential) VALUES(1,'fixture','newapi','https://relay.example','fixture-panel');
INSERT INTO fork_relay_bindings(account_id,relay_id) VALUES(7,1),(8,1);
INSERT INTO fork_relay_catalog_cache(relay_id,kind,document,revision) VALUES(1,'keys','{}',1);
INSERT INTO fork_relay_wallet_spend(relay_id,identity,day,amount,checked_at) VALUES(1,'fixture','2026-12-07','1.25',NOW());
INSERT INTO fork_upstream_pricing_versions(id,account_id,config,account_fingerprint,catalog,fingerprint) VALUES(1,7,'{}','fixture','{}','fixture');
INSERT INTO fork_upstream_pricing_sources(account_id,config,credential,account_fingerprint,active_version) VALUES(7,'{}','fixture-pricing','fixture',1);
INSERT INTO fork_upstream_pricing_usage(usage_id,version_id,payload) VALUES(1,1,'{}');`)
	require.NoError(t, err)
	store := &Store{DB: db}
	count := func(table string, want int) {
		t.Helper()
		var got int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&got))
		require.Equal(t, want, got, table)
	}
	require.ErrorContains(t, store.DeleteRelay(ctx, 1, 1), "请先解除全部 Key 绑定")
	count("fork_relay_accounts", 1)
	count("fork_relay_catalog_cache", 1)
	count("fork_relay_wallet_spend", 1)
	count("fork_relay_bindings", 2)
	require.NoError(t, store.UnbindRelay(ctx, 1, 7))
	require.ErrorIs(t, store.DeleteRelay(ctx, 1, 99), ErrConflict)
	count("fork_relay_accounts", 1)
	require.NoError(t, store.DeleteRelay(ctx, 1, 1))
	for _, table := range []string{"fork_relay_accounts", "fork_relay_bindings", "fork_relay_catalog_cache", "fork_relay_wallet_spend"} {
		count(table, 0)
	}
	count("accounts", 2)
	count("usage_logs", 1)
	count("fork_upstream_pricing_versions", 1)
	count("fork_upstream_pricing_usage", 1)
	var activeVersion int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT active_version FROM fork_upstream_pricing_sources WHERE account_id=7`).Scan(&activeVersion))
	require.Equal(t, int64(1), activeVersion)
	require.ErrorContains(t, store.DeleteRelay(ctx, 1, 1), "不存在或已删除")
}
