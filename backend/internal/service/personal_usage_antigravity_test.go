//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPersonalUsageAntigravityLabels(t *testing.T) {
	const child = "11111111-2222-3333-4444-555555555555"
	const parent = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	for _, tc := range []struct {
		name, body, thread, role string
	}{
		{"main cascade", `{"labels":{"cascade_id":"` + parent + `","root_cascade_id":"` + parent + `","request_id":"per-call-id"}}`, parent, ""},
		{"child cascade", `{"labels":{"cascade_id":"` + child + `","parent_cascade_id":"` + parent + `","root_cascade_id":"` + parent + `","subagent_type":"task"}}`, child, "task"},
		{"root is not execution identity", `{"labels":{"root_cascade_id":"` + parent + `","request_id":"` + child + `"}}`, "", ""},
		{"parent is not execution identity", `{"labels":{"parent_cascade_id":"` + parent + `"}}`, "", ""},
		{"reject malformed ID", `{"labels":{"cascade_id":"../../secret"}}`, "", ""},
		{"reject object coercion", `{"labels":{"cascade_id":{"id":"` + child + `"}}}`, "", ""},
		{"reject invalid role", `{"labels":{"cascade_id":"` + child + `","subagent_type":"bad\nrole"}}`, "", ""},
		{"no content inference", `{"contents":[{"parts":[{"text":"labels.cascade_id: ` + child + `"}]}]}`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newSessionHeaderContext(t, nil)
			identity := ExtractPersonalUsageIdentity(c, []byte(tc.body))
			require.Equal(t, tc.thread, identity.ThreadID)
			require.Equal(t, tc.role, identity.Subagent)
			if tc.thread != "" {
				require.Equal(t, tc.thread, ExtractPersonalUsageSessionID(c, []byte(tc.body)))
				require.Equal(t, "antigravity_labels_v1", identity.Source)
				require.NotEmpty(t, identity.Scope())
			}
			require.Empty(t, ExtractClientSessionID(c), "recording must not change routing")
		})
	}
	body := []byte(`{"labels":{"cascade_id":"` + child + `","root_cascade_id":"` + parent + `"}}`)
	c := newSessionHeaderContext(t, map[string]string{"session_id": parent})
	require.Equal(t, parent, ExtractPersonalUsageSessionID(c, body))
	require.Equal(t, child, ExtractPersonalUsageIdentity(c, body).ThreadID)
	c = newSessionHeaderContext(t, map[string]string{"thread-id": "existing-thread"})
	require.Equal(t, "existing-thread", ExtractPersonalUsageIdentity(c, body).ThreadID)
}
