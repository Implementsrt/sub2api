package upstreampricing

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelayKeyRateMigrationPreservesLastValuesAndSchedulesExistingBindings(t *testing.T) {
	dsn := os.Getenv("FORK_PRICING_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer root.Close()
	schema := "test_key_rate_" + randomToken()
	_, err = root.Exec(`CREATE SCHEMA ` + schema)
	require.NoError(t, err)
	defer root.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE accounts(id bigint PRIMARY KEY,type text,deleted_at timestamptz,extra jsonb,rate_multiplier numeric,updated_at timestamptz);
 CREATE TABLE fork_relay_accounts(id bigint PRIMARY KEY,archived_at timestamptz);
 CREATE TABLE fork_relay_bindings(account_id bigint PRIMARY KEY,relay_id bigint);
 CREATE TABLE scheduler_outbox(event_type text,account_id bigint);
 INSERT INTO accounts VALUES
 (1,'apikey',NULL,'{"upstream_billing_probe":{"status":"ok","data":{"resolved_rate_multiplier":0.25},"received_at":"2026-12-01T00:00:00Z","next_probe_at":"2026-12-07T00:00:00Z"}}',0.25,NOW()),
 (2,'apikey',NULL,'{"upstream_billing_probe_enabled":true,"upstream_billing_rate_sync_enabled":true,"upstream_billing_probe":{"status":"unsupported","next_probe_at":"2026-12-07T00:00:00Z"}}',0.8,NOW()),
 (3,'apikey',NULL,'{}',1,NOW()), (4,'apikey',NOW(),'{}',1,NOW());
 INSERT INTO fork_relay_accounts VALUES(1,NULL);
 INSERT INTO fork_relay_bindings VALUES(1,1),(2,1),(4,1);`)
	require.NoError(t, err)
	b, err := os.ReadFile("../../../migrations/256_fork_relay_key_rate_sync.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), string(b))
	require.NoError(t, err)
	var enabled bool
	var rate, lastSuccess, data string
	var next sql.NullString
	require.NoError(t, db.QueryRow(`SELECT extra @> '{"upstream_billing_probe_enabled":true,"upstream_billing_rate_sync_enabled":true}',rate_multiplier::text,extra#>>'{upstream_billing_probe,received_at}',extra#>>'{upstream_billing_probe,data,resolved_rate_multiplier}',extra#>>'{upstream_billing_probe,next_probe_at}' FROM accounts WHERE id=1`).Scan(&enabled, &rate, &lastSuccess, &data, &next))
	require.True(t, enabled)
	require.Equal(t, "0.25", rate)
	require.Equal(t, "0.25", data)
	require.Equal(t, "2026-12-01T00:00:00Z", lastSuccess)
	require.False(t, next.Valid)
	require.NoError(t, db.QueryRow(`SELECT extra#>>'{upstream_billing_probe,next_probe_at}' FROM accounts WHERE id=2`).Scan(&next))
	require.False(t, next.Valid, "already-enabled unsupported bindings must be retried with the new adapter")
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM scheduler_outbox WHERE event_type='account_changed'`).Scan(&count))
	require.Equal(t, 2, count)
	_, err = db.Exec(`UPDATE accounts SET extra=jsonb_set(extra,'{upstream_billing_probe,next_probe_at}','"2026-12-07T00:00:00Z"') WHERE id IN(1,2)`)
	require.NoError(t, err)
	store := &Store{DB: db}
	require.NoError(t, store.ScheduleRelayKeyRate(context.Background(), 1, 1))
	require.NoError(t, db.QueryRow(`SELECT extra#>>'{upstream_billing_probe,next_probe_at}',rate_multiplier::text,extra#>>'{upstream_billing_probe,received_at}',extra#>>'{upstream_billing_probe,data,resolved_rate_multiplier}' FROM accounts WHERE id=1`).Scan(&next, &rate, &lastSuccess, &data))
	require.False(t, next.Valid, "rebinding queues the verified Key without an old backoff")
	require.Equal(t, "0.25", rate)
	require.Equal(t, "0.25", data)
	require.Equal(t, "2026-12-01T00:00:00Z", lastSuccess)
	require.NoError(t, db.QueryRow(`SELECT extra#>>'{upstream_billing_probe,next_probe_at}' FROM accounts WHERE id=2`).Scan(&next))
	require.True(t, next.Valid, "a sibling Key keeps its own schedule")
	require.ErrorIs(t, store.ScheduleRelayKeyRate(context.Background(), 1, 3), ErrConflict)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE id IN(3,4) AND extra='{}'`).Scan(&count))
	require.Equal(t, 2, count)
}
