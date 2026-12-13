package rss

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/joelabx/mars/services/api/internal/errs"
)

const (
	// 每个源只保留最近 50 条，避免长期轮询把库撑大
	itemKeepLimit = 50
	maxURLLen     = 2048
	defaultLimit  = 10
	maxLimit      = 50
	// maxFeeds 是订阅源数量上限：RefreshAll 会为每个源起一个 goroutine，
	// 不设上限时源数量就是出站并发数与内存用量的上限。
	maxFeeds = 200
	// refreshConcurrency 限制一次全量刷新的并发抓取数。
	refreshConcurrency = 8
)

// RefreshResult 是单个源的刷新结果；抓取失败也走这里，而不是 5xx。
type RefreshResult struct {
	FeedID string
	Added  int
	Total  int
	Error  string
}

type Service struct {
	repo    *Repo
	fetcher *Fetcher
	log     *slog.Logger
	now     func() time.Time
	// refreshMu 串行化刷新：poller 与手动 refresh 同时跑会读到同一份 id 列表
	// 并各自 trim，Total 就算错了。并发请求直接返回 409，不排队等待整轮抓取。
	refreshMu sync.Mutex
}

func NewService(repo *Repo, fetcher *Fetcher, log *slog.Logger) *Service {
	return &Service{repo: repo, fetcher: fetcher, log: log, now: time.Now}
}

func (s *Service) Feeds(ctx context.Context) ([]Feed, error) {
	feeds, err := s.repo.Feeds(ctx)
	if err != nil {
		return nil, errs.Internal(fmt.Errorf("查询订阅源: %w", err))
	}
	return feeds, nil
}

func (s *Service) CreateFeed(ctx context.Context, rawURL string) (Feed, error) {
	normalized, err := normalizeFeedURL(rawURL)
	if err != nil {
		return Feed{}, err
	}

	feed := Feed{ID: uuid.NewString(), URL: normalized}
	if err := s.repo.CreateFeed(ctx, feed, maxFeeds); err != nil {
		if errors.Is(err, ErrLimit) {
			return Feed{}, errs.New(errs.CodeConflict, http.StatusConflict,
				fmt.Sprintf("订阅源数量已达上限 %d", maxFeeds))
		}
		if errors.Is(err, ErrDuplicate) {
			return Feed{}, errs.New(errs.CodeConflict, http.StatusConflict, "该订阅源已存在")
		}
		return Feed{}, errs.Internal(fmt.Errorf("创建订阅源: %w", err))
	}
	return feed, nil
}

func (s *Service) DeleteFeed(ctx context.Context, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return errs.New(errs.CodeNotFound, http.StatusNotFound, "订阅源不存在")
	}
	if err := s.repo.DeleteFeed(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return errs.New(errs.CodeNotFound, http.StatusNotFound, "订阅源不存在")
		}
		return errs.Internal(fmt.Errorf("删除订阅源: %w", err))
	}
	return nil
}

func (s *Service) RefreshFeed(ctx context.Context, id string) (RefreshResult, error) {
	if _, err := uuid.Parse(id); err != nil {
		return RefreshResult{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "订阅源不存在")
	}
	if !s.refreshMu.TryLock() {
		return RefreshResult{}, errs.New(errs.CodeConflict, http.StatusConflict, "刷新正在进行，请稍后再试")
	}
	defer s.refreshMu.Unlock()

	feed, err := s.repo.FeedByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return RefreshResult{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "订阅源不存在")
	}
	if err != nil {
		return RefreshResult{}, errs.Internal(fmt.Errorf("查询订阅源: %w", err))
	}
	return s.refresh(ctx, feed)
}

// RefreshAll 并发抓取全部源：单个源失败不影响其他源，结果顺序与源顺序一致。
// 整轮刷新串行执行，且单轮内的并发抓取数封顶 refreshConcurrency。
func (s *Service) RefreshAll(ctx context.Context) ([]RefreshResult, error) {
	if !s.refreshMu.TryLock() {
		return nil, errs.New(errs.CodeConflict, http.StatusConflict, "刷新正在进行，请稍后再试")
	}
	defer s.refreshMu.Unlock()

	feeds, err := s.repo.Feeds(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errs.Internal(fmt.Errorf("查询订阅源: %w", err))
	}

	results := make([]RefreshResult, len(feeds))
	var wg sync.WaitGroup
	// 用带缓冲的 channel 当信号量，不引入 x/sync。
	sem := make(chan struct{}, refreshConcurrency)
loop:
	for i, feed := range feeds {
		select {
		case <-ctx.Done():
			break loop
		case sem <- struct{}{}:
		}
		if ctx.Err() != nil {
			<-sem
			break loop
		}
		wg.Add(1)
		go func(idx int, f Feed) {
			defer wg.Done()
			defer func() { <-sem }()
			res, err := s.refresh(ctx, f)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				s.log.Warn("rss refresh failed", "feed_id", f.ID, "reason", err.Error())
				results[idx] = RefreshResult{FeedID: f.ID, Error: "内部错误，本次抓取未完成"}
				return
			}
			results[idx] = res
		}(i, feed)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return results, nil
}

