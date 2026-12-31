package calendar

import "net/http"

// Register 只做路由登记，中间件由组装层注入。
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/calendar/month", requireUser(http.HandlerFunc(h.Month)))
}
