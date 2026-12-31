package rss

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/joelabx/mars/services/api/internal/httpx"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const rssSample = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>少数派</title>
    <item>
      <guid>https://sspai.com/post/1</guid>
      <title>第一篇</title>
      <link>https://sspai.com/post/1</link>
      <description>&lt;p&gt;这是 &lt;b&gt;正文&lt;/b&gt; 的摘要&lt;/p&gt;</description>
      <pubDate>Fri, 21 Nov 2026 08:00:00 +0800</pubDate>
    </item>
    <item>
      <title>没有 guid 的条目</title>
      <link>https://sspai.com/post/2</link>
      <description>纯文本</description>
      <pubDate>Thu, 20 Nov 2026 09:30:00 +0800</pubDate>
    </item>
  </channel>
</rss>`

const atomSample = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Example Feed</title>
  <entry>
    <id>urn:uuid:1</id>
    <title>Atom 条目</title>
    <link rel="self" href="https://example.org/self"/>
    <link rel="alternate" href="https://example.org/entry-1"/>
    <published>2026-11-21T08:00:00Z</published>
    <summary>Atom 摘要</summary>
  </entry>
  <entry>
    <title>只有 updated</title>
    <link href="https://example.org/entry-2"/>
    <updated>2026-11-20T10:00:00+08:00</updated>
    <content>正文回落</content>
  </entry>
</feed>`

func TestParseFeedRSS(t *testing.T) {
	fetchedAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := ParseFeed([]byte(rssSample), fetchedAt)
	if err != nil {
		t.Fatalf("解析 RSS 失败: %v", err)
	}
	if got.Title != "少数派" {
		t.Fatalf("频道标题期望 少数派，实际 %q", got.Title)
	}
	if len(got.Items) != 2 {
		t.Fatalf("期望 2 条，实际 %d", len(got.Items))
	}

	first := got.Items[0]
	if first.GUID != "https://sspai.com/post/1" {
		t.Fatalf("guid 不对: %q", first.GUID)
	}
	if first.Summary != "这是 正文 的摘要" {
		t.Fatalf("摘要没有剥净 HTML: %q", first.Summary)
	}
	want := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	if !first.PublishedAt.Equal(want) {
		t.Fatalf("pubDate 解析错: %v", first.PublishedAt)
	}

	// 没有 guid 时退回 link，保证去重键稳定
	if got.Items[1].GUID != "https://sspai.com/post/2" {
		t.Fatalf("缺少 guid 时应回退 link，实际 %q", got.Items[1].GUID)
	}
}

func TestParseFeedAtom(t *testing.T) {
	fetchedAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := ParseFeed([]byte(atomSample), fetchedAt)
	if err != nil {
		t.Fatalf("解析 Atom 失败: %v", err)
	}
	if got.Title != "Example Feed" {
		t.Fatalf("feed 标题不对: %q", got.Title)
	}
	if len(got.Items) != 2 {
		t.Fatalf("期望 2 条，实际 %d", len(got.Items))
	}

	first := got.Items[0]
	if first.GUID != "urn:uuid:1" {
		t.Fatalf("Atom id 不对: %q", first.GUID)
	}
	// rel=self 不应被当成正文链接
	if first.Link != "https://example.org/entry-1" {
		t.Fatalf("应取 rel=alternate 的链接，实际 %q", first.Link)
	}
	if first.Summary != "Atom 摘要" {
		t.Fatalf("摘要不对: %q", first.Summary)
	}
	want := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	if !first.PublishedAt.Equal(want) {
		t.Fatalf("published 解析错: %v", first.PublishedAt)
	}

	second := got.Items[1]
	if second.GUID != "https://example.org/entry-2" {
		t.Fatalf("无 id 时应回退 link，实际 %q", second.GUID)
	}
	if second.Summary != "正文回落" {
		t.Fatalf("summary 缺失时应回落到 content，实际 %q", second.Summary)
	}
	if second.PublishedAt.IsZero() || second.PublishedAt.Equal(fetchedAt) {
		t.Fatalf("应使用 updated 时间，实际 %v", second.PublishedAt)
	}
}

