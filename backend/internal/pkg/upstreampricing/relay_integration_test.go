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

func TestRelayMigrationWalletAndBindingsIntegration(t *testing.T) {
	dsn := os.Getenv("FORK_PRICING_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer root.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	schema := "test_relay_" + randomToken()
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
 INSERT INTO accounts VALUES(1,'one','apikey','openai','{"api_key":"synthetic-one"}',NULL),(2,'two','apikey','openai','{"api_key":"synthetic-two"}',NULL),(3,'three','apikey','openai','{"api_key":"synthetic-three"}',NULL);`)
	require.NoError(t, err)
	migrate := func(file string) {
		b, e := os.ReadFile("../../../migrations/" + file)
		require.NoError(t, e)
		_, e = db.ExecContext(ctx, string(b))
		require.NoError(t, e)
	}
	migrate("252_fork_upstream_pricing.sql")
	migrate("254_fork_upstream_activity.sql")
	store := &Store{DB: db}
	fp, err := store.AccountFingerprint(ctx, 1)
	require.NoError(t, err)
	cfg := Config{Provider: "sub2api", BaseURL: "https://legacy.example", Group: "old", GroupID: "7", IntervalMinutes: 60}
	_, err = db.ExecContext(ctx, `INSERT INTO fork_upstream_pricing_sources(account_id,config,credential,account_fingerprint,active_version) VALUES(1,$1,'fixture:synthetic-panel',$2,99),(2,$1,'fixture:synthetic-panel','second',NULL)`, string(encoded(cfg)), fp)
	require.NoError(t, err)
	migrate("255_fork_relay_accounts.sql")
	migrate("257_fork_relay_key_confirmation.sql")
	migrate("259_fork_relay_wallet_spend.sql")
	migrate("260_fork_relay_aicoming.sql")
	migrate("261_fork_relay_credential_refresh.sql")
	relays, err := store.Relays(ctx)
	require.NoError(t, err)
	require.Len(t, relays, 2, "same domain must not merge wallets")
	require.Equal(t, "fixture:synthetic-panel", relays[0].Credential)
	var version int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT active_version FROM fork_upstream_pricing_sources WHERE account_id=1`).Scan(&version))
	require.EqualValues(t, 99, version)
	calls := 0
	fail, mutate := false, false
	balance := "12.5"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/usage/stats" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"total_actual_cost": "1.236"}})
			return
		}
		require.Equal(t, "/api/v1/auth/me", r.URL.Path)
		calls++
		if mutate {
			_, e := db.ExecContext(ctx, `UPDATE fork_relay_accounts SET revision=revision+1`)
			require.NoError(t, e)
		}
		if fail {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]string{"balance": balance}})
	}))
	defer server.Close()
	manager := NewManager(store, NewRemote(""), timingTestCipher{})
	defer manager.Stop()
	relay, err := manager.SaveRelay(ctx, RelayAccount{Name: "shared", Provider: "sub2api", BaseURL: server.URL, Token: "synthetic-panel", Pinned: true, LowBalance: "5"})
	require.NoError(t, err)
	blob, err := json.Marshal(relay)
	require.NoError(t, err)
	require.NotContains(t, string(blob), "synthetic-panel")
	require.NoError(t, manager.BindRelayKey(ctx, relay.ID, 1, "11", "synthetic-one"))
	var confirmation string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT key_fingerprint FROM fork_relay_bindings WHERE account_id=1`).Scan(&confirmation))
	require.Equal(t, relayKeyFingerprint("synthetic-one"), confirmation)
	require.NoError(t, manager.BindRelay(ctx, relay.ID, 1, ""))
	require.NoError(t, db.QueryRowContext(ctx, `SELECT key_fingerprint FROM fork_relay_bindings WHERE account_id=1`).Scan(&confirmation))
	require.Equal(t, relayKeyFingerprint("synthetic-one"), confirmation, "re-saving the same station preserves confirmed mapping")
	require.NoError(t, manager.BindRelay(ctx, relay.ID, 2, "12"))
	source, err := store.Source(ctx, 1)
	require.NoError(t, err)
	require.True(t, source.RelayNeedsReview)
	require.Empty(t, source.Config.Group)
	source3, err := store.Source(ctx, 3)
	require.NoError(t, err)
	// Binding invalidates even previews created before the first source row exists.
	fp3, err := store.AccountFingerprint(ctx, 3)
	require.NoError(t, err)
	preview, err := store.SavePreview(ctx, 3, source3.Revision, cfg, "fixture:synthetic-panel", fp3, fixtureCatalog())
	require.NoError(t, err)
	require.NoError(t, manager.BindRelay(ctx, relay.ID, 3, "13"))
	_, err = store.ApplyPreview(ctx, 3, preview.ID)
	require.ErrorIs(t, err, ErrConflict)
	source3, err = store.Source(ctx, 3)
	require.NoError(t, err)
	require.True(t, source3.HasCredential)
	_, _, _, _, err = manager.prepare(ctx, 3, source3.Config)
	require.NoError(t, err, "first price setup reuses shared encrypted credential")
	now := time.Now().Add(time.Second)
	require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, false, now))
	require.Equal(t, 1, calls)
	wallets, err := store.Relays(ctx)
	require.NoError(t, err)
	require.NoError(t, store.LoadRelayWalletSpend(ctx, wallets, now))
	for _, wallet := range wallets {
		if wallet.ID == relay.ID {
			require.Equal(t, "1.236", *wallet.WalletTodaySpent)
		}
	}
	require.ErrorIs(t, manager.SyncRelayWallet(ctx, relay.ID, false, now.Add(time.Minute)), ErrBusy)
	require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, false, now.Add(5*time.Minute)))
	require.Equal(t, 1, calls, "idle cycle makes no remote call")
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs VALUES(1,1,$1),(2,2,$1)`, now.Add(6*time.Minute))
	require.NoError(t, err)
	balance = "0"
	require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, false, now.Add(10*time.Minute)))
	require.Equal(t, 2, calls, "two accounts share one query")
	relay, err = store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	require.Equal(t, "0", *relay.WalletBalance)
	state, err := manager.Activity(ctx, 3)
	require.NoError(t, err)
	require.Equal(t, "0", *state.WalletBalance, "wallet visible before prices are configured")
	// A failed/unfinished model call is observed before a usage row exists.
	manager.relayCalls.Store(int64(2), now.Add(11*time.Minute))
	manager.flushRelayCalls()
	fail = true
	refreshErr := manager.SyncRelayWallet(ctx, relay.ID, false, now.Add(15*time.Minute))
	require.ErrorContains(t, refreshErr, "/api/v1/auth/me · HTTP 401")
	relay, err = store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	require.Equal(t, "0", *relay.WalletBalance)
	require.Equal(t, refreshErr.Error(), relay.WalletError)
	require.WithinDuration(t, now.Add(15*time.Minute), *relay.WalletAttemptAt, time.Millisecond)
	require.WithinDuration(t, now.Add(10*time.Minute), *relay.WalletCheckedAt, time.Millisecond)
	require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, false, now.Add(20*time.Minute)))
	require.Equal(t, 3, calls, "failed attempts do not extend activity into idle cycles")
	fail = false
	balance = "-2.25"
	require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, true, now.Add(21*time.Minute)))
	relay, err = store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	require.Equal(t, "-2.25", *relay.WalletBalance)
	require.Empty(t, relay.WalletError)
	// Rebinding forces an immediate check, even with an existing successful snapshot.
	require.NoError(t, manager.BindRelay(ctx, relay.ID, 3, "13"))
	require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, false, now.Add(22*time.Minute)))
	require.Equal(t, 5, calls)
	edit := *relay
	edit.BaseURL = "https://other.example"
	edit.Token = "replacement"
	_, err = manager.SaveRelay(ctx, edit)
	require.Error(t, err)
	edit = *relay
	edit.Name = "renamed"
	_, err = manager.SaveRelay(ctx, edit)
	require.NoError(t, err)
	_, err = manager.SaveRelay(ctx, edit)
	require.ErrorIs(t, err, ErrConflict)
	relay, err = store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	require.Error(t, store.ArchiveRelay(ctx, relay.ID, relay.Revision))
	mutate = true
	require.ErrorIs(t, manager.SyncRelayWallet(ctx, relay.ID, true, now.Add(23*time.Minute)), ErrConflict)
	after, err := store.Relay(ctx, relay.ID)
	require.NoError(t, err)
	require.WithinDuration(t, now.Add(22*time.Minute), *after.WalletCheckedAt, time.Millisecond)
	for _, id := range []int64{1, 2, 3} {
		require.NoError(t, store.UnbindRelay(ctx, relay.ID, id))
	}
	require.NoError(t, store.ArchiveRelay(ctx, relay.ID, after.Revision))
	_, err = store.Relay(ctx, relay.ID)
	require.Error(t, err)

	t.Run("rotates the Sub2API login pair and keeps the prior pair on failure", func(t *testing.T) {
		now := time.Now().Truncate(time.Second).Add(time.Second)
		oldAccess := localBrowserTestJWT("42", now.Add(-time.Minute))
		newAccess := localBrowserTestJWT("42", now.Add(time.Hour))
		oldRefresh, newRefresh := "rt_synthetic_first", "rt_synthetic_second"
		refreshCalls := 0
		panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/auth/refresh":
				require.Equal(t, http.MethodPost, r.Method)
				require.Empty(t, r.Header.Get("Authorization"))
				var body map[string]string
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				refreshCalls++
				if refreshCalls == 1 {
					require.Equal(t, oldRefresh, body["refresh_token"])
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]string{"access_token": newAccess, "refresh_token": newRefresh}})
					return
				}
				require.Equal(t, newRefresh, body["refresh_token"])
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("untrusted response: " + newRefresh))
			case "/api/v1/auth/me":
				require.Equal(t, "Bearer "+newAccess, r.Header.Get("Authorization"))
				_, _ = w.Write([]byte(`{"code":0,"data":{"balance":10}}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer panel.Close()
		cipher, err := NewCredentialCipher("synthetic-local-encryption-key", nil)
		require.NoError(t, err)
		manager := NewManager(store, NewRemote(""), cipher)
		defer manager.Stop()
		relay, err := manager.SaveRelay(ctx, RelayAccount{Name: "rotating", Provider: "sub2api", BaseURL: panel.URL, Token: oldAccess, RefreshToken: &oldRefresh, LowBalance: "5"})
		require.NoError(t, err)
		require.NoError(t, manager.BindRelayKey(ctx, relay.ID, 3, "17", "synthetic-three"))
		require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, true, now))
		after, err := store.Relay(ctx, relay.ID)
		require.NoError(t, err)
		require.True(t, after.HasRefreshToken)
		require.Equal(t, "10", *after.WalletBalance)
		require.WithinDuration(t, now.Add(50*time.Minute), *after.RefreshAfter, time.Millisecond)
		plain, err := cipher.Decrypt(after.RefreshCredential)
		require.NoError(t, err)
		require.Equal(t, newRefresh, plain)
		source, err := store.Source(ctx, 3)
		require.NoError(t, err)
		require.Equal(t, after.Credential, source.Credential)
		require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, false, now.Add(5*time.Minute)))
		require.Equal(t, 1, refreshCalls)
		require.NoError(t, manager.SyncRelayWallet(ctx, relay.ID, false, *after.RefreshAfter))
		require.Equal(t, 2, refreshCalls, "idle relays must renew credentials too")
		failed, err := store.Relay(ctx, relay.ID)
		require.NoError(t, err)
		require.Equal(t, after.Credential, failed.Credential)
		require.Equal(t, after.RefreshCredential, failed.RefreshCredential)
		require.WithinDuration(t, after.RefreshAfter.Add(5*time.Minute), *failed.RefreshAfter, time.Millisecond)
		require.Contains(t, failed.RefreshError, "HTTP 403")
		public, err := json.Marshal(failed)
		require.NoError(t, err)
		require.NotContains(t, string(public), newRefresh)
		require.NotContains(t, string(public), newAccess)
		clear := ""
		failed.RefreshToken = &clear
		cleared, err := manager.SaveRelay(ctx, *failed)
		require.NoError(t, err)
		require.False(t, cleared.HasRefreshToken)
		require.Nil(t, cleared.RefreshAfter)
		require.Empty(t, cleared.RefreshError)
	})
}
