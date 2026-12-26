package upstreampricing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestConfirmedMaskedKeySyncDoesNotRequireReveal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/token/11", r.URL.Path)
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 11, "key": "abcd********wxyz", "group": "key-a"}})
	}))
	defer server.Close()
	remote := NewRemote("")
	c := Config{Provider: "newapi", BaseURL: server.URL, Token: "synthetic-panel"}
	key, err := remote.confirmedNewAPIKey(context.Background(), c, "11", "sk-abcd-synthetic-wxyz", relayKeyFingerprint("abcd-synthetic-wxyz"))
	require.NoError(t, err)
	require.Equal(t, "key-a", key.Group)
	_, err = remote.confirmedNewAPIKey(context.Background(), c, "11", "sk-abcd-changed-wxyz", relayKeyFingerprint("abcd-synthetic-wxyz"))
	require.Error(t, err, "even a matching mask must not confirm a changed local Key")
	_, err = remote.confirmedNewAPIKey(context.Background(), c, "11", "sk-xxxx-synthetic-yyyy", relayKeyFingerprint("xxxx-synthetic-yyyy"))
	require.Error(t, err, "a changed remote mask must reject the association")
}

func TestResolveSuppliedKeyAcceptsMaskAndRejectsWrongSelection(t *testing.T) {
	for _, supplied := range []string{"sk-abcd-synthetic-wxyz", "sk-xxxx-wrong-yyyy", "sk-abcd****wxyz"} {
		t.Run(supplied, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/api/token/11", r.URL.Path)
				require.Equal(t, http.MethodGet, r.Method)
				_, _ = w.Write([]byte(`{"data":{"id":11,"key":"abcd********wxyz"}}`))
			}))
			defer server.Close()
			m := NewManager(&Store{DB: db}, NewRemote(""), timingTestCipher{})
			defer m.Stop()
			if supplied != "sk-abcd****wxyz" {
				mock.ExpectQuery("SELECT id,name,provider").WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "provider", "base_url", "user_id", "credential", "recharge_url", "pinned", "sort_order", "low_balance", "revision", "wallet_balance", "wallet_checked_at", "wallet_attempt_at", "wallet_error", "next_wallet_at", "wallet_force", "refresh_credential", "refresh_after", "refresh_error"}).AddRow(1, "login", "newapi", server.URL, "42", "fixture:synthetic-panel", "", true, 0, "5", 1, nil, nil, nil, "", time.Now(), false, "", nil, ""))
			}
			key, err := m.ResolveRelayKey(context.Background(), 1, "11", supplied)
			if supplied == "sk-abcd-synthetic-wxyz" {
				require.NoError(t, err)
				require.Equal(t, supplied, key)
			} else {
				require.Error(t, err)
				require.Empty(t, key)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
