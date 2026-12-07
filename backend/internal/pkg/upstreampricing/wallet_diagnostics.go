package upstreampricing

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"syscall"
)

func walletNetworkError(err error) error {
	var detail *PublicError
	if errors.Is(err, errPanelRedirect) {
		return safeError("余额接口返回重定向，请检查面板地址")
	}
	if errors.As(err, &detail) {
		return detail
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "proxyconnect" {
		if errors.Is(err, syscall.ECONNREFUSED) {
			return safeError("余额代理拒绝连接，请检查代理服务和容器可达地址")
		}
		return safeError("无法通过余额代理连接，请检查代理地址和线路")
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return safeError("余额接口连接超时，请检查网络和代理")
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return safeError("面板拒绝连接，请检查面板地址和服务状态")
	}
	return safeError("无法连接余额接口，请检查面板地址、网络和 TLS")
}

func walletResponseError(status int, reply map[string]any) error {
	message := "上游拒绝余额查询，请检查面板凭证或接口权限"
	switch {
	case status == http.StatusUnauthorized:
		message = "上游身份验证失败，请检查面板令牌和站点用户 ID"
	case status == http.StatusForbidden:
		message = "上游拒绝访问，请检查读取权限或站点访问限制"
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
		message = "上游没有开放此接口，请核对面板地址和站点类型"
	case status == http.StatusTooManyRequests:
		message = "上游限制查询频率，请稍后重试"
	case status >= 500:
		message = "上游服务异常，请稍后重试"
	}
	// Upstream text is untrusted and may echo credentials. Only expose known replies.
	switch upstream := stringValue(reply["message"]); upstream {
	case "无权进行此操作，未登录且未提供 access token",
		"无权进行此操作，access token 无效",
		"无权进行此操作，未提供 New-Api-User",
		"无权进行此操作，New-Api-User 格式错误",
		"无权进行此操作，New-Api-User 与登录用户不匹配":
		message = upstream
	}
	statusText := fmt.Sprintf("HTTP %d", status)
	if code := stringValue(reply["code"]); len(code) <= 10 {
		if _, err := strconv.ParseInt(code, 10, 32); err == nil && code != strconv.Itoa(status) && code != "0" {
			statusText += " / 上游代码 " + code
		}
	}
	return safeError(statusText + " · " + message)
}
