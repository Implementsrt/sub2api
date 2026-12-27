package service

import (
	"regexp"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

var personalUsageSessionUUID = regexp.MustCompile(`^(?:local_)?[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

// ExtractPersonalUsageSessionID captures explicit correlation metadata from the
// original client body, before upstream conversions rewrite it. This is only
// for usage/title display; it supplies neither sticky routing nor cache scope.
func ExtractPersonalUsageSessionID(c *gin.Context, body []byte) string {
	if id := ExtractClientSessionID(c); id != "" {
		return id
	}
	if id := personalUsageMetadataSessionID(body); id != "" {
		return id
	}
	for _, path := range []string{"session_id", "sessionId", "conversation_id", "conversationId", "metadata.session_id", "metadata.sessionId", "metadata.conversation_id", "metadata.conversationId", "labels.cascade_id"} {
		if field := gjson.GetBytes(body, path); field.Type == gjson.String {
			if id := sanitizeSessionID(field.String()); personalUsageSessionUUID.MatchString(id) {
				return id
			}
		}
	}
	return ""
}

func personalUsageMetadataSessionID(body []byte) string {
	raw := gjson.GetBytes(body, "metadata.user_id")
	if raw.Type != gjson.String {
		return ""
	}
	if parsed := ParseMetadataUserID(raw.String()); parsed != nil {
		if id := sanitizeSessionID(parsed.SessionID); personalUsageSessionUUID.MatchString(id) {
			return id
		}
	}
	return ""
}
