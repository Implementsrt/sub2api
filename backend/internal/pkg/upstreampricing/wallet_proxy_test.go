package upstreampricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWalletDefaultProxyRouting(t *testing.T) {
	remote := NewRemote("")
	transport := remote.walletClient.Transport.(*http.Transport)
	for _, target := range []string{"https://panel.example", "https://[2001:db8::1]"} {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		require.NoError(t, err)
		proxy, err := transport.Proxy(req)
		require.NoError(t, err)
		require.Equal(t, defaultWalletProxyURL, proxy.String())
	}
	for _, target := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://127.0.0.2:8080", "http://[::1]:8080"} {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		require.NoError(t, err)
		proxy, err := transport.Proxy(req)
		require.NoError(t, err)
		require.Nil(t, proxy)
	}
	// The wallet client keeps all limits, without replacing the panel transport.
	require.NotSame(t, remote.Client.Transport, remote.walletClient.Transport)
	require.Equal(t, 15*time.Second, remote.walletClient.Timeout)
	require.Error(t, remote.walletClient.CheckRedirect(nil, nil))
}

func TestWalletDefaultProxyConnectionRefusedFallsBackToDirect(t *testing.T) {
	var directCalls int
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		directCalls++
		require.Equal(t, "/api/v1/auth/me", req.URL.Path)
		_, _ = w.Write([]byte(`{"data":{"balance":"2"}}`))
	}))
	defer panel.Close()
	panelURL, err := url.Parse(panel.URL)
	require.NoError(t, err)
	panelURL.Host = "panel.invalid"

	remote := NewRemote("")
	transport := remote.Client.Transport.(*http.Transport)
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		require.Equal(t, "panel.invalid:80", address)
		return (&net.Dialer{}).DialContext(ctx, network, panel.Listener.Addr().String())
	}
	walletTransport := remote.walletClient.Transport.(*http.Transport)
	walletTransport.DialContext = func(_ context.Context, _, address string) (net.Conn, error) {
		require.Equal(t, "127.0.0.1:7890", address)
		return nil, syscall.ECONNREFUSED
	}
	config := Config{Provider: "sub2api", BaseURL: panelURL.String(), Token: "synthetic-panel"}
	balance, err := remote.wallet(context.Background(), config)
	require.NoError(t, err)
	require.Equal(t, "2", balance)
	require.Equal(t, 1, directCalls)

	walletTransport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("synthetic proxy failure")
	}
	_, err = remote.wallet(context.Background(), config)
	require.ErrorContains(t, err, "无法通过余额代理连接")
	require.Equal(t, 1, directCalls)
}

func TestWalletReportsUpstreamStatusAndSafeMessage(t *testing.T) {
	const safeMessage = "无权进行此操作，New-Api-User 与登录用户不匹配"
	for _, test := range []struct {
		name   string
		status int
		reply  string
		want   string
	}{
		{"credential rejected", 401, `{"message":"synthetic-panel"}`, "HTTP 401 · 上游身份验证失败"},
		{"known response", 200, `{"success":false,"message":"` + safeMessage + `"}`, "HTTP 200 · " + safeMessage},
		{"application code", 403, `{"code":1002,"message":{"token":"synthetic-panel"}}`, "HTTP 403 / 上游代码 1002 · 上游拒绝访问"},
		{"redirect", 302, "", "HTTP 302 · 余额接口返回重定向"},
		{"HTML response", 200, "<html>synthetic-panel</html>", "HTTP 200 · 响应不是有效的 JSON"},
	} {
		t.Run(test.name, func(t *testing.T) {
			panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				require.Equal(t, "/api/user/self", req.URL.Path)
				if test.status == 302 {
					w.Header().Set("Location", "http://127.0.0.1:1/another-path")
				}
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.reply))
			}))
			defer panel.Close()
			_, err := NewRemote("").wallet(context.Background(), Config{Provider: "newapi", BaseURL: panel.URL, Token: "synthetic-panel"})
			require.ErrorContains(t, err, "/api/user/self · "+test.want)
			require.NotContains(t, err.Error(), "synthetic-panel")
		})
	}
}

