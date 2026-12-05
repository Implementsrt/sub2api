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

func TestRelayTodaySpendUsesUpstreamActualAmounts(t *testing.T) {
	// UTC previous day is already the next day in the station timezone.
	now := time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC)
	for _, provider := range []string{"newapi", "sub2api"} {
		t.Run(provider, func(t *testing.T) {
			valid := true
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				require.Equal(t, "Bearer synthetic-panel", req.Header.Get("Authorization"))
				var data any
				switch req.URL.Path {
				case "/api/v1/usage/stats":
					require.Equal(t, "2026-12-06", req.URL.Query().Get("start_date"))
					require.Equal(t, "2026-12-06", req.URL.Query().Get("end_date"))
					require.Equal(t, "Asia/Shanghai", req.URL.Query().Get("timezone"))
					data = map[string]any{"total_cost": 999, "total_actual_cost": json.Number("1.236")}
					if !valid {
						data = map[string]any{"total_cost": 999}
					}
				case "/api/log/self/stat":
					require.Equal(t, "2", req.URL.Query().Get("type"))
					require.Equal(t, "1796486400", req.URL.Query().Get("start_timestamp"))
					require.Empty(t, req.URL.Query().Get("group"), "sum the panel login across every Key group")
					data = map[string]any{"quota": 618000}
					if !valid {
						data = map[string]any{"quota": "invalid"}
					}
				case "/api/status":
					data = map[string]any{"quota_per_unit": 500000}
				default:
					t.Errorf("unexpected path %s", req.URL.Path)
					w.WriteHeader(404)
					return
				}
				require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"data": data}))
			}))
			defer server.Close()
			remote := NewRemote("")
			got, err := remote.relayTodaySpend(context.Background(), Config{Provider: provider, BaseURL: server.URL, Token: "synthetic-panel"}, now)
			require.NoError(t, err)
			require.Equal(t, "1.236", got)
			valid = false
			_, err = remote.relayTodaySpend(context.Background(), Config{Provider: provider, BaseURL: server.URL, Token: "synthetic-panel"}, now)
			require.Error(t, err, "missing upstream spend must not be reported as zero")
		})
	}
}

func TestRelayTodaySpendSnapshotsStayScopedToIdentityAndDay(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	store := &Store{DB: db}
	now := time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC)
	relay := RelayAccount{ID: 1, Provider: "newapi", BaseURL: "https://example.com", Credential: "encrypted-fixture"}
	wallets := []RelayAccount{relay, {ID: 2, Provider: "newapi", Credential: "different"}}
	mock.ExpectQuery("SELECT relay_id,identity,amount").WithArgs("2026-12-06").WillReturnRows(sqlmock.NewRows([]string{"relay_id", "identity", "amount"}).AddRow(1, relayWalletIdentity(relay), "1.236").AddRow(2, "old-identity", "99"))
	require.NoError(t, store.LoadRelayWalletSpend(context.Background(), wallets, now))
	require.Equal(t, "1.236", *wallets[0].WalletTodaySpent)
	require.Nil(t, wallets[1].WalletTodaySpent)
	mock.ExpectQuery("SELECT relay_id,identity,amount").WithArgs("2026-12-07").WillReturnRows(sqlmock.NewRows([]string{"relay_id", "identity", "amount"}))
	require.NoError(t, store.LoadRelayWalletSpend(context.Background(), wallets, now.Add(24*time.Hour)))
	require.Nil(t, wallets[0].WalletTodaySpent, "yesterday is not today's spend")
	require.NoError(t, mock.ExpectationsWereMet())
}