func TestParseFeedBadInput(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"坏 XML", "<rss><channel><title>没闭合"},
		{"不认识的根元素", "<html><body>hi</body></html>"},
		{"空内容", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ParseFeed([]byte(c.body), time.Now()); !errors.Is(err, ErrFetchFormat) {
				t.Fatalf("期望 ErrFetchFormat，实际 %v", err)
			}
		})
	}
}

func TestCleanTextTruncatesByRune(t *testing.T) {
	raw := strings.Repeat("字", maxSummaryRunes+50)
	got := cleanText(raw, maxSummaryRunes)
	if n := len([]rune(got)); n != maxSummaryRunes {
		t.Fatalf("期望截断到 %d 个 rune，实际 %d", maxSummaryRunes, n)
	}
}

func TestTimeParsing(t *testing.T) {
	rssCases := []string{
		"Fri, 21 Nov 2026 08:00:00 +0800",
		"Fri, 21 Nov 2026 08:00:00 GMT",
		"21 Nov 26 08:00 +0800",
		"2026-11-21T08:00:00+08:00",
	}
	for _, raw := range rssCases {
		if parseRSSTime(raw).IsZero() {
			t.Fatalf("RSS 时间解析失败: %q", raw)
		}
	}
	if !parseRSSTime("").IsZero() {
		t.Fatal("空字符串应返回零值时间")
	}
	if !parseRSSTime("看不懂的时间").IsZero() {
		t.Fatal("无法解析时应返回零值时间")
	}
	if parseAtomTime("2026-11-21T08:00:00.123456789Z").IsZero() {
		t.Fatal("Atom 纳秒精度时间解析失败")
	}
}

func TestFetchOverHTTP(t *testing.T) {
	// httptest 服务器监听 127.0.0.1，这里验证的是抓取/解析路径而非地址校验，
	// 所以用显式放行回环的实例；生产代码没有这条路径。
	newLoopbackFetcher := func(d time.Duration) *Fetcher { return NewFetcherForTest(d, true) }

	t.Run("成功", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(rssSample))
		}))
		defer srv.Close()

		got, err := newLoopbackFetcher(2*time.Second).Fetch(context.Background(), srv.URL)
		if err != nil {
			t.Fatalf("抓取失败: %v", err)
		}
		if len(got.Items) != 2 {
			t.Fatalf("期望 2 条，实际 %d", len(got.Items))
		}
	})

	t.Run("非 2xx", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		if _, err := newLoopbackFetcher(2*time.Second).Fetch(context.Background(), srv.URL); err == nil {
			t.Fatal("HTTP 500 应该报错")
		}
	})

	t.Run("超大响应体", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", maxBodyBytes+10)))
		}))
		defer srv.Close()

		_, err := newLoopbackFetcher(5*time.Second).Fetch(context.Background(), srv.URL)
		if !errors.Is(err, ErrFetchTooLarge) {
			t.Fatalf("期望 ErrFetchTooLarge，实际 %v", err)
		}
	})

	t.Run("超时", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			<-release
			_, _ = w.Write([]byte(rssSample))
		}))
		defer func() { close(release); srv.Close() }()

		_, err := newLoopbackFetcher(50*time.Millisecond).Fetch(context.Background(), srv.URL)
		if !errors.Is(err, ErrFetchTimeout) {
			t.Fatalf("期望 ErrFetchTimeout，实际 %v", err)
		}
	})
}

// A1：出站地址校验。用的是最普通的 NewFetcher——零值 allowLoopback 即生产口径，
// 不需要任何开关就能证明拒绝来自地址校验本身。
func TestFetchRejectsInternalAddresses(t *testing.T) {
	cases := []struct {
		name string
		url  string
	}{
		{"回环 IPv4", "http://127.0.0.1:1/feed.xml"},
		{"回环 IPv6", "http://[::1]:1/feed.xml"},
		{"云元数据（链路本地）", "http://169.254.169.254:1/latest/meta-data"},
		{"私有网段 10/8", "http://10.0.0.1:1/feed.xml"},
		{"私有网段 192.168/16", "http://192.168.1.1:1/feed.xml"},
		{"未指定地址", "http://0.0.0.0:1/feed.xml"},
		{"6to4", "http://[2002::1]:1/feed.xml"},
		{"IPv4-translated", "http://[::ffff:0:192.0.2.1]:1/feed.xml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := NewFetcher(2*time.Second).Fetch(context.Background(), c.url)
			if !errors.Is(err, ErrFetchConnect) {
				t.Fatalf("期望 ErrFetchConnect（地址被拒），实际 %v", err)
			}
		})
	}
}

