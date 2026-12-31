package httpx

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	defaultSafeHTTPTimeout = 10 * time.Second
	maxSafeRedirects       = 3
)

// ErrBlockedAddr 表示出站目标地址落在禁止访问的网段或使用了不允许的协议/凭据。
var ErrBlockedAddr = errors.New("httpx: 目标地址不允许访问")

// ErrBodyTooLarge 表示出站响应体超过允许读取的最大字节数。
var ErrBodyTooLarge = errors.New("httpx: 响应体超过上限")

// 标准库的 IsPrivate 只覆盖 RFC1918 / RFC4193；云厂商元数据、CGNAT、
// 文档网段、6to4、NAT64 等仍需显式拦截。尤其是 100.100.100.200（阿里云元数据）
// 落在 100.64.0.0/10，不能依赖 IsPrivate。
var blockedIPPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fec0::/10"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

// CheckPublicIP 校验目标 IP 是否为允许出站的公网地址；
// 回环、私有、链路本地、云元数据、CGNAT、文档网段、未指定与组播一律拒绝。
func CheckPublicIP(ip net.IP) error {
	if ip == nil {
		return ErrBlockedAddr
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return ErrBlockedAddr
	}
	addr = addr.Unmap()
	for _, prefix := range blockedIPPrefixes {
		if prefix.Contains(addr) {
			return ErrBlockedAddr
		}
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return ErrBlockedAddr
	}
	return nil
}

// CheckPublicHost 处理字面量 IP 主机；域名留给拨号闸在 DNS 解析后校验。
func CheckPublicHost(host string) error {
	return checkHostWith(host, CheckPublicIP)
}

func checkHostWith(host string, checkIP func(net.IP) error) error {
	if host == "" {
		return ErrBlockedAddr
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return checkIP(ip)
	}
	return nil
}

// ReadBodyLimited 读取最多 limit 字节；超过 limit 时返回 ErrBodyTooLarge，
// 避免无限响应体耗尽内存。
func ReadBodyLimited(r io.Reader, limit int64) ([]byte, error) {
	if limit < 0 {
		return nil, ErrBodyTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, ErrBodyTooLarge
	}
	return body, nil
}

// NewSafeHTTPClient 返回内置 SSRF 防护与连接复用的出站 HTTP 客户端：
// 拨号前逐个校验 DNS 解析出的 IP，最多跟随 3 跳重定向，拒绝非 http/https 或带 userinfo 的目标。
func NewSafeHTTPClient(timeout time.Duration) *http.Client {
	return newSafeHTTPClient(timeout, CheckPublicIP)
}

func newSafeHTTPClient(timeout time.Duration, checkIP func(net.IP) error) *http.Client {
	if timeout <= 0 {
		timeout = defaultSafeHTTPTimeout
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:           guardedDialContext(timeout, checkIP),
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
			IdleConnTimeout:       30 * time.Second,
			MaxIdleConns:          16,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxSafeRedirects {
				return ErrBlockedAddr
			}
			if req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
				return ErrBlockedAddr
			}
			return checkHostWith(req.URL.Hostname(), checkIP)
		},
	}
}

func guardedDialContext(timeout time.Duration, checkIP func(net.IP) error) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, ErrBlockedAddr
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		dialer := &net.Dialer{Timeout: timeout}
		var lastErr error
		for _, ipAddr := range ips {
			if err := checkIP(ipAddr.IP); err != nil {
				lastErr = err
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = ErrBlockedAddr
		}
		if errors.Is(lastErr, ErrBlockedAddr) {
			return nil, ErrBlockedAddr
		}
		return nil, lastErr
	}
}
