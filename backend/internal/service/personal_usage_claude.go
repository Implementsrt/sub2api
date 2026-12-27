package service

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/personalusage"
	"github.com/gin-gonic/gin"
)

const (
	personalUsageClaudeCodeSource = "claude_code_v1"
	claudeCodeAgentIDHeader       = "X-Claude-Code-Agent-Id"
	claudeCodeRequestClassHeader  = "X-Claude-Code-Request-Class"
)

// ExtractPersonalUsageMessagesIdentity captures the original executing Claude
// Code session or agent before gateway conversion can rewrite the request.
func ExtractPersonalUsageMessagesIdentity(c *gin.Context, body []byte) *personalusage.Identity {
	if c == nil || c.Request == nil {
		return ExtractPersonalUsageIdentity(c, body)
	}
	version := ExtractCLIVersion(c.GetHeader("User-Agent"))
	sessionHeader := c.GetHeader(claudeCodeSessionHeader)
	if version == "" && sessionHeader == "" {
		return ExtractPersonalUsageIdentity(c, body)
	}

	identity := &personalusage.Identity{Source: personalUsageClaudeCodeSource}
	class := c.GetHeader(claudeCodeRequestClassHeader)
	switch class {
	case "", "main", "subagent", "workflow":
		identity.Kind = "turn"
	case "compaction", "auxiliary":
		identity.Kind = class
	default:
		return identity
	}
	if identity.Kind == "turn" && (c.GetHeader("X-Claude-Code-Compaction") != "" || c.GetHeader("X-Claude-Code-Context-Compacted") != "") {
		identity.Kind = "compaction"
	}

	sessionID := ClaudeCodeSessionIDFromHeader(c)
	if sessionHeader == "" {
		sessionID = personalUsageMetadataSessionID(body)
	}
	if !personalUsageSessionUUID.MatchString(sessionID) {
		return identity
	}
	agent := c.GetHeader(claudeCodeAgentIDHeader)
	if agent != "" || class == "subagent" || class == "workflow" || c.GetHeader("X-Claude-Code-Parent-Agent-Id") != "" || c.GetHeader("X-Claude-Code-Agent-Type") != "" {
		identity.Subagent = "subagent"
		agentID := sanitizeSessionID(agent)
		if agentID == "" {
			return identity
		}
		// Teammate identifiers can be reused. Keep them scoped to their native session.
		sessionID += ":" + agentID
	} else if class == "" && CompareVersions(version, "2.1.139") < 0 {
		// Earlier clients did not identify subagent requests separately.
		return identity
	}
	identity.ThreadID = sanitizeSessionID(sessionID)
	return identity
}
