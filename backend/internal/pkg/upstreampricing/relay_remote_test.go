package upstreampricing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelayKeysNeverReturnSecretsInList(t *testing.T) {
	for _, provider := range []string{"newapi", "sub2api"} {
		t.Run(provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
				require.Equal(t, "50", r.URL.Query().Get("page_size"))
				if provider == "newapi" {
					require.Equal(t, "/api/token/", r.URL.Path)
					require.Equal(t, "2", r.URL.Query().Get("p"))
				} else {
					require.Equal(t, "/api/v1/keys", r.URL.Path)
					require.Equal(t, "2", r.URL.Query().Get("page"))
				}
				_, _ = w.Write([]byte(`{"data":{"items":[{"id":3,"name":"test","key":"synthetic-private-call-key","group":{"name":"g"},"group_id":9,"status":"active"}],"total":60}}`))
			}))
			defer server.Close()
			result, err := NewRemote("").relayKeys(context.Background(), Config{Provider: provider, BaseURL: server.URL, Token: "synthetic-panel"}, 2)
			require.NoError(t, err)
			require.Equal(t, "3", result.Items[0].ID)
			require.Equal(t, "g", result.Items[0].Group)
			b, err := json.Marshal(result)
			require.NoError(t, err)
			require.NotContains(t, string(b), "synthetic-private")
		})
	}
}
func TestRelayKeyHintsExposeOnlyMaskedValues(t *testing.T) {
	for _, tc := range []struct{ value, hint, format string }{
		{"", "", "missing"},
		{"synthetic-private-call-key", "", "full"},
		{"sk-abcd********wxyz", "sk-abcd********wxyz", "masked"},
		{"abcd…wxyz", "abcd…wxyz", "masked"},
		{"abcd...wxyz", "abcd...wxyz", "masked"},
		{"too-many-visible-characters*should-not-be-shown", "", "masked"},
		{"abcd***\nwxyz", "", "masked"},
	} {
		hint, format := relayKeyHint(tc.value)
		require.Equal(t, tc.hint, hint)
		require.Equal(t, tc.format, format)
	}
}

func TestRelaySecretRequiresFullKey(t *testing.T) {
	for _, provider := range []string{"newapi", "sub2api"} {
		for _, key := range []string{"synthetic-full-key", "sk-***masked", ""} {
			t.Run(provider+key, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if provider == "newapi" {
						require.Equal(t, http.MethodPost, r.Method)
						require.Equal(t, "/api/token/3/key", r.URL.Path)
					} else {
						require.Equal(t, http.MethodGet, r.Method)
						require.Equal(t, "/api/v1/keys/3", r.URL.Path)
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"key": key}})
				}))
				defer server.Close()
				result, err := NewRemote("").relayKeySecret(context.Background(), Config{Provider: provider, BaseURL: server.URL, Token: "synthetic-panel"}, "3")
				if key != "synthetic-full-key" {
					require.Error(t, err)
					require.Empty(t, result)
				} else {
					require.NoError(t, err)
					if provider == "newapi" {
						require.Equal(t, "sk-"+key, result)
					} else {
						require.Equal(t, key, result)
					}
				}
			})
		}
	}
}
func TestRelaySecretSupportsLegacyNewAPIDetail(t *testing.T) {
	for _, key := range []string{"synthetic-full-legacy-key", "synthetic*****key"} {
		t.Run(key, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
				switch r.URL.Path {
				case "/api/token/3/key":
					require.Equal(t, http.MethodPost, r.Method)
					w.WriteHeader(http.StatusNotFound)
				case "/api/token/3":
					require.Equal(t, http.MethodGet, r.Method)
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 3, "key": key}})
				default:
					t.Errorf("unexpected endpoint %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			result, err := NewRemote("").relayKeySecret(context.Background(), Config{Provider: "newapi", BaseURL: server.URL, Token: "synthetic-panel"}, "3")
			if key == "synthetic-full-legacy-key" {
				require.NoError(t, err)
				require.Equal(t, "sk-"+key, result)
			} else {
				require.Error(t, err)
				require.Empty(t, result)
				require.Contains(t, err.Error(), "HTTP 404")
				require.Contains(t, err.Error(), "详情未返回完整 Key")
			}
		})
	}
}

func TestValidateRelayURLs(t *testing.T) {
	v := RelayAccount{Name: "primary", Provider: "newapi", BaseURL: "https://example.com/", LowBalance: "5", RechargeURL: "javascript:alert(1)"}
	require.Error(t, ValidateRelay(&v))
	v.RechargeURL = "https://example.com/topup"
	require.NoError(t, ValidateRelay(&v))
	require.Equal(t, "https://example.com", v.BaseURL)
	v.BaseURL = "https://username:password@example.com"
	require.Error(t, ValidateRelay(&v))
}

func TestPanelCredentialsAcceptBearerPrefix(t *testing.T) {
	for _, provider := range []string{"newapi", "sub2api"} {
		for _, tc := range []struct{ name, input, want string }{
			{"bare", "synthetic-panel", "synthetic-panel"},
			{"surrounding_spaces", "  synthetic-panel \t", "synthetic-panel"},
			{"header_value", "Bearer synthetic-panel", "synthetic-panel"},
			{"case_and_spaces", " \t bEaReR   synthetic-panel \t", "synthetic-panel"},
			{"tab_separator", "bearer\tsynthetic-panel", "synthetic-panel"},
			{"token_starting_with_bearer", "Bearer-synthetic-panel", "Bearer-synthetic-panel"},
		} {
			t.Run(provider+"/"+tc.name, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.Equal(t, "Bearer "+tc.want, r.Header.Get("Authorization"))
					_, _ = w.Write([]byte(`{"data":{"items":[],"total":0}}`))
				}))
				defer server.Close()
				config := Config{Provider: provider, BaseURL: server.URL, Token: tc.input}
				require.NoError(t, ValidateConfig(&config))
				require.Equal(t, tc.want, config.Token)
				relay := RelayAccount{Name: "primary", Provider: provider, BaseURL: server.URL, Token: tc.input, LowBalance: "5"}
				require.NoError(t, ValidateRelay(&relay))
				require.Equal(t, tc.want, relay.Token, "save only the normalized credential")
				// Existing stored credentials also pass through the request adapter.
				config.Token = tc.input
				_, err := NewRemote("").relayKeys(context.Background(), config, 1)
				require.NoError(t, err)
			})
		}
	}
}