// 被拒绝必须在建连之前发生：127.0.0.1 上没有任何服务，
// 如果校验缺失，得到的是「连接被拒」——两者对外归一成同一个常错，
// 所以这里直接断言 httpx.ErrBlockedAddr 才是真正的证据。
func TestGuardedDialContextRejectsLoopback(t *testing.T) {
	f := NewFetcher(2 * time.Second) // 生产口径
	tr := f.client.Transport.(*http.Transport)
	conn, err := tr.DialContext(context.Background(), "tcp", "127.0.0.1:1")
	if conn != nil {
		_ = conn.Close()
		t.Fatal("不应建立连接")
	}
	if !errors.Is(err, httpx.ErrBlockedAddr) {
		t.Fatalf("期望 httpx.ErrBlockedAddr，实际 %v", err)
	}
}

func TestCheckIPAllowed(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "::1", "169.254.169.254", "10.1.2.3", "172.16.0.1",
		"192.168.0.1", "0.0.0.0", "224.0.0.1", "fe80::1",
		"100.64.0.1", "100.100.100.200", "192.0.2.1", "198.18.0.1",
		"203.0.113.10", "2001:db8::1", "::ffff:100.100.100.200",
	}
	for _, raw := range blocked {
		if err := httpx.CheckPublicIP(net.ParseIP(raw)); !errors.Is(err, httpx.ErrBlockedAddr) {
			t.Fatalf("%s 应被拒绝，实际 err=%v", raw, err)
		}
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "2001:4860:4860::8888"} {
		if err := httpx.CheckPublicIP(net.ParseIP(raw)); err != nil {
			t.Fatalf("%s 应放行，实际 err=%v", raw, err)
		}
	}
	if err := httpx.CheckPublicIP(nil); !errors.Is(err, httpx.ErrBlockedAddr) {
		t.Fatal("nil 地址应被拒绝")
	}
	// 测试态回环放行只放行回环，私有网段与链路本地仍然挡。
	if err := checkIPAllowLoopback(net.ParseIP("127.0.0.1")); err != nil {
		t.Fatalf("allowLoopback 下回环应放行，实际 err=%v", err)
	}
	if err := checkIPAllowLoopback(net.ParseIP("169.254.169.254")); !errors.Is(err, httpx.ErrBlockedAddr) {
		t.Fatal("allowLoopback 不得放行链路本地地址")
	}
	if err := checkIPAllowLoopback(net.ParseIP("10.1.2.3")); !errors.Is(err, httpx.ErrBlockedAddr) {
		t.Fatal("allowLoopback 不得放行私有网段")
	}
}

// 跳转目标同样要过校验，否则「公网 302 到内网」就能绕过建源时的检查。
// 这里直接测 CheckRedirect 依赖的 httpx.CheckPublicHost：字面量 IP 在建连前就被挡。
func TestRedirectTargetValidation(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1", "169.254.169.254", "10.0.0.1", "0.0.0.0", "2002::1", "::ffff:0:192.0.2.1"} {
		if err := httpx.CheckPublicHost(host); !errors.Is(err, httpx.ErrBlockedAddr) {
			t.Fatalf("跳转目标 %s 应被拒，实际 %v", host, err)
		}
	}
	if err := httpx.CheckPublicHost("example.com"); err != nil {
		t.Fatalf("域名应交给拨号闸在解析后校验，实际 %v", err)
	}
	if err := httpx.CheckPublicHost(""); !errors.Is(err, httpx.ErrBlockedAddr) {
		t.Fatal("空主机名应被拒")
	}
}

// 端到端：真实 302 到回环地址必须被拒；入口用放行回环的实例才到得了跳转校验。
func TestFetchRevalidatesRedirectTarget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.1:1/feed.xml", http.StatusFound)
	}))
	defer srv.Close()

	// 放行回环只影响 127.0.0.1 本身，10/8 仍然被 CheckRedirect 挡下。
	_, err := NewFetcherForTest(2*time.Second, true).Fetch(context.Background(), srv.URL)
	if !errors.Is(err, ErrFetchConnect) {
		t.Fatalf("跳转到私有网段应被拒，实际 %v", err)
	}
}

