package httpx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCheckPublicIP(t *testing.T) {
	// 覆盖全部 29 条非公网 CIDR（含 assets_fx 曾遗漏的 7 个 IPv6 网段）
	blocked := []struct {
		name string
		ip   string
	}{
		{"0.0.0.0/8", "0.0.0.0"},
		{"10.0.0.0/8", "10.1.2.3"},
		{"100.64.0.0/10 CGNAT", "100.64.0.1"},
		{"100.64.0.0/10 阿里云元数据", "100.100.100.200"},
		{"127.0.0.0/8", "127.0.0.1"},
		{"169.254.0.0/16 云元数据", "169.254.169.254"},
		{"172.16.0.0/12", "172.16.0.1"},
		{"192.0.0.0/24", "192.0.0.1"},
		{"192.0.2.0/24 TEST-NET-1", "192.0.2.1"},
		{"192.88.99.0/24 6to4 relay", "192.88.99.1"},
		{"192.168.0.0/16", "192.168.1.1"},
		{"198.18.0.0/15", "198.18.0.1"},
		{"198.51.100.0/24 TEST-NET-2", "198.51.100.1"},
		{"203.0.113.0/24 TEST-NET-3", "203.0.113.10"},
		{"224.0.0.0/4 multicast", "224.0.0.1"},
		{"240.0.0.0/4 reserved", "240.0.0.1"},
		{"::/128", "::"},
		{"::1/128", "::1"},
		{"::ffff:0:0:0/96 IPv4-translated", "::ffff:0:192.0.2.1"},
		{"IPv4-mapped CGNAT", "::ffff:100.100.100.200"},
		{"64:ff9b::/96 NAT64", "64:ff9b::1.2.3.4"},
		{"64:ff9b:1::/48 NAT64 local", "64:ff9b:1::1"},
		{"100::/64 discard", "100::1"},
		{"2001::/23 IETF protocol", "2001::1"},
		{"2001:2::/48 BMWG", "2001:2::1"},
		{"2001:db8::/32 doc", "2001:db8::1"},
		{"2002::/16 6to4", "2002::1"},
		{"fc00::/7 ULA", "fc00::1"},
		{"fec0::/10 site-local", "fec0::1"},
		{"fe80::/10 link-local", "fe80::1"},
		{"ff00::/8 multicast", "ff02::1"},
	}

	for _, tc := range blocked {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			ip := net.ParseIP(tc.ip)
			if ip == nil {
				t.Fatalf("测试夹具 IP 非法: %q", tc.ip)
			}
			if err := CheckPublicIP(ip); !errors.Is(err, ErrBlockedAddr) {
				t.Fatalf("IP %s 期望 ErrBlockedAddr，实际 %v", tc.ip, err)
			}
		})
	}

	t.Run("reject_nil", func(t *testing.T) {
		if err := CheckPublicIP(nil); !errors.Is(err, ErrBlockedAddr) {
			t.Fatalf("nil IP 期望 ErrBlockedAddr，实际 %v", err)
		}
	})

	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2001:4860:4860::8888"} {
		t.Run("allow_"+raw, func(t *testing.T) {
			if err := CheckPublicIP(net.ParseIP(raw)); err != nil {
				t.Fatalf("公网 IP %s 应放行，实际 %v", raw, err)
			}
		})
	}
}

func TestCheckPublicHost(t *testing.T) {
	for _, host := range []string{"", "127.0.0.1", "::1", "[::1]", "169.254.169.254", "10.0.0.1", "0.0.0.0", "2002::1", "::ffff:0:192.0.2.1", "fec0::1"} {
		if err := CheckPublicHost(host); !errors.Is(err, ErrBlockedAddr) {
			t.Fatalf("主机 %q 期望 ErrBlockedAddr，实际 %v", host, err)
		}
	}
	for _, host := range []string{"example.com", "1.1.1.1", "2001:4860:4860::8888", "[2001:4860:4860::8888]"} {
		if err := CheckPublicHost(host); err != nil {
			t.Fatalf("主机 %q 应放行，实际 %v", host, err)
		}
	}
}

type errReader struct {
	err error
}

func (e errReader) Read([]byte) (int, error) {
	return 0, e.err
}