func TestWalletAndSpendUseConfiguredProxy(t *testing.T) {
	for _, provider := range []string{"newapi", "sub2api"} {
		t.Run(provider, func(t *testing.T) {
			paths := make(map[string]int)
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				require.True(t, req.URL.IsAbs(), "the request must arrive through the HTTP proxy")
				require.Equal(t, "panel.invalid", req.URL.Host)
				require.Equal(t, "Bearer synthetic-panel", req.Header.Get("Authorization"))
				paths[req.URL.Path]++
				var data any
				switch req.URL.Path {
				case "/api/user/self":
					data = map[string]any{"quota": 1000000}
				case "/api/status":
					data = map[string]any{"quota_per_unit": 500000}
				case "/api/log/self/stat":
					data = map[string]any{"quota": 250000}
				case "/api/v1/auth/me":
					data = map[string]any{"balance": "2"}
				case "/api/v1/usage/stats":
					data = map[string]any{"total_actual_cost": "0.5"}
				default:
					t.Errorf("unexpected proxy request: %s", req.URL.Path)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			defer proxy.Close()
			config := Config{Provider: provider, BaseURL: "http://panel.invalid", Token: "synthetic-panel"}
			for _, proxyURL := range []string{proxy.URL, ""} {
				remote := NewRemote(proxyURL)
				if proxyURL == "" {
					// Exercise the default proxy without depending on a real local service.
					endpoint, err := url.Parse(proxy.URL)
					require.NoError(t, err)
					remote.walletClient.Transport.(*http.Transport).DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
						require.Equal(t, "127.0.0.1:7890", address)
						return (&net.Dialer{}).DialContext(ctx, network, endpoint.Host)
					}
				}
				balance, err := remote.wallet(context.Background(), config)
				require.NoError(t, err)
				require.Equal(t, "2", balance)
				spent, err := remote.relayTodaySpend(context.Background(), config, time.Now())
				require.NoError(t, err)
				require.Equal(t, "0.5", spent)
				remote.walletClient.CloseIdleConnections()
			}
			if provider == "newapi" {
				require.Equal(t, map[string]int{"/api/user/self": 2, "/api/status": 4, "/api/log/self/stat": 2}, paths)
			} else {
				require.Equal(t, map[string]int{"/api/v1/auth/me": 2, "/api/v1/usage/stats": 2}, paths)
			}
		})
	}
}

func TestWalletProxyFailureNeverRetriesDirect(t *testing.T) {
	var directCalls atomic.Int64
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		directCalls.Add(1)
		_, _ = w.Write([]byte(`{"data":{"balance":"2"}}`))
	}))
	defer panel.Close()
	var proxyCalls atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		proxyCalls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	config := Config{Provider: "sub2api", BaseURL: panel.URL, Token: "synthetic-panel"}
	for _, proxyURL := range []string{proxy.URL, "://invalid-synthetic-proxy", "ftp://proxy.invalid"} {
		_, err := NewRemote(proxyURL).wallet(context.Background(), config)
		require.Error(t, err)
		require.NotContains(t, err.Error(), config.Token)
	}
	require.EqualValues(t, 1, proxyCalls.Load())
	require.Zero(t, directCalls.Load(), "even a reachable panel must not bypass a failed explicit proxy")
	proxy.Close()
	_, err := NewRemote(proxy.URL).wallet(context.Background(), config)
	require.Error(t, err)
	require.Zero(t, directCalls.Load(), "a connection failure must not trigger direct fallback")
}

func TestWalletProxySupportsHTTPS(t *testing.T) {
	panel := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		require.Equal(t, "/api/v1/auth/me", req.URL.Path)
		require.Equal(t, "Bearer synthetic-panel", req.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":{"balance":"2"}}`))
	}))
	defer panel.Close()
	var tunnels atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		require.Equal(t, http.MethodConnect, req.Method)
		tunnels.Add(1)
		upstream, err := net.Dial("tcp", panel.Listener.Addr().String())
		require.NoError(t, err)
		defer upstream.Close()
		conn, buffer, err := w.(http.Hijacker).Hijack()
		require.NoError(t, err)
		defer conn.Close()
		_, err = buffer.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		require.NoError(t, err)
		require.NoError(t, buffer.Flush())
		go func() {
			_, _ = io.Copy(upstream, buffer)
			_ = upstream.Close()
		}()
		_, _ = io.Copy(conn, upstream)
	}))
	defer proxy.Close()
	remote := NewRemote(proxy.URL)
	defer remote.walletClient.CloseIdleConnections()
	remote.walletClient.Transport.(*http.Transport).TLSClientConfig = panel.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	value, err := remote.wallet(context.Background(), Config{Provider: "sub2api", BaseURL: panel.URL, Token: "synthetic-panel"})
	require.NoError(t, err)
	require.Equal(t, "2", value)
	require.EqualValues(t, 1, tunnels.Load())
}
