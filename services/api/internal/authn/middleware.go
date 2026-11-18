package authn

import (
	"context"
	"net/http"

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
type Authenticator func(ctx context.Context, tokenHash []byte) (*Principal, error)

type SessionMiddleware struct {
	Cfg  CookieConfig
	Auth Authenticator
}

func (m *SessionMiddleware) RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(m.Cfg.Name)
		if err != nil || cookie.Value == "" {
			httpx.WriteError(w, r, errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "未登录"))
			return
		}
		p, err := m.Auth(r.Context(), HashToken(cookie.Value))
		if err != nil {
			httpx.WriteError(w, r, err)
			return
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
