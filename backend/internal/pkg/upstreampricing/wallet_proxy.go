package upstreampricing

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
)

const defaultWalletProxyURL = "http://127.0.0.1:7890"

// Wallet queries use the configured panel proxy, or the local proxy by default.
// Keep the general panel client unchanged so pricing and Key queries retain
// their existing routing.
func newWalletClient(panelClient *http.Client, proxyURL string) *http.Client {
	client := *panelClient
	proxyURL = strings.TrimSpace(proxyURL)
	useDefault := proxyURL == ""
	if useDefault {
		proxyURL = defaultWalletProxyURL
	}
	transport := panelClient.Transport.(*http.Transport).Clone()
	proxy, err := url.Parse(proxyURL)
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		if err != nil || proxy.Hostname() == "" || (proxy.Scheme != "http" && proxy.Scheme != "https" && proxy.Scheme != "socks5" && proxy.Scheme != "socks5h") {
			return nil, safeError("余额同步代理配置无效")
		}
		// A locally hosted panel does not need to leave the machine.
		if useDefault && loopbackPanel(req.URL) {
			return nil, nil
		}
		return proxy, nil
	}
	client.Transport = transport
	return &client
}

func (r *Remote) forWallet() *Remote {
	remote := *r
	remote.walletMode = true
	return &remote
}

func loopbackPanel(target *url.URL) bool {
	host := target.Hostname()
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

func (r *Remote) doPanelRequest(req *http.Request) (*http.Response, error) {
	if !r.walletMode || r.walletClient == nil {
		return r.Client.Do(req)
	}
	resp, err := r.walletClient.Do(req)
	// The desktop fallback proxy is often absent inside a container.
	// Keep configured proxies and other proxy failures on their requested route.
	var op *net.OpError
	if r.defaultWalletProxy && !loopbackPanel(req.URL) && req.Context().Err() == nil &&
		errors.As(err, &op) && op.Op == "proxyconnect" && errors.Is(err, syscall.ECONNREFUSED) {
		resp, err = r.Client.Do(req)
		if err != nil && !errors.Is(err, errPanelRedirect) {
			return nil, safeError("默认余额代理 127.0.0.1:7890 拒绝连接，直连也失败 · " + walletNetworkError(err).Error())
		}
	}
	return resp, err
}
