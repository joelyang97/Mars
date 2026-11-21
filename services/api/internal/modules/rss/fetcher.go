package rss

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// 出站抓取的硬上限：超出 2MB 不再读，避免被超大源拖死
	maxBodyBytes      = 2 << 20
	maxSummaryRunes   = 300
	maxTitleRunes     = 200
	maxFeedTitleRunes = 200
)

// 抓取失败原因会直接进响应体，所以只用中文短句，
// 不拼 URL 与底层错误，避免把可能带凭据的地址带进响应或日志。
var (
	ErrFetchTimeout  = errors.New("抓取超时")
	ErrFetchConnect  = errors.New("无法连接到订阅源")
	ErrFetchTooLarge = errors.New("订阅源响应体超过 2MB")
	ErrFetchFormat   = errors.New("内容不是合法的 RSS 或 Atom")
)

// ParsedItem 是解析出来、尚未落库的条目。
type ParsedItem struct {
	GUID        string
	Title       string
	Summary     string
	Link        string
	PublishedAt time.Time
}

type ParsedFeed struct {
	Title string
	Items []ParsedItem
}

// Fetcher 只负责取回并解析，不碰数据库。
type Fetcher struct {
	client *http.Client
	now    func() time.Time
}

func NewFetcher(timeout time.Duration) *Fetcher {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return &Fetcher{
		client: &http.Client{Timeout: timeout},
		now:    time.Now,
	}
}

func (f *Fetcher) Fetch(ctx context.Context, feedURL string) (ParsedFeed, error) {
	// 入库前已经校验过，这里再挡一次：出站请求绝不允许非 http/https
	target, err := url.Parse(feedURL)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return ParsedFeed{}, ErrFetchConnect
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return ParsedFeed{}, ErrFetchConnect
	}
	req.Header.Set("User-Agent", "MarsRSS/1.0")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml;q=0.9, */*;q=0.8")

	resp, err := f.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			return ParsedFeed{}, ErrFetchTimeout
		}
		return ParsedFeed{}, ErrFetchConnect
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ParsedFeed{}, fmt.Errorf("来源返回 HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return ParsedFeed{}, ErrFetchConnect
	}
	if len(body) > maxBodyBytes {
		return ParsedFeed{}, ErrFetchTooLarge
	}
	return ParseFeed(body, f.now())
}

// RSS 2.0 与 Atom 字段名不同，用一张结构体同时承载，按根元素判定格式。
type feedDocument struct {
	XMLName xml.Name
	Title   string      `xml:"title"`
	Channel channelXML  `xml:"channel"`
	Entries []atomEntry `xml:"entry"`
}

type channelXML struct {
	Title string     `xml:"title"`
	Items []rssItemX `xml:"item"`
}

type rssItemX struct {
	GUID        string `xml:"guid"`
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
}

type atomEntry struct {
	ID        string      `xml:"id"`
	Title     string      `xml:"title"`
	Published string      `xml:"published"`
	Updated   string      `xml:"updated"`
	Summary   string      `xml:"summary"`
	Content   string      `xml:"content"`
	Links     []atomLinkX `xml:"link"`
}

type atomLinkX struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

// ParseFeed 是纯函数：字节进，领域结构出，便于表驱动测试。
func ParseFeed(body []byte, fetchedAt time.Time) (ParsedFeed, error) {
	var doc feedDocument
	if err := xml.Unmarshal(body, &doc); err != nil {
		return ParsedFeed{}, ErrFetchFormat
	}
	switch doc.XMLName.Local {
	case "rss":
		return fromRSS(doc, fetchedAt), nil
	case "feed":
		return fromAtom(doc, fetchedAt), nil
	default:
		return ParsedFeed{}, ErrFetchFormat
	}
}

func fromRSS(doc feedDocument, fetchedAt time.Time) ParsedFeed {
	title := doc.Channel.Title
	if strings.TrimSpace(title) == "" {
		title = doc.Title
	}
	out := ParsedFeed{Title: cleanText(title, maxFeedTitleRunes)}
	for _, it := range doc.Channel.Items {
		link := strings.TrimSpace(it.Link)
		guid := strings.TrimSpace(it.GUID)
		if guid == "" {
			guid = link // 没有 guid 就退回链接，仍能稳定去重
		}
		if guid == "" {
			continue
		}
		published := parseRSSTime(it.PubDate)
		if published.IsZero() {
			published = fetchedAt
		}
		out.Items = append(out.Items, ParsedItem{
			GUID:        guid,
			Title:       cleanText(it.Title, maxTitleRunes),
			Summary:     cleanText(it.Description, maxSummaryRunes),
			Link:        link,
			PublishedAt: published,
		})
	}
	return out
}

func fromAtom(doc feedDocument, fetchedAt time.Time) ParsedFeed {
	out := ParsedFeed{Title: cleanText(doc.Title, maxFeedTitleRunes)}
	for _, e := range doc.Entries {
		link := atomLink(e.Links)
		guid := strings.TrimSpace(e.ID)
		if guid == "" {
			guid = link
		}
		if guid == "" {
			continue
		}
		published := parseAtomTime(e.Published)
		if published.IsZero() {
			published = parseAtomTime(e.Updated)
		}
		if published.IsZero() {
			published = fetchedAt
		}
		summary := e.Summary
		if strings.TrimSpace(summary) == "" {
			summary = e.Content
		}
		out.Items = append(out.Items, ParsedItem{
			GUID:        guid,
			Title:       cleanText(e.Title, maxTitleRunes),
			Summary:     cleanText(summary, maxSummaryRunes),
			Link:        link,
			PublishedAt: published,
		})
	}
	return out
}

// atomLink 优先取 rel=alternate（无 rel 也算），否则退回第一个链接。
func atomLink(links []atomLinkX) string {
	for _, l := range links {
		if l.Rel == "" || l.Rel == "alternate" {
			if href := strings.TrimSpace(l.Href); href != "" {
				return href
			}
		}
	}
	for _, l := range links {
		if href := strings.TrimSpace(l.Href); href != "" {
			return href
		}
	}
	return ""
}

var tagPattern = regexp.MustCompile("<[^>]*>")

// cleanText 先反转义实体（源站常把 HTML 再转义一层），再剥标签、折叠空白、按 rune 截断。
func cleanText(raw string, limit int) string {
	s := html.UnescapeString(raw)
	s = tagPattern.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	return truncateRunes(s, limit)
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	rs := []rune(s)
	return string(rs[:limit])
}

// RSS pubDate 的现实写法很杂，按常见度依次尝试。
var rssTimeLayouts = []string{
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02 15:04:05",
}

func parseRSSTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range rssTimeLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}

func parseAtomTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}
