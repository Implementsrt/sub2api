package upstreampricing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFindNewAPIKeyVerifiesMaskedCandidatesAndPreservesKeyGroup(t *testing.T) {
	for _, knownID := range []string{"", "2"} {
		t.Run(knownID, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Empty(t, r.URL.Query().Get("token"), "credentials must never be sent in a URL")
				var body any
				switch r.URL.Path {
				case "/api/token/":
					body = map[string]any{"items": []any{map[string]any{"id": 1, "key": "abcd**********wxyz", "group": "wrong"}, map[string]any{"id": 2, "key": "abcd**********wxyz", "group": "key-b"}}, "total": 2}
				case "/api/token/2":
					body = map[string]any{"id": 2, "group": "key-b"}
				case "/api/token/1/key":
					body = map[string]any{"key": "abcd-collision-wxyz"}
				case "/api/token/2/key":
					body = map[string]any{"key": "abcd-correct-wxyz"}
				default:
					t.Errorf("unexpected endpoint %s", r.URL.Path)
					w.WriteHeader(404)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
			}))
			defer server.Close()
			remote := NewRemote("")
			key, err := remote.findNewAPIKey(context.Background(), Config{Provider: "newapi", BaseURL: server.URL, Token: "synthetic-panel"}, knownID, "sk-abcd-correct-wxyz")
			require.NoError(t, err)
			require.Equal(t, "2", key.ID)
			require.Equal(t, "key-b", key.Group)
			if knownID != "" {
				_, err = remote.findNewAPIKey(context.Background(), Config{Provider: "newapi", BaseURL: server.URL}, knownID, "sk-another-key")
				require.Error(t, err, "a changed local Key must not inherit its old Key's rate")
			}
		})
	}
}

func TestFindNewAPIKeyMatchesFullLegacyMetadataWithoutReveal(t *testing.T) {
	for _, knownID := range []string{"", "2"} {
		t.Run(knownID, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "Bearer synthetic-panel", r.Header.Get("Authorization"))
				var data any
				switch r.URL.Path {
				case "/api/token/":
					data = map[string]any{"items": []any{map[string]any{"id": 1, "key": "synthetic-wrong-key", "group": "wrong"}, map[string]any{"id": 2, "key": "synthetic-correct-key", "group": "key-b"}}, "total": 2}
				case "/api/token/2":
					data = map[string]any{"id": 2, "key": "synthetic-correct-key", "group": "key-b"}
				default:
					t.Errorf("legacy full metadata must not need reveal: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			defer server.Close()
			key, err := NewRemote("").findNewAPIKey(context.Background(), Config{Provider: "newapi", BaseURL: server.URL, Token: "synthetic-panel"}, knownID, "sk-synthetic-correct-key")
			require.NoError(t, err)
			require.Equal(t, "2", key.ID)
			require.Equal(t, "key-b", key.Group)
		})
	}
}
