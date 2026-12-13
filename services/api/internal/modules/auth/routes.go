package auth

import "net/http"

// Register 只做路由登记，中间件由组装层注入，模块不自己决定全局策略。
func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.HandleFunc("POST /api/auth/login", h.Login)
	mux.HandleFunc("POST /api/auth/logout", h.Logout)
	mux.Handle("GET /api/auth/me", requireUser(http.HandlerFunc(h.Me)))
}
