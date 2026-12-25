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
	FXPollInterval    time.Duration
	RSSFetchTimeout   time.Duration
}

func Load() (Config, error) {
	env := envOr("APP_ENV", "dev")
	if env != "dev" && env != "prod" {
		return Config{}, fmt.Errorf("APP_ENV 只能是 dev 或 prod，收到 %q", env)
	}

	sessionIdle, err := durationOr("SESSION_IDLE", 7*24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	sessionAbsolute, err := durationOr("SESSION_ABSOLUTE", 30*24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	rssPollInterval, err := durationOr("RSS_POLL_INTERVAL", 30*time.Minute)
	if err != nil {
		return Config{}, err
	}
	fxPollInterval, err := durationOr("FX_POLL_INTERVAL", 12*time.Hour)
	if err != nil {
		return Config{}, err
	}
	rssFetchTimeout, err := durationOr("RSS_FETCH_TIMEOUT", 8*time.Second)
	if err != nil {
		return Config{}, err
	}
	loginIPLimit, err := intOr("LOGIN_IP_LIMIT", 10)
	if err != nil {
		return Config{}, err
	}
	loginAccountLimit, err := intOr("LOGIN_ACCOUNT_LIMIT", 5)
	if err != nil {
		return Config{}, err
	}
	logLevel, err := levelOr("LOG_LEVEL", slog.LevelInfo)
	if err != nil {
		return Config{}, err
	}

	c := Config{
		Env:               env,
		Addr:              envOr("APP_ADDR", ":8080"),
		DatabaseURL:       os.Getenv("POSTGRES_URL"),
		SessionIdle:       sessionIdle,
		SessionAbsolute:   sessionAbsolute,
		TrustedProxies:    envList("TRUSTED_PROXIES", "127.0.0.1,::1"),
		AllowedOrigins:    envList("ALLOWED_ORIGINS", defaultAllowedOrigins(env)),
		LoginIPLimit:      loginIPLimit,
		LoginAccountLimit: loginAccountLimit,
		LogLevel:          logLevel,
		// RSS_POLL_INTERVAL=0 表示关闭轮询。
		RSSPollInterval: rssPollInterval,
		FXPollInterval:  fxPollInterval,
		RSSFetchTimeout: rssFetchTimeout,
	}
	if c.DatabaseURL == "" {
		return Config{}, fmt.Errorf("POSTGRES_URL 未设置")
	}
	if c.SessionIdle <= 0 || c.SessionAbsolute <= 0 {
		return Config{}, fmt.Errorf("SESSION_IDLE 与 SESSION_ABSOLUTE 必须为正时长")
	}
	if c.SessionIdle >= c.SessionAbsolute {
		return Config{}, fmt.Errorf("SESSION_IDLE(%s) 必须小于 SESSION_ABSOLUTE(%s)", c.SessionIdle, c.SessionAbsolute)
	}
	if c.RSSPollInterval < 0 {
		return Config{}, fmt.Errorf("RSS_POLL_INTERVAL 不能为负数")
	}
	if c.FXPollInterval < 0 {
		return Config{}, fmt.Errorf("FX_POLL_INTERVAL 不能为负数")
	}
	if c.RSSFetchTimeout <= 0 || c.RSSFetchTimeout > 2*time.Minute {
		return Config{}, fmt.Errorf("RSS_FETCH_TIMEOUT 必须大于 0 且不超过 2m")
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
	if prod && !strings.HasPrefix(c.CookieName, "__Host-") {
		return Config{}, fmt.Errorf("APP_ENV=prod 时 COOKIE_NAME 必须带 __Host- 前缀")
	}
	if v, ok := os.LookupEnv("COOKIE_SECURE"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("COOKIE_SECURE 不是合法布尔值: %w", err)
		}
		c.CookieSecure = b
	}

	// 生产环境的名称必须带 __Host- 前缀，因此同样受 Secure 校验约束。
	if strings.HasPrefix(c.CookieName, "__Host-") && !c.CookieSecure {
		return Config{}, fmt.Errorf("COOKIE_NAME=%q 带 __Host- 前缀，必须同时 COOKIE_SECURE=true（浏览器会拒收非 Secure 的 __Host- Cookie）", c.CookieName)
	}
	return c, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func durationOr(key string, fallback time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s 不是合法时长: %w", key, err)
	}
	return d, nil
}

func levelOr(key string, fallback slog.Level) (slog.Level, error) {
	switch strings.ToLower(os.Getenv(key)) {
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	case "info":
		return slog.LevelInfo, nil
	case "":
		return fallback, nil
	default:
		return 0, fmt.Errorf("%s 不是合法日志级别，只能是 debug/info/warn/error", key)
	}
}

func intOr(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s 必须是正整数", key)
	}
	return n, nil
}

// 开发环境默认放行本地前端源；生产环境应显式配置 ALLOWED_ORIGINS，
// 或者由反代转发 X-Forwarded-Host（Nitro 已代转）。
func defaultAllowedOrigins(env string) string {
	if env == "prod" {
		return ""
	}
	return "http://localhost:3000,http://127.0.0.1:3000"
}

func envList(key, fallback string) []string {
	value, ok := os.LookupEnv(key)
	if !ok {
		value = fallback
	}
	return splitList(value)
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
