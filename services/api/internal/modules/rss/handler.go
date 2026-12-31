package rss

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type feedResponse struct {
	ID            string     `json:"id"`
	URL           string     `json:"url"`
	Title         string     `json:"title"`
	LastFetchedAt *time.Time `json:"lastFetchedAt"`
	LastError     string     `json:"lastError"`
	ItemCount     int        `json:"itemCount"`
}

type feedsResponse struct {
	Feeds []feedResponse `json:"feeds"`
}

type createFeedRequest struct {
	URL string `json:"url"`
}

type feedEnvelope struct {
	Feed feedResponse `json:"feed"`
}

type refreshResultResponse struct {
	FeedID string `json:"feedId"`
	Added  int    `json:"added"`
	Total  int    `json:"total"`
	Error  string `json:"error"`
}

type refreshResponse struct {
	Result refreshResultResponse `json:"result"`
}

type refreshAllResponse struct {
	Results []refreshResultResponse `json:"results"`
}

type itemResponse struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Link        string    `json:"link"`
	PublishedAt time.Time `json:"publishedAt"`
	FeedID      string    `json:"feedId"`
	FeedTitle   string    `json:"feedTitle"`
}

type itemsResponse struct {
	Items []itemResponse `json:"items"`
	Total int            `json:"total"`
}

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// 全量刷新同步执行，在写截止时间前结束抓取并留出时间返回响应。
const (
	refreshFeedWriteBudget = 2*time.Minute + 30*time.Second
	refreshAllWriteBudget  = 4 * time.Minute
	refreshAllWorkBudget   = refreshAllWriteBudget - 5*time.Second
)

func (h *Handler) Feeds(w http.ResponseWriter, r *http.Request) {
	if !requirePrincipal(w, r) {
		return
	}
	feeds, err := h.svc.Feeds(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]feedResponse, 0, len(feeds))
	for _, f := range feeds {
		out = append(out, toFeedResponse(f))
	}
	httpx.WriteJSON(w, http.StatusOK, feedsResponse{Feeds: out})
}

func (h *Handler) CreateFeed(w http.ResponseWriter, r *http.Request) {
	if !requirePrincipal(w, r) {
		return
	}
	var in createFeedRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	feed, err := h.svc.CreateFeed(r.Context(), in.URL)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, feedEnvelope{Feed: toFeedResponse(feed)})
}

func (h *Handler) DeleteFeed(w http.ResponseWriter, r *http.Request) {
	if !requirePrincipal(w, r) {
		return
	}
	if err := h.svc.DeleteFeed(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusNoContent, nil)
}

func (h *Handler) RefreshFeed(w http.ResponseWriter, r *http.Request) {
	if !requirePrincipal(w, r) {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(refreshFeedWriteBudget))
	result, err := h.svc.RefreshFeed(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, refreshResponse{Result: toRefreshResultResponse(result)})
}

func (h *Handler) RefreshAll(w http.ResponseWriter, r *http.Request) {
	if !requirePrincipal(w, r) {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(refreshAllWriteBudget))
	ctx, cancel := context.WithTimeout(r.Context(), refreshAllWorkBudget)
	defer cancel()
	results, err := h.svc.RefreshAll(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		httpx.WriteError(w, r, errs.New("rss_refresh_timeout", http.StatusGatewayTimeout, "全量刷新超时，已完成的订阅源已保存"))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]refreshResultResponse, 0, len(results))
	for _, res := range results {
		out = append(out, toRefreshResultResponse(res))
	}
	httpx.WriteJSON(w, http.StatusOK, refreshAllResponse{Results: out})
}

func (h *Handler) Items(w http.ResponseWriter, r *http.Request) {
	if !requirePrincipal(w, r) {
		return
	}
	limit, err := queryLimit(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, total, err := h.svc.Items(r.Context(), limit, r.URL.Query().Get("feedId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]itemResponse, 0, len(items))
	for _, it := range items {
		out = append(out, toItemResponse(it))
	}
	httpx.WriteJSON(w, http.StatusOK, itemsResponse{Items: out, Total: total})
}

func requirePrincipal(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := authn.PrincipalFrom(r.Context()); ok {
		return true
	}
	httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
	return false
}

// queryLimit 缺省返回 0，由 service 填默认值；范围校验也在 service 里统一。
func queryLimit(r *http.Request) (int, error) {
	query := r.URL.Query()
	if !query.Has("limit") {
		return 0, nil
	}
	v, err := strconv.Atoi(query.Get("limit"))
	if err != nil {
		return 0, errs.New(errs.CodeValidation, http.StatusBadRequest, "limit 必须是整数")
	}
	if v == 0 {
		return 0, errs.New(errs.CodeValidation, http.StatusBadRequest, "limit 必须在 1-50 之间")
	}
	return v, nil
}

func toFeedResponse(f Feed) feedResponse {
	return feedResponse{
		ID:            f.ID,
		URL:           f.URL,
		Title:         f.Title,
		LastFetchedAt: f.LastFetchedAt,
		LastError:     f.LastError,
		ItemCount:     f.ItemCount,
	}
}

func toRefreshResultResponse(r RefreshResult) refreshResultResponse {
	return refreshResultResponse{FeedID: r.FeedID, Added: r.Added, Total: r.Total, Error: r.Error}
}

func toItemResponse(it Item) itemResponse {
	return itemResponse{
		ID:          it.ID,
		Title:       it.Title,
		Summary:     it.Summary,
		Link:        it.Link,
		PublishedAt: it.PublishedAt,
		FeedID:      it.FeedID,
		FeedTitle:   it.FeedTitle,
	}
}
