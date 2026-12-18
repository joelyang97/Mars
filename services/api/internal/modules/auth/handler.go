package auth

import (
	"errors"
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
	c, err := r.Cookie(h.cookie.Name)
	if err != nil || c.Value == "" {
		authn.ClearSessionCookie(w, h.cookie)
		httpx.WriteError(w, r, errSessionExpired)
		return
	}
	if err := h.svc.Logout(r.Context(), c.Value); err != nil {
		if errors.Is(err, errSessionExpired) {
			authn.ClearSessionCookie(w, h.cookie)
		}
		httpx.WriteError(w, r, err)
		return
	}
	authn.ClearSessionCookie(w, h.cookie)
	httpx.WriteJSON(w, http.StatusNoContent, nil)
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
