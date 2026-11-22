package rss

import (
	"context"
	"errors"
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

func TestTrimPlan(t *testing.T) {
	makeIDs := func(n int) []string {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = "id-" + string(rune('a'+i%26)) + "-" + time.Duration(i).String()
		}
		return ids
	}

	cases := []struct {
		name     string
		ids      []string
		keep     int
		wantDrop int
	}{
		{"不足上限不删", makeIDs(itemKeepLimit - 1), itemKeepLimit, 0},
		{"正好上限不删", makeIDs(itemKeepLimit), itemKeepLimit, 0},
		{"超出上限删多余", makeIDs(itemKeepLimit + 7), itemKeepLimit, 7},
		{"保留 0 全删", makeIDs(3), 0, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := trimPlan(c.ids, c.keep)
			if len(got) != c.wantDrop {
				t.Fatalf("期望删 %d 条，实际 %d", c.wantDrop, len(got))
			}
			// 被删的一定是最旧的那几条（ids 已按新到旧排序）
			if len(got) > 0 && got[0] != c.ids[len(c.ids)-len(got)] {
				t.Fatalf("删除的不是最旧的一条: %q", got[0])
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
