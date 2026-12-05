package repository

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

func TestRelayUsageObservedBeforeUpstreamResponse(t *testing.T) {
	for _, withTLS := range []bool{false, true} {
		var observed int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.EqualValues(t, 42, observed, "observe dispatch before usage is persisted")
			w.WriteHeader(503)
		}))
		upstream := NewHTTPUpstream(nil)
		upstream.(interface{ SetRelayUsageObserver(func(int64)) }).SetRelayUsageObserver(func(id int64) { observed = id })
		request, err := http.NewRequest(http.MethodGet, server.URL, nil)
		require.NoError(t, err)
		var result *http.Response
		if withTLS {
			result, err = upstream.DoWithTLS(request, "", 42, 1, &tlsfingerprint.Profile{Name: "plain-http"})
		} else {
			result, err = upstream.Do(request, "", 42, 1)
		}
		require.NoError(t, err)
		require.Equal(t, 503, result.StatusCode)
		require.NoError(t, result.Body.Close())
		server.Close()
	}
}

func TestRelayUsageSkipsPeriodicKeyMetadataQueries(t *testing.T) {
	var observed int64
	upstream := &httpUpstreamService{relayUsageObserver: func(id int64) { observed = id }}
	req, err := http.NewRequest(http.MethodGet, "https://upstream.example/v1/sub2api/billing?include=group", nil)
	require.NoError(t, err)
	upstream.observeRelayCall(7, req)
	require.Zero(t, observed)
	req, err = http.NewRequest(http.MethodPost, "https://upstream.example/v1/responses", nil)
	require.NoError(t, err)
	upstream.observeRelayCall(7, req)
	require.EqualValues(t, 7, observed)
}
