package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/stretchr/testify/require"
)

type relayProbeCipher struct{}

func (relayProbeCipher) Encrypt(v string) (string, error) { return v, nil }
func (relayProbeCipher) Decrypt(v string) (string, error) { return v, nil }

func TestRelayKeyRatesRunPeriodicallyWithoutMixingSiblingKeys(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.MatchExpectationsInOrder(false)
	var cycle atomic.Int32
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
		var data any
		switch r.URL.Path {
		case "/api/token/11":
			data = map[string]any{"id": 11, "group": "a", "key": "synt********key-a"}
		case "/api/token/12":
			data = map[string]any{"id": 12, "group": "b"}
		case "/api/token/11/key":
			t.Error("user-confirmed masked Key must sync without reveal permission")
			w.WriteHeader(http.StatusForbidden)
			return
		case "/api/token/12/key":
			data = map[string]any{"key": "synthetic-key-b"}
		case "/api/user/self/groups":
			if cycle.Load() == 2 {
				w.WriteHeader(503)
				return
			}
			rate := 0.25
			if cycle.Load() == 1 {
				rate = 0.4
			}
			data = map[string]any{"a": map[string]any{"ratio": rate}, "b": map[string]any{"ratio": 0.8}}
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()
	manager := upstreampricing.NewManager(&upstreampricing.Store{DB: db}, upstreampricing.NewRemote(""), relayProbeCipher{})
	defer manager.Stop()
	repo := &upstreamBillingProbeAccountRepo{accounts: map[int64]*Account{
		7: {ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Credentials: map[string]any{"api_key": "sk-synthetic-key-a", "base_url": "https://inference.example.com"}, Extra: map[string]any{UpstreamBillingProbeEnabledExtraKey: true, UpstreamBillingRateSyncEnabledExtraKey: true}},
		8: {ID: 8, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Credentials: map[string]any{"api_key": "sk-synthetic-key-b", "base_url": "https://inference.example.com"}, Extra: map[string]any{UpstreamBillingProbeEnabledExtraKey: true, UpstreamBillingRateSyncEnabledExtraKey: true}},
	}}
	svc := NewUpstreamBillingProbeService(repo, nil, nil)
	svc.relayPricing = manager
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	expectCycle := func() {
		for i, id := range []int64{7, 8} {
			mock.ExpectQuery("SELECT relay_id FROM fork_relay_bindings").WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"relay_id"}).AddRow(1))
			mock.ExpectQuery("SELECT id,name,provider").WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "provider", "base_url", "user_id", "credential", "recharge_url", "pinned", "sort_order", "low_balance", "revision", "wallet_balance", "wallet_checked_at", "wallet_attempt_at", "wallet_error", "next_wallet_at", "wallet_force", "refresh_credential", "refresh_after", "refresh_error"}).AddRow(1, "login", "newapi", server.URL, "42", "synthetic-panel", "", true, 0, "5", 1, nil, nil, nil, "", now, false, "", nil, ""))
			fingerprint := ""
			if id == 7 {
				fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte("synthetic-key-a")))
			}
			mock.ExpectQuery("SELECT remote_key_id,key_fingerprint FROM fork_relay_bindings").WithArgs(id, int64(1)).WillReturnRows(sqlmock.NewRows([]string{"remote_key_id", "key_fingerprint"}).AddRow([]string{"11", "12"}[i], fingerprint))
		}
	}
	expectCycle()
	require.NoError(t, svc.RunDue(context.Background()))
	require.InDelta(t, 0.25, *repo.accounts[7].RateMultiplier, 1e-9)
	require.InDelta(t, 0.8, *repo.accounts[8].RateMultiplier, 1e-9)
	require.Equal(t, "newapi", decodeUpstreamBillingProbeSnapshot(repo.accounts[7].Extra).Data["relay_provider"])
	firstCalls := calls.Load()
	require.NoError(t, svc.RunDue(context.Background()))
	require.Equal(t, firstCalls, calls.Load(), "not-yet-due accounts must not query upstream")
	now = now.Add(2 * time.Hour)
	cycle.Store(1)
	expectCycle()
	require.NoError(t, svc.RunDue(context.Background()))
	require.InDelta(t, 0.4, *repo.accounts[7].RateMultiplier, 1e-9)
	require.InDelta(t, 0.8, *repo.accounts[8].RateMultiplier, 1e-9)
	lastSuccess := decodeUpstreamBillingProbeSnapshot(repo.accounts[7].Extra).ReceivedAt
	now = now.Add(2 * time.Hour)
	cycle.Store(2)
	expectCycle()
	require.NoError(t, svc.RunDue(context.Background()))
	require.InDelta(t, 0.4, *repo.accounts[7].RateMultiplier, 1e-9)
	require.InDelta(t, 0.8, *repo.accounts[8].RateMultiplier, 1e-9)
	failed := decodeUpstreamBillingProbeSnapshot(repo.accounts[7].Extra)
	require.Equal(t, UpstreamBillingProbeStatusFailed, failed.Status)
	require.Contains(t, failed.LastError, "HTTP 503")
	require.NotContains(t, failed.LastError, "synthetic-panel")
	require.Equal(t, lastSuccess, failed.ReceivedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}
