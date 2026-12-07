package upstreampricing

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

const defaultWalletProxyURL = "http://127.0.0.1:7890"

// Wallet queries use the configured panel proxy, or the local proxy by default.
// Keep the general panel client unchanged so pricing and Key queries retain
// their existing routing. A failed proxy never triggers a direct retry.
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
		host := req.URL.Hostname()
		ip := net.ParseIP(host)
		// A locally hosted panel does not need to leave the machine.
		if useDefault && (strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())) {
			return nil, nil
		}
		return proxy, nil
	}
	client.Transport = transport
	return &client
}

func (r *Remote) forWallet() *Remote {
	if r.walletClient == nil {
		return r
	}
	remote := *r
	remote.Client = r.walletClient
	return &remote
}
