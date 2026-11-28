package rss

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
)

func isValidation(err error) bool {
	var e *errs.Error
	return errors.As(err, &e) && e.Code == errs.CodeValidation
}

func TestNormalizeFeedURL(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{"https", "https://sspai.com/feed.xml", "https://sspai.com/feed.xml", false},
		{"主机名转小写", "HTTPS://Example.ORG/Feed.xml", "https://example.org/Feed.xml", false},
		{"http", "http://example.org/rss", "http://example.org/rss", false},
		{"首尾空白", "  https://example.org/rss  ", "https://example.org/rss", false},
		{"空字符串", "", "", true},
		{"相对路径", "/feed.xml", "", true},
		{"file 协议", "file:///etc/passwd", "", true},
		{"gopher 协议", "gopher://example.org/feed", "", true},
		{"没有主机名", "https://", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := normalizeFeedURL(c.raw)
			if c.wantErr {
				if err == nil {
					t.Fatalf("期望报错，实际返回 %q", got)
				}
				if !isValidation(err) {
					t.Fatalf("期望 validation 错误，实际 %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("不该报错: %v", err)
			}
			if got != c.want {
				t.Fatalf("期望 %q，实际 %q", c.want, got)
			}
		})
	}
}

func TestNormalizeFeedURLTooLong(t *testing.T) {
	long := "https://example.org/" + string(make([]byte, maxURLLen))
	if _, err := normalizeFeedURL(long); err == nil {
		t.Fatal("超长 url 应该报错")
	}
}

func TestRetentionPlan(t *testing.T) {
	incoming := make([]Item, 60)
	for index := range incoming {
		incoming[index] = Item{
			ID: fmt.Sprintf("new-%d", index), GUID: fmt.Sprintf("guid-%d", index),
			PublishedAt: time.Unix(int64(100-index), 0),
		}
	}
	existing := append([]Item(nil), incoming[:50]...)
	for index := range existing {
		existing[index].ID = fmt.Sprintf("stored-%d", index)
	}
	newer := Item{ID: "newest", GUID: "newest", PublishedAt: time.Unix(101, 0)}
	undated := append([]Item(nil), incoming...)
	for index := range undated {
		undated[index].PublishedAt = time.Unix(102, 0)
	}
	cases := []struct {
		name       string
		existing   []Item
		incoming   []Item
		keep       int
		wantInsert int
		wantDrop   int
		wantTotal  int
	}{
		{"首次仅写入保留范围", nil, incoming, 50, 50, 0, 50},
		{"重复刷新不重插旧条目", existing, incoming, 50, 0, 0, 50},
		{"缺少日期的源保持原有条目", existing, undated, 50, 0, 0, 50},
		{"仅返回旧文章也不重插", existing, incoming[50:], 50, 0, 0, 50},
		{"新文章替换最旧文章", existing, append([]Item{newer}, incoming...), 50, 1, 1, 50},
		{"源内重复 GUID 只写一次", nil, []Item{newer, newer}, 50, 1, 0, 1},
		{"保留零条", existing, incoming, 0, 0, 50, 0},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			insert, drop, total := retentionPlan(test.existing, test.incoming, test.keep)
			if len(insert) != test.wantInsert || len(drop) != test.wantDrop || total != test.wantTotal {
				t.Fatalf("insert/drop/total = %d/%d/%d，期望 %d/%d/%d",
					len(insert), len(drop), total, test.wantInsert, test.wantDrop, test.wantTotal)
			}
		})
	}
}

func TestPollerStopsOnContextCancel(t *testing.T) {
	calls := make(chan struct{}, 16)
	p := &Poller{
		interval: 10 * time.Millisecond,
		refresh: func(context.Context) {
			select {
			case calls <- struct{}{}:
			default:
			}
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		p.Run(ctx)
		close(done)
	}()

	// 启动应先抓一次，再按 ticker 继续
	select {
	case <-calls:
	case <-time.After(time.Second):
		t.Fatal("启动后没有立即抓取")
	}
	time.Sleep(30 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ctx 取消后 Run 没有退出，goroutine 泄漏")
	}
}

func TestPollerDisabledWhenIntervalZero(t *testing.T) {
	p := &Poller{interval: 0, refresh: func(context.Context) {
		t.Error("间隔为 0 时不应抓取")
	}}
	done := make(chan struct{})
	go func() {
		p.Run(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("间隔为 0 时应立即返回")
	}
}

func TestItemsRejectsNegativeLimit(t *testing.T) {
	if _, _, err := (&Service{}).Items(t.Context(), -1, ""); !isValidation(err) {
		t.Fatalf("负数 limit 应返回 validation_failed，实际 %v", err)
	}
}

func TestRefreshRejectsConcurrentRun(t *testing.T) {
	svc := &Service{}
	svc.refreshMu.Lock()
	defer svc.refreshMu.Unlock()

	if _, err := svc.RefreshAll(t.Context()); !isConflict(err) {
		t.Fatalf("并发的全量刷新应返回 409，实际 %v", err)
	}
	if _, err := svc.RefreshFeed(t.Context(), "00000000-0000-0000-0000-000000000000"); !isConflict(err) {
		t.Fatalf("并发的单源刷新应返回 409，实际 %v", err)
	}
}

func isConflict(err error) bool {
	var e *errs.Error
	return errors.As(err, &e) && e.Code == errs.CodeConflict
}
