package upstreampricing

import (
	"context"
	"strconv"
	"time"
)

// RelayImportConcurrency uses the panel user's limit as a higher starting value.
// Older panels and failed profile reads fall back to the local default.
func (m *Manager) RelayImportConcurrency(ctx context.Context, relayID int64) int {
	const defaultConcurrency = 10
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cfg, _, err := m.relayConfig(ctx, relayID)
	if err != nil {
		return defaultConcurrency
	}
	var path string
	switch cfg.Provider {
	case "sub2api":
		path = "/api/v1/auth/me"
	case "newapi":
		path = "/api/user/self"
	default:
		return defaultConcurrency
	}
	profile, err := m.Remote.get(ctx, cfg, path)
	if err != nil {
		return defaultConcurrency
	}
	limit, err := strconv.ParseInt(stringValue(object(profile["data"])["concurrency"]), 10, 32)
	if err != nil {
		return defaultConcurrency
	}
	return max(defaultConcurrency, int(limit))
}
