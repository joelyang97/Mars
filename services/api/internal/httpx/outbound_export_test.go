package httpx

import (
	"net"
	"net/http"
	"time"
)

// newSafeHTTPClientForTest 仅在 httpx 包测试编译，用于对 httptest 回环服务验证重定向等路径。
func newSafeHTTPClientForTest(timeout time.Duration, allowLoopback bool) *http.Client {
	if !allowLoopback {
		return NewSafeHTTPClient(timeout)
	}
	return newSafeHTTPClient(timeout, func(ip net.IP) error {
		if ip != nil && ip.IsLoopback() {
			return nil
		}
		return CheckPublicIP(ip)
	})
}
