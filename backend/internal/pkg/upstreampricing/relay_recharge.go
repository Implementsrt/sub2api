package upstreampricing

import (
	"net/url"
	"strings"
)

// Keep account-table recharge links consistent with the relay manager and header.
func (v RelayAccount) rechargePageURL() string {
	if custom := strings.TrimSpace(v.RechargeURL); custom != "" {
		return custom
	}
	if v.Provider == ProviderAIComing {
		return aiComingRechargeURL
	}
	base, err := url.Parse(strings.TrimSpace(v.BaseURL))
	if err != nil || base.Host == "" || base.User != nil || (base.Scheme != "https" && base.Scheme != "http") {
		return ""
	}
	route := "wallet"
	if v.Provider == "sub2api" {
		route = "purchase"
	}
	target := base.JoinPath(route)
	target.RawQuery, target.Fragment = "", ""
	return target.String()
}
