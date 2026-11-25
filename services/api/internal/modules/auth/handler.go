package auth

import (
	"net/http"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type UserResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

type loginResponse struct {
	User UserResponse `json:"user"`
}

type Handler struct {
	svc    *Service
	cookie authn.CookieConfig
}

func NewHandler(svc *Service, cookie authn.CookieConfig) *Handler {
	return &Handler{svc: svc, cookie: cookie}
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var in LoginInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.Login(r.Context(), in, LoginMeta{
		IP:        httpx.ClientIP(r),
		UserAgent: r.UserAgent(),
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	authn.SetSessionCookie(w, h.cookie, res.Token, res.ExpiresAt)
	httpx.WriteJSON(w, http.StatusOK, loginResponse{User: toUserResponse(res.Principal)})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(h.cookie.Name); err == nil && c.Value != "" {
		if err := h.svc.Logout(r.Context(), c.Value); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	// 即便本次请求刚好触发中间件续期，登出响应也只能下发清除 Cookie，避免双 Set-Cookie。
	w.Header().Del("Set-Cookie")
	authn.ClearSessionCookie(w, h.cookie)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	p, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, loginResponse{User: toUserResponse(*p)})
}

func toUserResponse(p authn.Principal) UserResponse {
	return UserResponse{ID: p.UserID, Email: p.Email, DisplayName: p.DisplayName, Role: p.Role}
}
