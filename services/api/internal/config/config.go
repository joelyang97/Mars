package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env               string
	Addr              string
	DatabaseURL       string
	CookieName        string
	CookieSecure      bool
	SessionIdle       time.Duration
	SessionAbsolute   time.Duration
	TrustedProxies    []string
	AllowedOrigins    []string
	LoginIPLimit      int
	LoginAccountLimit int
	LogLevel          slog.Level
	RSSPollInterval   time.Duration
	RSSFetchTimeout   time.Duration
}

func Load() (Config, error) {
	env := envOr("APP_ENV", "dev")
	c := Config{
		Env:               env,
		Addr:              envOr("APP_ADDR", ":8080"),
		DatabaseURL:       os.Getenv("POSTGRES_URL"),
		SessionIdle:       durationOr("SESSION_IDLE", 7*24*time.Hour),
		SessionAbsolute:   durationOr("SESSION_ABSOLUTE", 30*24*time.Hour),
		TrustedProxies:    splitList(envOr("TRUSTED_PROXIES", "127.0.0.1,::1")),
		AllowedOrigins:    splitList(envOr("ALLOWED_ORIGINS", defaultAllowedOrigins(env))),
		LoginIPLimit:      intOr("LOGIN_IP_LIMIT", 10),
		LoginAccountLimit: intOr("LOGIN_ACCOUNT_LIMIT", 5),
		LogLevel:          levelOr("LOG_LEVEL", slog.LevelInfo),
		// RSS_POLL_INTERVAL=0 表示关闭轮询，durationOr 会把 "0" 解析成 0
		RSSPollInterval: durationOr("RSS_POLL_INTERVAL", 30*time.Minute),
		RSSFetchTimeout: durationOr("RSS_FETCH_TIMEOUT", 8*time.Second),
	}
	if c.DatabaseURL == "" {
		return Config{}, fmt.Errorf("POSTGRES_URL 未设置")
	}
	if c.SessionIdle >= c.SessionAbsolute {
		return Config{}, fmt.Errorf("SESSION_IDLE(%s) 必须小于 SESSION_ABSOLUTE(%s)", c.SessionIdle, c.SessionAbsolute)
	}

	prod := env == "prod"
	if prod {
		c.CookieName = "__Host-mars_sid" // __Host- 前缀强制 Secure + Path=/ + 无 Domain
		c.CookieSecure = true
	} else {
		c.CookieName = "mars_sid"
		c.CookieSecure = false
	}
	if v := os.Getenv("COOKIE_NAME"); v != "" {
		c.CookieName = v
	}
	if v, ok := os.LookupEnv("COOKIE_SECURE"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("COOKIE_SECURE 不是合法布尔值: %w", err)
		}
		c.CookieSecure = b
	}
	return c, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func durationOr(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func levelOr(key string, fallback slog.Level) slog.Level {
	switch strings.ToLower(os.Getenv(key)) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	case "info":
		return slog.LevelInfo
	default:
		return fallback
	}
}

func intOr(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// 开发环境默认放行本地前端源；生产环境应显式配置 ALLOWED_ORIGINS，
// 或者由反代转发 X-Forwarded-Host（Nitro 已代转）。
func defaultAllowedOrigins(env string) string {
	if env == "prod" {
		return ""
	}
	return "http://localhost:3000,http://127.0.0.1:3000"
}

func splitList(v string) []string {
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