func TestReadBodyLimited(t *testing.T) {
	t.Run("小于上限正常读取", func(t *testing.T) {
		got, err := ReadBodyLimited(strings.NewReader("hello"), 10)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !bytes.Equal(got, []byte("hello")) {
			t.Fatalf("got %q, want %q", got, "hello")
		}
	})

	t.Run("恰好等于上限允许通过", func(t *testing.T) {
		got, err := ReadBodyLimited(strings.NewReader("12345"), 5)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if string(got) != "12345" {
			t.Fatalf("got %q, want 12345", got)
		}
	})

	t.Run("超出上限 1 字节返回 ErrBodyTooLarge", func(t *testing.T) {
		got, err := ReadBodyLimited(strings.NewReader("123456"), 5)
		if !errors.Is(err, ErrBodyTooLarge) {
			t.Fatalf("期望 ErrBodyTooLarge，实际 %v", err)
		}
		if got != nil {
			t.Fatalf("超限时不应返回数据，实际 len=%d", len(got))
		}
	})

	t.Run("零上限空响应通过非空响应拒绝", func(t *testing.T) {
		got, err := ReadBodyLimited(strings.NewReader(""), 0)
		if err != nil || len(got) != 0 {
			t.Fatalf("空响应期望通过，实际 got=%q err=%v", got, err)
		}
		if _, err := ReadBodyLimited(strings.NewReader("a"), 0); !errors.Is(err, ErrBodyTooLarge) {
			t.Fatalf("期望 ErrBodyTooLarge，实际 %v", err)
		}
	})

	t.Run("透传底层读取错误", func(t *testing.T) {
		sentinel := io.ErrUnexpectedEOF
		if _, err := ReadBodyLimited(errReader{err: sentinel}, 10); !errors.Is(err, sentinel) {
			t.Fatalf("期望透传 %v，实际 %v", sentinel, err)
		}
	})
}

func TestNewSafeHTTPClient(t *testing.T) {
	t.Run("配置合理的连接池与超时默认值", func(t *testing.T) {
		c := NewSafeHTTPClient(0)
		if c.Timeout != 10*time.Second {
			t.Fatalf("默认超时期望 10s，实际 %v", c.Timeout)
		}
		tr, ok := c.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("Transport 期望 *http.Transport，实际 %T", c.Transport)
		}
		if tr.IdleConnTimeout != 30*time.Second || tr.MaxIdleConns != 16 {
			t.Fatalf("连接池配置不符合预期: IdleConnTimeout=%v MaxIdleConns=%d", tr.IdleConnTimeout, tr.MaxIdleConns)
		}
		if tr.TLSHandshakeTimeout != c.Timeout || tr.ResponseHeaderTimeout != c.Timeout {
			t.Fatalf("TLS/响应头超时应与总超时一致: tls=%v header=%v", tr.TLSHandshakeTimeout, tr.ResponseHeaderTimeout)
		}
	})

	t.Run("生产客户端在拨号前拒绝回环地址", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("ok"))
		}))
		defer srv.Close()

		c := NewSafeHTTPClient(2 * time.Second)
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, ErrBlockedAddr) {
			t.Fatalf("期望 ErrBlockedAddr，实际 %v", err)
		}
	})

	t.Run("允许恰好 3 跳重定向并拒绝第 4 跳", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/start":
				http.Redirect(w, r, "/1", http.StatusFound)
			case "/1":
				http.Redirect(w, r, "/2", http.StatusFound)
			case "/2":
				http.Redirect(w, r, "/3", http.StatusFound)
			case "/3":
				_, _ = w.Write([]byte("done"))
			case "/too-many":
				http.Redirect(w, r, "/too-many", http.StatusFound)
			}
		}))
		defer srv.Close()

		c := newSafeHTTPClientForTest(2*time.Second, true)
		resp, err := c.Get(srv.URL + "/start")
		if err != nil {
			t.Fatalf("3 跳重定向应成功，实际 %v", err)
		}
		_ = resp.Body.Close()

		resp, err = c.Get(srv.URL + "/too-many")
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, ErrBlockedAddr) {
			t.Fatalf("超过 3 跳应返回 ErrBlockedAddr，实际 %v", err)
		}
	})

	t.Run("重定向拒绝私有地址、非 http 协议与带 userinfo 的目标", func(t *testing.T) {
		cases := []struct {
			name   string
			target func(base string) string
		}{
			{"私有 IPv4", func(_ string) string { return "http://10.0.0.1/feed" }},
			{"云元数据", func(_ string) string { return "http://169.254.169.254/latest/meta-data" }},
			{"IPv6 文档网段", func(_ string) string { return "http://[2001:db8::1]/feed" }},
			{"非 http 协议", func(_ string) string { return "ftp://example.com/feed" }},
			{"带 userinfo", func(base string) string { return strings.Replace(base, "http://", "http://u:p@", 1) + "/ok" }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var srv *httptest.Server
				srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, tc.target(srv.URL), http.StatusFound)
				}))
				defer srv.Close()

				c := newSafeHTTPClientForTest(2*time.Second, true)
				resp, err := c.Get(srv.URL)
				if resp != nil {
					_ = resp.Body.Close()
				}
				if !errors.Is(err, ErrBlockedAddr) {
					t.Fatalf("期望 ErrBlockedAddr，实际 %v", err)
				}
			})
		}
	})
}
