//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/stretchr/testify/require"
)

const (
	claudeUsageSession = "11111111-2222-3333-4444-555555555555"
	claudeUsageBody    = `{"metadata":{"user_id":"{\"device_id\":\"test\",\"session_id\":\"` + claudeUsageSession + `\"}"}}`
)

func TestPersonalUsageClaudeCodeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, version, body  string
		headers              map[string]string
		thread, kind, status string
	}{
		{"native header", "2.1.345", "", map[string]string{claudeCodeSessionHeader: claudeUsageSession, "session_id": "outer"}, claudeUsageSession, "turn", "ready"},
		{"native metadata", "2.1.345", claudeUsageBody, nil, claudeUsageSession, "turn", "ready"},
		{"explicit main", "", "", map[string]string{claudeCodeSessionHeader: claudeUsageSession, claudeCodeRequestClassHeader: "main"}, claudeUsageSession, "turn", "ready"},
		{"child", "2.1.345", claudeUsageBody, map[string]string{claudeCodeAgentIDHeader: "worker@team"}, claudeUsageSession + ":worker@team", "turn", "ready"},
		{"legacy client", "2.1.138", claudeUsageBody, nil, "", "turn", "identity_missing"},
		{"generic correlation only", "2.1.345", `{"session_id":"` + claudeUsageSession + `"}`, map[string]string{"session_id": "outer"}, "", "turn", "identity_missing"},
		{"unidentified workflow agent", "2.1.345", claudeUsageBody, map[string]string{claudeCodeRequestClassHeader: "workflow"}, "", "turn", "identity_missing"},
		{"malformed agent", "2.1.345", claudeUsageBody, map[string]string{claudeCodeAgentIDHeader: "bad\nagent"}, "", "turn", "identity_missing"},
		{"auxiliary", "2.1.345", claudeUsageBody, map[string]string{claudeCodeRequestClassHeader: "auxiliary"}, claudeUsageSession, "auxiliary", "not_comparable"},
		{"compaction", "2.1.345", claudeUsageBody, map[string]string{claudeCodeRequestClassHeader: "compaction"}, claudeUsageSession, "compaction", "ready"},
		{"after compaction", "2.1.345", claudeUsageBody, map[string]string{"X-Claude-Code-Context-Compacted": "auto"}, claudeUsageSession, "compaction", "ready"},
		{"other client explicit thread", "", "", map[string]string{"thread-id": "external-thread"}, "external-thread", "", "ready"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newSessionHeaderContext(t, tc.headers)
			if tc.version != "" {
				c.Request.Header.Set("User-Agent", "claude-cli/"+tc.version)
			}
			identity := ExtractPersonalUsageMessagesIdentity(c, []byte(tc.body))
			require.Equal(t, tc.thread, identity.ThreadID)
			require.Equal(t, tc.kind, identity.Kind)
			require.Equal(t, tc.status, PersonalUsageMonitoringStatus(UsageLog{}, identity, "ready"))
			if tc.thread != "" && identity.Source == personalUsageClaudeCodeSource {
				require.Equal(t, claudeUsageSession, PersonalUsageTitleID(UsageLog{}, identity))
			}
		})
	}
}

func TestPersonalUsageClaudeCodeCacheAlerts(t *testing.T) {
	extract := func(agent, class, session string) *personalusage.Identity {
		c := newSessionHeaderContext(t, map[string]string{
			"User-Agent": "claude-cli/2.1.345", claudeCodeSessionHeader: session,
			claudeCodeAgentIDHeader: agent, claudeCodeRequestClassHeader: class,
		})
		return ExtractPersonalUsageMessagesIdentity(c, nil)
	}
	parent := extract("", "", claudeUsageSession)
	child := extract("worker@team", "subagent", claudeUsageSession)
	sibling := extract("other@team", "subagent", claudeUsageSession)
	otherSession := extract("worker@team", "subagent", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	auxiliary := extract("", "auxiliary", claudeUsageSession)
	compact := extract("", "compaction", claudeUsageSession)
	unknown := extract("", "workflow", claudeUsageSession)

	duration := 100
	before := UsageLog{ID: 1, UserID: 1, APIKeyID: 2, AccountID: 3, Model: "claude", DurationMs: &duration, CreatedAt: time.Now(), InputTokens: 100, CacheReadTokens: 9900}
	for _, tc := range []struct {
		name        string
		first, next *personalusage.Identity
		input, read int
		drop        bool
		shortfall   int64
	}{
		{"main cache drop", parent, parent, 10000, 0, true, 0},
		{"main cache anomaly", parent, parent, 2000, 8000, false, 2000},
		{"same child cache drop", child, child, 10000, 0, true, 0},
		{"parent and child", parent, child, 10000, 0, false, 0},
		{"siblings", child, sibling, 10000, 0, false, 0},
		{"same teammate different session", child, otherSession, 10000, 0, false, 0},
		{"auxiliary traffic", auxiliary, auxiliary, 10000, 0, false, 0},
		{"compaction", parent, compact, 10000, 0, false, 0},
		{"workflow without agent ID", parent, unknown, 10000, 0, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := before
			after.ID = 2
			after.CreatedAt = before.CreatedAt.Add(time.Minute)
			after.InputTokens, after.CacheReadTokens = tc.input, tc.read
			alerts := detectPersonalUsageCacheAlerts([]UsageLog{before, after}, map[int64]*personalusage.Identity{1: tc.first, 2: tc.next})
			require.Equal(t, tc.drop, alerts[2].CacheDrop != nil)
			require.Equal(t, tc.shortfall, alerts[2].CacheShortfallTokens)
		})
	}
}
