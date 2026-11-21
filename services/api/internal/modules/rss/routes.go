package rss

import "net/http"

// Register 只登记路由，中间件由组装层注入。六个端点都要读当前用户，因此全挂 requireUser。
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/rss/feeds", requireUser(http.HandlerFunc(h.Feeds)))
	mux.Handle("POST /api/rss/feeds", requireUser(http.HandlerFunc(h.CreateFeed)))
	mux.Handle("DELETE /api/rss/feeds/{id}", requireUser(http.HandlerFunc(h.DeleteFeed)))
	mux.Handle("POST /api/rss/feeds/{id}/refresh", requireUser(http.HandlerFunc(h.RefreshFeed)))
	mux.Handle("POST /api/rss/refresh", requireUser(http.HandlerFunc(h.RefreshAll)))
	mux.Handle("GET /api/rss/items", requireUser(http.HandlerFunc(h.Items)))
}
