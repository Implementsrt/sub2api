package repository

// Installed once during dependency construction, before the HTTP server starts.
// The callback only updates memory; requests never wait for wallet persistence.
func (s *httpUpstreamService) SetRelayUsageObserver(observer func(int64)) {
	s.relayUsageObserver = observer
}
func (s *httpUpstreamService) observeRelayCall(id int64) {
	if s.relayUsageObserver != nil {
		s.relayUsageObserver(id)
	}
}
