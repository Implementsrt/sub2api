package upstreampricing

import "strings"

// Accept either a bare panel token or a copied Authorization header value.
func normalizePanelToken(token string) string {
	token = strings.TrimSpace(token)
	if len(token) > 6 && strings.EqualFold(token[:6], "Bearer") && (token[6] == ' ' || token[6] == '\t') {
		token = strings.TrimSpace(token[7:])
	}
	return token
}
