//go:build unit

package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPersonalUsageExplicitBodySession(t *testing.T) {
	id := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	metadata, _ := json.Marshal(map[string]string{"device_id": "fixture", "session_id": id})
	newBody, _ := json.Marshal(map[string]any{"metadata": map[string]string{"user_id": string(metadata)}})
	legacyBody := `{"metadata":{"user_id":"user_` + strings.Repeat("a", 64) + `_account__session_` + id + `"}}`
	for _, tc := range []struct{ name, body, want string }{
		{"Claude Desktop JSON metadata", string(newBody), id},
		{"Claude legacy metadata", legacyBody, id},
		{"Antigravity conversation", `{"conversation_id":"` + id + `"}`, id},
		{"native conversation", `{"conversationId":"` + id + `"}`, id},
		{"Gemini camel case session", `{"sessionId":"` + id + `"}`, id},
		{"Gemini camel case metadata", `{"metadata":{"sessionId":"` + id + `"}}`, id},
		{"camel case conversation metadata", `{"metadata":{"conversationId":"` + id + `"}}`, id},
		{"session metadata", `{"metadata":{"session_id":"` + id + `"}}`, id},
		{"desktop local ID", `{"session_id":"local_` + id + `"}`, "local_" + id},
		{"no prompt inference", `{"messages":[{"content":"` + id + `"}],"prompt_cache_key":"` + id + `"}`, ""},
		{"no arbitrary ID", `{"id":"` + id + `"}`, ""},
		{"no synthesized ID", `{"session_id":"hash-of-prompt"}`, ""},
		{"no traversal", `{"session_id":"../../secret"}`, ""},
		{"no control characters", `{"session_id":"aaaaaaaa\nbbbb-cccc-dddd-eeeeeeeeeeee"}`, ""},
		{"no object coercion", `{"session_id":{"id":"` + id + `"}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newSessionHeaderContext(t, nil)
			require.Equal(t, tc.want, ExtractPersonalUsageSessionID(c, []byte(tc.body)))
			require.Empty(t, ExtractClientSessionID(c), "routing/header extraction must remain unchanged")
			require.Empty(t, ExtractPersonalUsageIdentity(c, []byte(tc.body)).ThreadID, "correlation is not proof of an independent execution thread")
		})
	}
	c := newSessionHeaderContext(t, map[string]string{"session_id": "original-header"})
	require.Equal(t, "original-header", ExtractPersonalUsageSessionID(c, newBody))
}
