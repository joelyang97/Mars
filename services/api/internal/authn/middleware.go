package authn

import (
	"context"
	"net/http"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
)

type Principal struct {
	UserID      string
	Email       string
	DisplayName string
	Role        string
}

// Authenticator 把 token 哈希换成身份。放在 platform 里定义接口，
// 由业务模块实现——platform 不依赖任何业务包。
// 返回的 expiresAt 非零时表示会话刚刚续期，需要向浏览器续发 Cookie；零值表示无需下发。
type Authenticator func(ctx context.Context, tokenHash []byte) (*Principal, time.Time, error)

type SessionMiddleware struct {
	Cfg  CookieConfig
	Auth Authenticator
}

func (m *SessionMiddleware) authenticate(w http.ResponseWriter, r *http.Request) (*Principal, string, time.Time, bool) {
	cookie, err := r.Cookie(m.Cfg.Name)
	if err != nil || cookie.Value == "" {
		httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
		return nil, "", time.Time{}, false
	}
	p, expiresAt, err := m.Auth(r.Context(), HashToken(cookie.Value))
	if err != nil {
		httpx.WriteError(w, r, err)
		return nil, "", time.Time{}, false
	}
	return p, cookie.Value, expiresAt, true
}

func (m *SessionMiddleware) RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, token, expiresAt, ok := m.authenticate(w, r)
		if !ok {
			return
		}
		if !expiresAt.IsZero() {
			SetSessionCookie(w, m.Cfg, token, expiresAt)
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

// RequireOwner 在登录校验之上再限制为 owner。RSS 订阅源是全局数据，
// 写操作只交给 owner；editor 仍然可以读取。
func (m *SessionMiddleware) RequireOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, token, expiresAt, ok := m.authenticate(w, r)
		if !ok {
			return
		}
		if p.Role != "owner" {
			httpx.WriteError(w, r, errs.New(errs.CodeForbidden, http.StatusForbidden, "需要 owner 权限"))
			return
		}
		if !expiresAt.IsZero() {
			SetSessionCookie(w, m.Cfg, token, expiresAt)
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

func PrincipalFrom(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(*Principal)
	return p, ok
}
