package upstreampricing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelayBuiltinReferenceFallback(t *testing.T) {
	for _, status := range []int{404, 405, 401, 403} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/groups/available":
					_, _ = w.Write([]byte(`{"data":[{"id":7,"name":"paid","rate_multiplier":0.5}]}`))
				case "/api/v1/groups/rates":
					_, _ = w.Write([]byte(`{"data":{}}`))
				case "/api/v1/model-plaza":
					w.WriteHeader(status)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			remote := NewRemote("")
			remote.OfficialPrices = func() []Price {
				return []Price{{Model: "known", Mode: "token", Input: ptr("2"), Output: ptr("8"), InputTokenLimit: 1000}}
			}
			cfg := Config{Provider: "sub2api", BaseURL: server.URL, Token: "synthetic-panel", Group: "paid", GroupID: "7"}
			cat, err := remote.Fetch(context.Background(), cfg)
			if status == 401 || status == 403 {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "builtin", cat.PricingSource)
			require.Equal(t, "0.5", cat.Group.Multiplier)
			estimate := Calculate(cat, Usage{Model: "known", Input: 100, Output: 10})
			require.Equal(t, "estimated", estimate.Status)
			require.Equal(t, "0.00014", *estimate.Amount)
			require.Equal(t, "unavailable", Calculate(cat, Usage{Model: "unknown", Input: 1}).Status)
			require.Contains(t, Calculate(cat, Usage{Model: "known", Input: 1001}).Reason, "上下文")
			cfg.ModelPriceGroupID = "99"
			_, err = remote.Fetch(context.Background(), cfg)
			require.Error(t, err, "an explicit price-source group must not silently switch to references")
		})
	}
}

func TestRelayAutomaticGroupSelection(t *testing.T) {
	key := relayMetadataGroup(payload(t, `{"id":11,"group":{"id":7,"name":"paid"}}`))
	group, err := selectRelayPricingGroup(key, []Group{{ID: "7", Name: "paid", Multiplier: "0.5"}, {ID: "8", Name: "other", Multiplier: "1"}})
	require.NoError(t, err)
	require.Equal(t, "7", group.ID)
	_, err = selectRelayPricingGroup(key, []Group{{ID: "8", Name: "paid"}})
	require.Error(t, err, "a conflicting ID cannot be matched by name")
	_, err = selectRelayPricingGroup(&RelayKey{Group: "paid"}, []Group{{Name: "paid"}, {Name: "paid"}})
	require.Error(t, err)
	_, err = selectRelayPricingGroup(&RelayKey{Group: "auto"}, []Group{{Name: "auto"}})
	require.Error(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/keys/11", r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": 11, "key": "abcd********wxyz", "group": map[string]any{"id": 7, "name": "paid"}}})
	}))
	defer server.Close()
	cfg := Config{Provider: "sub2api", BaseURL: server.URL, Token: "synthetic-panel"}
	key, err = NewRemote("").relayPricingKey(context.Background(), cfg, "11", "sk-abcd-synthetic-wxyz", relayKeyFingerprint("sk-abcd-synthetic-wxyz"))
	require.NoError(t, err)
	require.Equal(t, "7", key.GroupID)
	_, err = NewRemote("").relayPricingKey(context.Background(), cfg, "11", "sk-abcd-changed-wxyz", relayKeyFingerprint("sk-abcd-synthetic-wxyz"))
	require.ErrorIs(t, err, ErrConflict)
}
