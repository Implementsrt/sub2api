package repository

import (
	"net/http"
	"strings"
)

// Installed once during dependency construction, before the HTTP server starts.
// The callback only updates memory; requests never wait for wallet persistence.
func (s *httpUpstreamService) SetRelayUsageObserver(observer func(int64)) {
	s.relayUsageObserver = observer
}
func (s *httpUpstreamService) observeRelayCall(id int64, req *http.Request) {
	// Periodic per-Key metadata reads must not make an idle wallet look active.
	if req != nil && req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/sub2api/billing") {
		return
	}
	if s.relayUsageObserver != nil {
		s.relayUsageObserver(id)
	}
}
