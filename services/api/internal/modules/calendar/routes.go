package calendar

import "net/http"

// Register 只做路由登记，中间件由组装层注入。三个端点都读当前用户，
// 因此全部挂在 requireUser 下。
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/calendar/month", requireUser(http.HandlerFunc(h.Month)))
	mux.Handle("POST /api/calendar/events", requireUser(http.HandlerFunc(h.CreateEvent)))
	mux.Handle("DELETE /api/calendar/events/{id}", requireUser(http.HandlerFunc(h.DeleteEvent)))
}
