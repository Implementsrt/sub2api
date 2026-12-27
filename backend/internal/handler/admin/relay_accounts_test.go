package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreampricing"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type relayImportAccountService struct {
	service.AdminService
	input         *service.CreateAccountInput
	groups        []service.Group
	groupPlatform string
}

func (s *relayImportAccountService) GetAllGroupsByPlatform(_ context.Context, platform string) ([]service.Group, error) {
	s.groupPlatform = platform
	return s.groups, nil
}

func (s *relayImportAccountService) CreateAccount(_ context.Context, input *service.CreateAccountInput) (*service.Account, error) {
	s.input = input
	return &service.Account{ID: 9}, nil
}

type relayImportCipher struct{}

func (relayImportCipher) Encrypt(v string) (string, error) { return v, nil }
func (relayImportCipher) Decrypt(v string) (string, error) { return v, nil }

func TestRelayImportKeepsMultiplierOnKeyAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, platform := range []string{"openai", "anthropic", "claude"} {
		canonicalPlatform := platform
		if platform == "claude" {
			canonicalPlatform = "anthropic"
		}
		for _, scenario := range []struct {
			rate, key, profileField, override string
			concurrency                       int
			proxyID, groupID                  int64
		}{
			{"0", "", `,"concurrency":5`, `,"group_ids":[]`, 10, 0, 0},
			{"0.25", "", `,"concurrency":24`, `,"proxy_id":7`, 24, 7, 0},
			{"null", "", "", `,"proxy_id":null`, 10, 0, 0},
			{"-1", "", "", "", 0, 0, 0},
			{"0.25", "sk-synthetic-call-key", `,"concurrency":24`, `,"concurrency":12,"group_ids":[23]`, 12, 0, 23},
		} {
			rate := scenario.rate
			t.Run(platform+"/"+rate+"/"+scenario.key, func(t *testing.T) {
				db, mock, err := sqlmock.New()
				require.NoError(t, err)
				defer db.Close()
				remoteCalls := 0
				remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					remoteCalls++
					require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
					if r.URL.Path == "/api/user/self" {
						_, _ = w.Write([]byte(`{"data":{"id":42` + scenario.profileField + `}}`))
						return
					}
					if scenario.key != "" {
						require.Equal(t, "/api/token/13", r.URL.Path)
						require.Equal(t, http.MethodGet, r.Method)
						_, _ = w.Write([]byte(`{"data":{"id":13,"key":"synt********key"}}`))
						return
					}
					require.Equal(t, "/api/token/13/key", r.URL.Path)
					_, _ = w.Write([]byte(`{"data":{"key":"synthetic-call-key"}}`))
				}))
				defer remote.Close()
				manager := upstreampricing.NewManager(&upstreampricing.Store{DB: db}, upstreampricing.NewRemote(""), relayImportCipher{})
				defer manager.Stop()
				pricing := NewUpstreamPricingHandler(&service.UpstreamPricingService{Manager: manager})
				created := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
				svc := &relayImportAccountService{
					groups: []service.Group{
						{ID: 1, Name: "default", CreatedAt: created},
						{ID: 2, Name: "OAuth", CreatedAt: created.Add(time.Hour), RequireOAuthOnly: true},
						{ID: 3, Name: "older", CreatedAt: created.Add(-time.Hour)},
					},
				}
				h := &AccountHandler{adminService: svc}
				if rate != "-1" {
					mock.ExpectBegin()
					mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectQuery("SELECT b.account_id").WillReturnRows(sqlmock.NewRows([]string{"account_id"}))
					for i := 0; i < 2; i++ {
						mock.ExpectQuery("SELECT id,name,provider").WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "provider", "base_url", "user_id", "credential", "recharge_url", "pinned", "sort_order", "low_balance", "revision", "wallet_balance", "wallet_checked_at", "wallet_attempt_at", "wallet_error", "next_wallet_at", "wallet_force", "refresh_credential", "refresh_after", "refresh_error"}).AddRow(1, "login", "newapi", remote.URL, "42", "synthetic-panel", "", true, 0, "5", 1, nil, nil, nil, "", time.Now(), false, "", nil, ""))
					}
					mock.ExpectBegin()
					mock.ExpectQuery("SELECT provider FROM fork_relay_accounts").WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"provider"}).AddRow("newapi"))
					mock.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs(int64(-9)).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectQuery("SELECT type, platform, credentials FROM accounts").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"type", "platform", "credentials"}).AddRow("apikey", canonicalPlatform, []byte(`{"api_key":"sk-synthetic-call-key","base_url":"https://inference.example.com"}`)))
					mock.ExpectExec("INSERT INTO fork_relay_bindings").WithArgs(int64(9), int64(1), "13", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectExec("INSERT INTO fork_upstream_pricing_sources").WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectExec("UPDATE fork_relay_accounts SET next_wallet_at").WithArgs(int64(1)).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectCommit()
					mock.ExpectCommit()
				}
				body := `{"name":"Key C","platform":"` + platform + `","base_url":"https://inference.example.com","rate_multiplier":` + rate + `,"api_key":"` + scenario.key + `"` + scenario.override + `}`
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Params = gin.Params{{Key: "relayId", Value: "1"}, {Key: "keyId", Value: "13"}}
				c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
				h.ImportRelayKey(pricing)(c)
				if rate == "-1" {
					require.Equal(t, 400, w.Code)
					require.Nil(t, svc.input)
					require.Zero(t, remoteCalls)
				} else {
					require.Equal(t, 200, w.Code, w.Body.String())
					require.NotNil(t, svc.input)
					if rate == "null" {
						require.Nil(t, svc.input.RateMultiplier)
					} else {
						var expected float64
						require.NoError(t, json.Unmarshal([]byte(rate), &expected))
						require.NotNil(t, svc.input.RateMultiplier)
						require.Equal(t, expected, *svc.input.RateMultiplier)
					}
					require.Equal(t, "apikey", svc.input.Type)
					require.Equal(t, scenario.concurrency, svc.input.Concurrency)
					if scenario.proxyID != 0 {
						require.NotNil(t, svc.input.ProxyID)
						require.Equal(t, scenario.proxyID, *svc.input.ProxyID)
					} else {
						require.Nil(t, svc.input.ProxyID)
					}
					require.Equal(t, canonicalPlatform, svc.input.Platform)
					require.Equal(t, "sk-synthetic-call-key", svc.input.Credentials["api_key"])
					require.Equal(t, "https://inference.example.com", svc.input.Credentials["base_url"])
					if scenario.groupID == 0 {
						require.Equal(t, canonicalPlatform, svc.groupPlatform)
						require.Equal(t, []int64{1}, svc.input.GroupIDs)
					} else {
						require.Empty(t, svc.groupPlatform)
						require.Equal(t, []int64{scenario.groupID}, svc.input.GroupIDs)
					}
					require.NotNil(t, svc.input.ProbeEnabled)
					require.True(t, *svc.input.ProbeEnabled)
					require.NotNil(t, svc.input.RateSyncEnabled)
					require.True(t, *svc.input.RateSyncEnabled)
					require.NotContains(t, w.Body.String(), "synthetic-")
					require.Equal(t, 2, remoteCalls)
				}
				require.NoError(t, mock.ExpectationsWereMet())
			})
		}
	}
}

func TestRelayImportRequiresEligibleGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	manager := upstreampricing.NewManager(&upstreampricing.Store{DB: db}, upstreampricing.NewRemote(""), relayImportCipher{})
	defer manager.Stop()
	pricing := NewUpstreamPricingHandler(&service.UpstreamPricingService{Manager: manager})
	svc := &relayImportAccountService{groups: []service.Group{{ID: 2, RequireOAuthOnly: true}}}
	h := &AccountHandler{adminService: svc}
	mock.ExpectBegin()
	mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT b.account_id").WillReturnRows(sqlmock.NewRows([]string{"account_id"}))
	mock.ExpectRollback()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "relayId", Value: "1"}, {Key: "keyId", Value: "13"}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(
		`{"name":"Key C","platform":"claude","base_url":"https://inference.example.com","group_ids":[]}`,
	))
	c.Request.Header.Set("Content-Type", "application/json")
	h.ImportRelayKey(pricing)(c)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Equal(t, service.PlatformAnthropic, svc.groupPlatform)
	require.Nil(t, svc.input)
	require.NoError(t, mock.ExpectationsWereMet())
}