func TestFetcherRefusesTooManyRedirects(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/loop", http.StatusFound)
	}))
	defer srv.Close()

	_, err := NewFetcherForTest(2*time.Second, true).Fetch(context.Background(), srv.URL)
	if !errors.Is(err, ErrFetchConnect) {
		t.Fatalf("超过 %d 次跳转应被拒，实际 %v", testMaxRedirects, err)
	}
}

func TestFetcherAllowsExactlyThreeRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/":
			http.Redirect(w, request, "/one", http.StatusFound)
		case "/one":
			http.Redirect(w, request, "/two", http.StatusFound)
		case "/two":
			http.Redirect(w, request, "/feed", http.StatusFound)
		default:
			_, _ = w.Write([]byte(rssSample))
		}
	}))
	defer srv.Close()
	if _, err := NewFetcherForTest(2*time.Second, true).Fetch(t.Context(), srv.URL); err != nil {
		t.Fatalf("三次跳转应成功: %v", err)
	}
}

func TestFetchPublicContractProtection(t *testing.T) {
	t.Run("非 http/https 或缺主机名返回 ErrFetchConnect", func(t *testing.T) {
		for _, raw := range []string{"ftp://example.com/feed.xml", "file:///etc/passwd", "http:///feed.xml", "://bad-url"} {
			if _, err := NewFetcher(2*time.Second).Fetch(context.Background(), raw); !errors.Is(err, ErrFetchConnect) {
				t.Fatalf("URL %q 期望 ErrFetchConnect，实际 %v", raw, err)
			}
		}
	})

	t.Run("跳转到带 userinfo 或非 http 协议被拒", func(t *testing.T) {
		cases := []struct {
			name   string
			target func(baseURL string) string
		}{
			{"带 userinfo", func(baseURL string) string { return strings.Replace(baseURL, "http://", "http://u:p@", 1) + "/feed" }},
			{"非 http 协议", func(_ string) string { return "ftp://example.com/feed.xml" }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var srv *httptest.Server
				srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, tc.target(srv.URL), http.StatusFound)
				}))
				defer srv.Close()

				if _, err := NewFetcherForTest(2*time.Second, true).Fetch(context.Background(), srv.URL); !errors.Is(err, ErrFetchConnect) {
					t.Fatalf("期望 ErrFetchConnect，实际 %v", err)
				}
			})
		}
	})

	t.Run("调用方主动取消 ctx 透传 context.Canceled", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release
			_, _ = w.Write([]byte(rssSample))
		}))
		defer func() { close(release); srv.Close() }()

		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-started
			cancel()
		}()

		_, err := NewFetcherForTest(2*time.Second, true).Fetch(ctx, srv.URL)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("期望 context.Canceled，实际 %v", err)
		}
	})

	t.Run("EnableLoopbackForTest 放行回环但仍拦截私有网段跳转", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/redirect-private" {
				http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
				return
			}
			if gotUA := r.Header.Get("User-Agent"); gotUA != "MarsRSS/1.0" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(rssSample))
		}))
		defer srv.Close()

		f := NewFetcher(2 * time.Second)
		EnableLoopbackForTest(f)

		feed, err := f.Fetch(context.Background(), srv.URL)
		if err != nil {
			t.Fatalf("启用回环放行后应成功抓取: %v", err)
		}
		if len(feed.Items) != 2 {
			t.Fatalf("期望 2 条，实际 %d", len(feed.Items))
		}
		if _, err := f.Fetch(context.Background(), srv.URL+"/redirect-private"); !errors.Is(err, ErrFetchConnect) {
			t.Fatalf("启用回环放行后仍应拦截链路本地跳转，实际 %v", err)
		}
	})

	t.Run("恰好等于 maxBodyBytes 边界允许通过", func(t *testing.T) {
		prefix := `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>t</title><!--`
		suffix := `--></channel></rss>`
		padLen := maxBodyBytes - len(prefix) - len(suffix)
		exactBody := prefix + strings.Repeat("x", padLen) + suffix

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(exactBody))
		}))
		defer srv.Close()

		if _, err := NewFetcherForTest(5*time.Second, true).Fetch(context.Background(), srv.URL); err != nil {
			t.Fatalf("恰好 %d 字节应成功，实际 %v", maxBodyBytes, err)
		}
	})
}

