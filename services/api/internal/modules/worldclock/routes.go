package worldclock

import "net/http"

// Register 只登记路由，中间件由组装层注入。时区列表属于当前用户，
// 因此三个端点全部要求登录。
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/world-clock/zones", requireUser(http.HandlerFunc(h.Zones)))
	mux.Handle("POST /api/world-clock/zones", requireUser(http.HandlerFunc(h.Add)))
	mux.Handle("DELETE /api/world-clock/zones/{id}", requireUser(http.HandlerFunc(h.Delete)))
}
