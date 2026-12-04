package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/tidwall/gjson"
)

// These are explicit client labels observed on native Gemini requests. Never
// substitute root_cascade_id, parent_cascade_id or the per-call request_id for
// the executing cascade; doing so merges independent agents into one thread.
func personalUsageAntigravityIdentity(body []byte) *personalusage.Identity {
	field := gjson.GetBytes(body, "labels.cascade_id")
	if field.Type != gjson.String {
		return nil
	}
	id := sanitizeSessionID(field.String())
	if !personalUsageSessionUUID.MatchString(id) || strings.HasPrefix(id, "local_") {
		return nil
	}
	subagent := ""
	if role := gjson.GetBytes(body, "labels.subagent_type"); role.Exists() {
		if role.Type != gjson.String {
			return nil
		}
		subagent = sanitizeSessionID(role.String())
		if strings.TrimSpace(role.String()) != "" && subagent == "" {
			return nil
		}
	}
	return &personalusage.Identity{ThreadID: id, Kind: "turn", Subagent: subagent, Source: "antigravity_labels_v1"}
}