func TestParseFeedBoundsItemsAndFields(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>t</title>`)
	huge := "https://example.com/" + strings.Repeat("a", maxLinkRunes+100)
	for i := 0; i < maxItemsPerFeed+5; i++ {
		fmt.Fprintf(&b, `<item><guid>%s-%d</guid><title>t%d</title><link>%s</link></item>`,
			strings.Repeat("g", maxGUIDRunes+50), i, i, huge)
	}
	b.WriteString(`</channel></rss>`)

	feed, err := ParseFeed([]byte(b.String()), time.Unix(0, 0))
	if err != nil {
		t.Fatalf("ParseFeed: %v", err)
	}
	if len(feed.Items) != maxItemsPerFeed {
		t.Fatalf("条目应封顶 %d，实际 %d", maxItemsPerFeed, len(feed.Items))
	}
	first := feed.Items[0]
	if !strings.HasPrefix(first.GUID, "sha256:") {
		t.Fatalf("超长 GUID 应被稳定哈希，实际 %q", first.GUID)
	}
	if utf8.RuneCountInString(first.Link) > maxLinkRunes {
		t.Fatalf("超长 link 应被截断，实际 %d 个字符", utf8.RuneCountInString(first.Link))
	}
}

func TestParseFeedGBK(t *testing.T) {
	const source = `<?xml version="1.0" encoding="GBK"?>
<rss version="2.0"><channel><title>中文源</title><item>
<guid>1</guid><title>中文标题</title><link>https://example.com/1</link>
</item></channel></rss>`
	encoded, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	feed, err := ParseFeed(encoded, time.Unix(0, 0))
	if err != nil {
		t.Fatalf("GBK feed 应可解析: %v", err)
	}
	if feed.Title != "中文源" || len(feed.Items) != 1 || feed.Items[0].Title != "中文标题" {
		t.Fatalf("GBK 内容解析错误: %+v", feed)
	}
}

func TestBoundLinkRejectsUnsafeSchemes(t *testing.T) {
	for _, raw := range []string{"javascript:alert(1)", "data:text/html,hi", "ftp://example.com/a", "  javascript:void(0)  "} {
		if got := boundLink(raw); got != "" {
			t.Fatalf("危险链接 %q 应被清空，实际 %q", raw, got)
		}
	}
	if got := boundLink("https://example.com/post"); got != "https://example.com/post" {
		t.Fatalf("合法 https 链接应保留，实际 %q", got)
	}
}

func TestFetchBodyReadTimeoutReturnsErrFetchTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<rss>"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-release
	}))
	defer func() { close(release); srv.Close() }()

	_, err := NewFetcherForTest(60*time.Millisecond, true).Fetch(context.Background(), srv.URL)
	if !errors.Is(err, ErrFetchTimeout) {
		t.Fatalf("读取响应体超时应返回 ErrFetchTimeout，实际 %v", err)
	}
}

func TestParseFeedKeepsNewestUniqueItemsRegardlessOfDocumentOrder(t *testing.T) {
	for _, atom := range []bool{false, true} {
		var body strings.Builder
		if atom {
			body.WriteString("<feed>")
		} else {
			body.WriteString("<rss><channel>")
		}
		start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		for i := 0; i < 251; i++ {
			id := i
			if i == 250 {
				id = 0
			}
			date := start.Add(time.Duration(i) * time.Hour)
			if atom {
				fmt.Fprintf(&body, "<entry><id>%d</id><published>%s</published></entry>", id, date.Format(time.RFC3339))
			} else {
				fmt.Fprintf(&body, "<item><guid>%d</guid><pubDate>%s</pubDate></item>", id, date.Format(time.RFC1123))
			}
		}
		if atom {
			body.WriteString("</feed>")
		} else {
			body.WriteString("</channel></rss>")
		}
		feed, err := ParseFeed([]byte(body.String()), start)
		if err != nil {
			t.Fatal(err)
		}
		if len(feed.Items) != maxItemsPerFeed || feed.Items[0].GUID != "0" || feed.Items[1].GUID != "249" {
			t.Fatalf("atom %v: did not keep newest posts after deduplication", atom)
		}
		for _, item := range feed.Items {
			if !item.PublishedAt.After(start) {
				t.Fatalf("atom %v: retained outdated duplicate: %+v", atom, item)
			}
		}
	}
}
