package rss

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/joelabx/mars/services/api/internal/httpx"
)

// export_test.go 只在测试构建里编译：生产二进制里既没有这个文件，
// 也就不存在任何能被置位的「关闭 SSRF 拦截」入口。
// httptest 服务器监听在 127.0.0.1，打开这个开关才能测正常抓取路径。

const testMaxRedirects = 3

func checkIPAllowLoopback(ip net.IP) error {
	if ip != nil && ip.IsLoopback() {
		return nil
	}
	return httpx.CheckPublicIP(ip)
}

// EnableLoopbackForTest 让指定的 Fetcher 放行回环地址，但仍对所有非回环私有/保留网段与重定向执行完整 SSRF 校验。
func EnableLoopbackForTest(f *Fetcher) {
	timeout := f.client.Timeout
	f.client = &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, httpx.ErrBlockedAddr
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil {
					return nil, err
				}
				dialer := &net.Dialer{Timeout: timeout}
				var lastErr error
				for _, ipAddr := range ips {
					if err := checkIPAllowLoopback(ipAddr.IP); err != nil {
						lastErr = err
						continue
					}
					conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
					if err == nil {
						return conn, nil
					}
					lastErr = err
				}
				if lastErr == nil || errors.Is(lastErr, httpx.ErrBlockedAddr) {
					return nil, httpx.ErrBlockedAddr
				}
				return nil, lastErr
			},
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
			IdleConnTimeout:       30 * time.Second,
			MaxIdleConns:          16,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > testMaxRedirects {
				return httpx.ErrBlockedAddr
			}
			if req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
				return httpx.ErrBlockedAddr
			}
			host := req.URL.Hostname()
			if host == "" {
				return httpx.ErrBlockedAddr
			}
			if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
				return checkIPAllowLoopback(ip)
			}
			return nil
		},
	}
}

// NewFetcherForTest 返回一个按正式参数构造的 Fetcher；
// allowLoopback 为 true 时放行回环，否则维持生产同款的严格拦截。
func NewFetcherForTest(timeout time.Duration, allowLoopback bool) *Fetcher {
	f := NewFetcher(timeout)
	if allowLoopback {
		EnableLoopbackForTest(f)
	}
	return f
}
