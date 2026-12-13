package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
)

type ctxKey int

const (
	requestIDKey ctxKey = iota
	clientIPKey
	loggerKey
)

const maxRequestIDLen = 64

func isValidRequestID(id string) bool {
	if len(id) == 0 || len(id) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if !isValidRequestID(id) {
			var b [8]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

func loggerFrom(ctx context.Context) *slog.Logger {
	log, _ := ctx.Value(loggerKey).(*slog.Logger)
	return log
}

// RealIP 仅在对端是可信代理时才采信 X-Forwarded-For 的最后一跳。
// 单层反代（Caddy/Nitro）下最后一跳就是真实客户端。
func RealIP(trusted []string) func(http.Handler) http.Handler {
	trustedSet := trustedPeers(trusted)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(trustedSet) > 0 && peerIsTrusted(r.RemoteAddr, trustedSet) {
				client, err := netip.ParseAddr(lastForwardedValue(r.Header.Values("X-Forwarded-For")))
				if err == nil && client.Zone() == "" {
					r = r.WithContext(context.WithValue(r.Context(), clientIPKey, client.Unmap().String()))
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func trustedPeers(raw []string) map[netip.Addr]struct{} {
	trusted := make(map[netip.Addr]struct{}, len(raw))
	for _, peer := range raw {
		if ip, err := netip.ParseAddr(peer); err == nil {
			trusted[ip.Unmap()] = struct{}{}
		}
	}
	return trusted
}

func peerIsTrusted(remoteAddr string, trusted map[netip.Addr]struct{}) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	_, ok := trusted[ip.Unmap()]
	return ok
}

func ClientIP(r *http.Request) string {
	if v, ok := r.Context().Value(clientIPKey).(string); ok {
		return v
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().WithZone("").String()
	}
	return host
}

// SameOriginOnly 拦截跨站写请求。SameSite=Lax 已经挡住大部分场景，
// 这层是纵深防御，代价接近零，所以不做 CSRF token。
func SameOriginOnly(allowedOrigins, trustedProxies []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, raw := range allowedOrigins {
		if origin := canonicalOrigin(raw); origin != "" {
			allowed[origin] = struct{}{}
		}
	}
	trusted := trustedPeers(trustedProxies)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				// 没有 Origin 的情况（curl、服务端调用、老浏览器）不做拦截，
				// 此时 SameSite=Lax 仍然生效。
				if origin := r.Header.Get("Origin"); origin != "" {
					if !originAllowed(origin, r, allowed, trusted) {
						WriteError(w, r, errs.New(errs.CodeForbidden, http.StatusForbidden, "跨站请求被拒绝"))
						return
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func originAllowed(origin string, r *http.Request, allowed map[string]struct{}, trusted map[netip.Addr]struct{}) bool {
	canonical := canonicalOrigin(origin)
	if canonical == "" {
		return false
	}
	if _, ok := allowed[canonical]; ok {
		return true
	}
	if peerIsTrusted(r.RemoteAddr, trusted) {
		hosts := r.Header.Values("X-Forwarded-Host")
		schemes := r.Header.Values("X-Forwarded-Proto")
		if len(hosts) != 0 || len(schemes) != 0 {
			// 可信代理覆盖 Host 和 Proto，每种头只能有一个值。
			if len(hosts) != 1 || len(schemes) != 1 || strings.Contains(hosts[0], ",") || strings.Contains(schemes[0], ",") {
				return false
			}
			return canonical == canonicalOrigin(strings.TrimSpace(schemes[0])+"://"+strings.TrimSpace(hosts[0]))
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return canonical == canonicalOrigin(scheme+"://"+r.Host)
}

func canonicalOrigin(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.User != nil || parsed.Hostname() == "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	port := parsed.Port()
	if port == "" {
		port = "80"
		if scheme == "https" {
			port = "443"
		}
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(parsed.Hostname()), port)
}

func lastForwardedValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	last := values[len(values)-1]
	return strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:])
}

func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic recovered",
						"panic", fmt.Sprint(rec),
						"stack", string(debug.Stack()),
						"request_id", RequestIDFrom(r.Context()),
					)
					WriteError(w, r, errs.Internal(fmt.Errorf("panic: %v", rec)))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

// ResponseController 通过 Unwrap 找到底层连接；缺了它，handler 里
// 调 SetWriteDeadline 会静默失败，全量刷新仍会被全局 30 秒 WriteTimeout 截断。
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

func AccessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w}
			r = r.WithContext(context.WithValue(r.Context(), loggerKey, log))
			next.ServeHTTP(rec, r)
			if rec.status == 0 {
				rec.status = http.StatusOK
			}
			log.Info("http",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"bytes", rec.bytes,
				"ip", ClientIP(r),
				"dur_ms", time.Since(start).Milliseconds(),
				"request_id", RequestIDFrom(r.Context()),
			)
		})
	}
}
