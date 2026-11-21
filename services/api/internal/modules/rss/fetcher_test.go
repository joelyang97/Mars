package rss

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
	t.Run("成功", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(rssSample))
		}))
		defer srv.Close()

		got, err := NewFetcher(2*time.Second).Fetch(context.Background(), srv.URL)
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

		if _, err := NewFetcher(2*time.Second).Fetch(context.Background(), srv.URL); err == nil {
			t.Fatal("HTTP 500 应该报错")
		}
	})

	t.Run("超大响应体", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", maxBodyBytes+10)))
		}))
		defer srv.Close()

		_, err := NewFetcher(5*time.Second).Fetch(context.Background(), srv.URL)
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

		_, err := NewFetcher(50*time.Millisecond).Fetch(context.Background(), srv.URL)
		if !errors.Is(err, ErrFetchTimeout) {
			t.Fatalf("期望 ErrFetchTimeout，实际 %v", err)
		}
	})
}
