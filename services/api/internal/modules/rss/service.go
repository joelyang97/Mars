package rss

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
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
	if _, err := s.repo.FeedByURL(ctx, normalized); err == nil {
		return Feed{}, errs.New(errs.CodeConflict, http.StatusConflict, "该订阅源已存在")
	} else if !errors.Is(err, ErrNotFound) {
		return Feed{}, errs.Internal(fmt.Errorf("查询订阅源: %w", err))
	}

	// 源数量直接决定 RefreshAll 的 Goroutine 数与出站连接数，先在这里封顶。
	// CreateFeed 是低频人工动作，多一次 count 可以接受。
	existing, err := s.repo.Feeds(ctx)
	if err != nil {
		return Feed{}, errs.Internal(fmt.Errorf("查询订阅源: %w", err))
	}
	if len(existing) >= maxFeeds {
		return Feed{}, errs.New(errs.CodeConflict, http.StatusConflict,
			fmt.Sprintf("订阅源数量已达上限 %d", maxFeeds))
	}

	feed := Feed{ID: uuid.NewString(), URL: normalized}
	if err := s.repo.CreateFeed(ctx, feed); err != nil {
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
	if !s.refreshMu.TryLock() {
		return RefreshResult{}, errs.New(errs.CodeConflict, http.StatusConflict, "刷新正在进行，请稍后再试")
	}
	defer s.refreshMu.Unlock()

	if _, err := uuid.Parse(id); err != nil {
		return RefreshResult{}, errs.New(errs.CodeNotFound, http.StatusNotFound, "订阅源不存在")
	}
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
		return nil, errs.Internal(fmt.Errorf("查询订阅源: %w", err))
	}

	results := make([]RefreshResult, len(feeds))
	var wg sync.WaitGroup
	// 用带缓冲的 channel 当信号量，不引入 x/sync。
	sem := make(chan struct{}, refreshConcurrency)
	for i, feed := range feeds {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, f Feed) {
			defer wg.Done()
			defer func() { <-sem }()
			res, err := s.refresh(ctx, f)
			if err != nil {
				s.log.Warn("rss refresh failed", "feed_id", f.ID, "reason", err.Error())
				results[idx] = RefreshResult{FeedID: f.ID, Error: "内部错误，本次抓取未完成"}
				return
			}
			results[idx] = res
		}(i, feed)
	}
	wg.Wait()
	return results, nil
}

// refresh 抓一个源：抓取失败只记录原因并返回 200 语义的结果，不升级成 5xx。
func (s *Service) refresh(ctx context.Context, feed Feed) (RefreshResult, error) {
	now := s.now()
	parsed, fetchErr := s.fetcher.Fetch(ctx, feed.URL)
	if fetchErr != nil {
		reason := fetchErr.Error()
		if err := s.repo.UpdateFeedFetch(ctx, feed.ID, feed.Title, now, reason); err != nil {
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

	added, err := s.repo.InsertItems(ctx, items)
	if err != nil {
		return RefreshResult{}, errs.Internal(fmt.Errorf("写入条目: %w", err))
	}
	remaining, err := s.trim(ctx, feed.ID)
	if err != nil {
		return RefreshResult{}, err
	}
	if err := s.repo.UpdateFeedFetch(ctx, feed.ID, title, now, ""); err != nil {
		return RefreshResult{}, errs.Internal(fmt.Errorf("更新订阅源: %w", err))
	}
	return RefreshResult{FeedID: feed.ID, Added: added, Total: remaining}, nil
}

// trim 把该源的条目裁到 itemKeepLimit 条，返回裁剪后剩下的条数。
func (s *Service) trim(ctx context.Context, feedID string) (int, error) {
	ids, err := s.repo.ItemIDsByFeed(ctx, feedID)
	if err != nil {
		return 0, errs.Internal(fmt.Errorf("读取条目列表: %w", err))
	}
	drop := trimPlan(ids, itemKeepLimit)
	if len(drop) == 0 {
		return len(ids), nil
	}
	if _, err := s.repo.DeleteItems(ctx, drop); err != nil {
		return 0, errs.Internal(fmt.Errorf("裁剪条目: %w", err))
	}
	return len(ids) - len(drop), nil
}

// trimPlan 是纯函数：ids 按展示顺序（新到旧）给出，保留前 keep 条，其余返回待删。
func trimPlan(ids []string, keep int) []string {
	if keep < 0 {
		keep = 0
	}
	if len(ids) <= keep {
		return nil
	}
	return ids[keep:]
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
	if parsed.Host == "" {
		return "", errs.New(errs.CodeValidation, http.StatusBadRequest, "url 缺少主机名")
	}
	return parsed.String(), nil
}