// refresh 抓一个源：抓取失败只记录原因并返回 200 语义的结果，不升级成 5xx。
func (s *Service) refresh(ctx context.Context, feed Feed) (RefreshResult, error) {
	now := s.now()
	parsed, fetchErr := s.fetcher.Fetch(ctx, feed.URL)
	if fetchErr != nil {
		if ctx.Err() != nil {
			return RefreshResult{}, ctx.Err()
		}
		reason := fetchErr.Error()
		if err := s.repo.UpdateFeedFetch(ctx, feed.ID, feed.Title, now, reason); err != nil {
			if errors.Is(err, context.Canceled) && ctx.Err() != nil {
				return RefreshResult{}, context.Canceled
			}
			return RefreshResult{}, errs.Internal(fmt.Errorf("记录抓取失败: %w", err))
		}
		s.log.Warn("rss fetch failed", "feed_id", feed.ID, "reason", reason)
		return RefreshResult{FeedID: feed.ID, Error: reason}, nil
	}

	title := feed.Title
	if parsed.Title != "" {
		title = parsed.Title
	}

	items := make([]Item, 0, len(parsed.Items))
	for _, p := range parsed.Items {
		items = append(items, Item{
			ID:          uuid.NewString(),
			FeedID:      feed.ID,
			GUID:        p.GUID,
			Title:       p.Title,
			Summary:     p.Summary,
			Link:        p.Link,
			PublishedAt: p.PublishedAt,
		})
	}

	feed.Title = title
	added, remaining, err := s.repo.SaveFetch(ctx, feed, items, now, itemKeepLimit)
	if errors.Is(err, ErrNotFound) {
		return RefreshResult{FeedID: feed.ID, Error: "订阅源不存在"}, nil
	}
	if err != nil {
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			return RefreshResult{}, context.Canceled
		}
		return RefreshResult{}, errs.Internal(fmt.Errorf("保存抓取结果: %w", err))
	}
	return RefreshResult{FeedID: feed.ID, Added: added, Total: remaining}, nil
}

func retentionPlan(existing, incoming []Item, keep int) ([]Item, []string, int) {
	if keep < 0 {
		keep = 0
	}
	candidates := make([]Item, 0, len(incoming))
	seen := make(map[string]bool, len(incoming))
	for _, item := range incoming {
		if !seen[item.GUID] {
			seen[item.GUID] = true
			candidates = append(candidates, item)
		}
	}
	sort.SliceStable(candidates, func(left, right int) bool {
		return candidates[left].PublishedAt.After(candidates[right].PublishedAt)
	})
	candidates = candidates[:min(len(candidates), keep)]
	known := make(map[string]bool, len(existing)+len(incoming))
	stored := make(map[string]bool, len(existing))
	combined := make([]Item, 0, len(existing)+len(incoming))
	for _, item := range existing {
		known[item.GUID] = true
		stored[item.ID] = true
		combined = append(combined, item)
	}
	for _, item := range candidates {
		if !known[item.GUID] {
			known[item.GUID] = true
			combined = append(combined, item)
		}
	}
	sort.SliceStable(combined, func(left, right int) bool {
		return combined[left].PublishedAt.After(combined[right].PublishedAt)
	})
	total := min(len(combined), keep)
	var insert []Item
	retained := make(map[string]bool, total)
	for _, item := range combined[:total] {
		retained[item.ID] = true
		if !stored[item.ID] {
			insert = append(insert, item)
		}
	}
	var drop []string
	for _, item := range existing {
		if !retained[item.ID] {
			drop = append(drop, item.ID)
		}
	}
	return insert, drop, total
}

func (s *Service) Items(ctx context.Context, limit int, feedID string) ([]Item, int, error) {
	if limit < 0 {
		return nil, 0, errs.New(errs.CodeValidation, http.StatusBadRequest, "limit 必须在 1-50 之间")
	}
	if limit == 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		return nil, 0, errs.New(errs.CodeValidation, http.StatusBadRequest, "limit 必须在 1-50 之间")
	}
	if feedID != "" {
		if _, err := uuid.Parse(feedID); err != nil {
			return nil, 0, errs.New(errs.CodeValidation, http.StatusBadRequest, "feedId 不是合法的 uuid")
		}
	}
	items, total, err := s.repo.Items(ctx, limit, feedID)
	if err != nil {
		return nil, 0, errs.Internal(fmt.Errorf("查询条目: %w", err))
	}
	return items, total, nil
}

// normalizeFeedURL 只放行 http/https 的绝对地址，挡掉 file://、gopher:// 这类 SSRF 面。
func normalizeFeedURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "url 不能为空")
	}
	if len(trimmed) > maxURLLen {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "url 长度不能超过 2048")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "url 不是合法地址")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "只支持 http 或 https 的订阅源")
	}
	if parsed.User != nil {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "订阅源地址不能包含用户名或密码")
	}
	if parsed.Hostname() == "" {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "url 缺少主机名")
	}
	parsed.Host = strings.ToLower(parsed.Host)
	return parsed.String(), nil
}
