package rss

import "net/http"

// Register 只登记路由，中间件由组装层注入。读取端点只要求登录；
// 订阅源是全局数据，写端点额外要求 owner。
func (h *Handler) Register(mux *http.ServeMux, requireUser, requireOwner func(http.Handler) http.Handler) {
	mux.Handle("GET /api/rss/feeds", requireUser(http.HandlerFunc(h.Feeds)))
	mux.Handle("POST /api/rss/feeds", requireOwner(http.HandlerFunc(h.CreateFeed)))
	mux.Handle("DELETE /api/rss/feeds/{id}", requireOwner(http.HandlerFunc(h.DeleteFeed)))
	mux.Handle("POST /api/rss/feeds/{id}/refresh", requireOwner(http.HandlerFunc(h.RefreshFeed)))
	mux.Handle("POST /api/rss/refresh", requireOwner(http.HandlerFunc(h.RefreshAll)))
	mux.Handle("GET /api/rss/items", requireUser(http.HandlerFunc(h.Items)))
}
