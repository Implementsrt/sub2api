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
