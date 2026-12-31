package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/buildinfo"
	"github.com/joelabx/mars/services/api/internal/config"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/httpx"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
	"github.com/joelabx/mars/services/api/internal/modules/calendar"
	"github.com/joelabx/mars/services/api/internal/modules/ledger"
	"github.com/joelabx/mars/services/api/internal/modules/rss"
	"github.com/joelabx/mars/services/api/internal/modules/todo"
	"github.com/joelabx/mars/services/api/internal/modules/worldclock"
)

const sessionCleanupInterval = time.Hour

// App 把 HTTP 处理器与后台任务一起交出去，组装点仍然只有这一个文件。
type App struct {
	Handler         http.Handler
	StartBackground func(ctx context.Context) func()
}

// New 是唯一的组装点：中间件顺序、模块注册、依赖注入都在这一个文件里。
// 加一个新能力 = 在这里多三行，而不是改平台层。
//
// 中间件执行顺序：RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux。
// Recover 在内、AccessLog 在外，panic 请求照样留下一条 500 访问日志。
func New(cfg config.Config, pool *pgxpool.Pool, log *slog.Logger) *App {
	cookie := authn.CookieConfig{Name: cfg.CookieName, Secure: cfg.CookieSecure}

	authRepo := auth.NewRepo(pool)
	limits := auth.DefaultLimits()
	if cfg.LoginIPLimit > 0 {
		limits.IPLimit = cfg.LoginIPLimit
	}
	if cfg.LoginAccountLimit > 0 {
		limits.AccountLimit = cfg.LoginAccountLimit
	}
	authSvc := auth.NewService(authRepo, log, cfg.SessionIdle, cfg.SessionAbsolute, limits)
	authHandler := auth.NewHandler(authSvc, cookie)
	session := &authn.SessionMiddleware{Cfg: cookie, Auth: authSvc.Authenticate}

	calendarSvc := calendar.NewService()
	calendarHandler := calendar.NewHandler(calendarSvc)

	todoRepo := todo.NewRepo(pool)
	todoSvc := todo.NewService(todoRepo)
	todoHandler := todo.NewHandler(todoSvc)

	ledgerRepo := ledger.NewRepo(pool)
	ledgerSvc := ledger.NewService(ledgerRepo)
	ledgerHandler := ledger.NewHandler(ledgerSvc)

	rssRepo := rss.NewRepo(pool)
	rssFetcher := rss.NewFetcher(cfg.RSSFetchTimeout)
	rssSvc := rss.NewService(rssRepo, rssFetcher, log)
	rssHandler := rss.NewHandler(rssSvc)

	worldClockRepo := worldclock.NewRepo(pool)
	worldClockSvc := worldclock.NewService(worldClockRepo)
	worldClockHandler := worldclock.NewHandler(worldClockSvc)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": buildinfo.Version})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			httpx.WriteError(w, r, errs.Internal(err))
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	authHandler.Register(mux, session.RequireUser)
	calendarHandler.Register(mux, session.RequireUser)
	todoHandler.Register(mux, session.RequireUser)
	ledgerHandler.Register(mux, session.RequireUser)
	rssHandler.Register(mux, session.RequireUser, session.RequireOwner)
	worldClockHandler.Register(mux, session.RequireUser)

	// 包裹顺序与执行顺序相反：最后包的 RequestID 最先执行。
	// 执行顺序 = RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux，
	// 这样 panic 被 Recover 兜住后仍会落在 AccessLog 之内，访问日志不会漏掉 500。
	var h http.Handler = mux
	h = httpx.SameOriginOnly(cfg.AllowedOrigins, cfg.TrustedProxies)(h)
	h = httpx.Recover(log)(h)
	h = httpx.AccessLog(log)(h)
	h = httpx.RealIP(cfg.TrustedProxies)(h)
	h = httpx.RequestID(h)

	poller := rss.NewPoller(rssSvc, log, cfg.RSSPollInterval)
	return &App{
		Handler: h,
		StartBackground: func(ctx context.Context) func() {
			var wg sync.WaitGroup
			wg.Add(3)
			go func() {
				defer wg.Done()
				poller.Run(ctx)
			}()
			go func() {
				defer wg.Done()
				runSessionCleanup(ctx, authSvc, log, sessionCleanupInterval)
			}()
			go func() {
				defer wg.Done()
				if cfg.FXPollInterval > 0 {
					ledger.RunFXPoller(ctx, ledgerSvc, log, cfg.FXPollInterval)
				}
			}()
			return wg.Wait
		},
	}
}

func runSessionCleanup(ctx context.Context, authSvc *auth.Service, log *slog.Logger, interval time.Duration) {
	cleanup := func() {
		deleted, err := authSvc.CleanupExpiredSessions(ctx)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				log.Warn("session cleanup failed", "err", err)
			}
			return
		}
		if deleted > 0 {
			log.Info("expired sessions cleaned", "deleted", deleted)
		}
	}
	cleanup()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}
