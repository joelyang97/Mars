package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

// clearEnv 把 Load 会读的变量真正 unset，避免本机环境把用例带偏。
// 注意不能用 t.Setenv(k, "")：LookupEnv 对空串仍返回 ok=true，
// 会让 COOKIE_SECURE 走到 ParseBool("") 而不是走默认值。
func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"APP_ENV", "APP_ADDR", "POSTGRES_URL", "FX_POLL_INTERVAL", "COOKIE_NAME", "COOKIE_SECURE",
		"SESSION_IDLE", "SESSION_ABSOLUTE", "TRUSTED_PROXIES", "ALLOWED_ORIGINS",
		"LOGIN_IP_LIMIT", "LOGIN_ACCOUNT_LIMIT", "LOG_LEVEL",
		"RSS_POLL_INTERVAL", "RSS_FETCH_TIMEOUT",
	} {
		t.Setenv(k, "sentinel")
		os.Unsetenv(k)
	}
	t.Setenv("POSTGRES_URL", "postgres://user:pw@127.0.0.1:5432/mars_test")
}

func TestLoadRejectsMissingPostgresURL(t *testing.T) {
	clearEnv(t)
	t.Setenv("POSTGRES_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("缺少 POSTGRES_URL 应报错")
	}
}

func TestLoadRejectsUnknownEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "production")
	if _, err := Load(); err == nil {
		t.Fatal("未知 APP_ENV 应报错，不能静默落到开发环境默认值")
	}
}

func TestLoadRejectsInvalidDurations(t *testing.T) {
	cases := []struct {
		name string
		key  string
		val  string
	}{
		{"非法 session 时长", "SESSION_IDLE", "7d"},
		{"负数 session 时长", "SESSION_IDLE", "-1h"},
		{"非法 RSS 轮询间隔", "RSS_POLL_INTERVAL", "30minutes"},
		{"负数 RSS 轮询间隔", "RSS_POLL_INTERVAL", "-30m"},
		{"非法 RSS 超时", "RSS_FETCH_TIMEOUT", "8seconds"},
		{"零 RSS 超时", "RSS_FETCH_TIMEOUT", "0"},
		{"超大 RSS 超时", "RSS_FETCH_TIMEOUT", "5m"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(c.key, c.val)
			if _, err := Load(); err == nil {
				t.Fatalf("%s=%s 应报错", c.key, c.val)
			}
		})
	}
}

func TestLoadRejectsIdleNotLessThanAbsolute(t *testing.T) {
	clearEnv(t)
	t.Setenv("SESSION_IDLE", "30h")
	t.Setenv("SESSION_ABSOLUTE", "30h")
	if _, err := Load(); err == nil {
		t.Fatal("SESSION_IDLE >= SESSION_ABSOLUTE 应报错")
	}
}

func TestLoadCookieSwitchesByEnv(t *testing.T) {
	cases := []struct {
		name   string
		env    string
		wantNm string
		wantSc bool
	}{
		{"生产环境切到 __Host- 前缀并强制 Secure", "prod", "__Host-mars_sid", true},
		{"开发环境用普通名字且不强制 Secure", "dev", "mars_sid", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("APP_ENV", c.env)
			cfg, err := Load()
			if err != nil {
				t.Fatalf("不该报错: %v", err)
			}
			if cfg.CookieName != c.wantNm || cfg.CookieSecure != c.wantSc {
				t.Fatalf("期望 %q/%v，实际 %q/%v", c.wantNm, c.wantSc, cfg.CookieName, cfg.CookieSecure)
			}
		})
	}
}

// __Host- 前缀本身强制 Secure，浏览器会直接拒收不 Secure 的同名 Cookie，
// 所以这个组合必须在装配前就报错，而不是等到线上发现登不上。
func TestLoadRejectsHostPrefixWithoutSecure(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "dev")
	t.Setenv("COOKIE_NAME", "__Host-mars_sid")
	t.Setenv("COOKIE_SECURE", "false")

	_, err := Load()
	if err == nil {
		t.Fatal("__Host- 前缀 + COOKIE_SECURE=false 应报错")
	}
	if !strings.Contains(err.Error(), "__Host-") {
		t.Fatalf("错误信息应点明 __Host- 前缀，实际 %v", err)
	}
}

func TestLoadRejectsSecureFalseInProd(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "prod")
	t.Setenv("COOKIE_SECURE", "false")

	if _, err := Load(); err == nil {
		t.Fatal("prod 下显式 COOKIE_SECURE=false 应报错")
	}
}

func TestLoadRejectsPlainCookieNameInProd(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "prod")
	t.Setenv("COOKIE_NAME", "mars_sid")
	if _, err := Load(); err == nil {
		t.Fatal("生产环境应拒绝缺少 __Host- 前缀的 Cookie")
	}
}

// 覆盖项在合法组合下仍然生效。
func TestLoadAllowsSecureOverrideInDev(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "dev")
	t.Setenv("COOKIE_SECURE", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	if !cfg.CookieSecure {
		t.Fatal("COOKIE_SECURE=true 应生效")
	}
}

func TestExplicitEmptyProxyAndOriginLists(t *testing.T) {
	clearEnv(t)
	withDefaults, err := Load()
	if err != nil || len(withDefaults.TrustedProxies) == 0 || len(withDefaults.AllowedOrigins) == 0 {
		t.Fatalf("默认配置未启用: %v", err)
	}
	t.Setenv("TRUSTED_PROXIES", "")
	t.Setenv("ALLOWED_ORIGINS", "")
	empty, err := Load()
	if err != nil || len(empty.TrustedProxies) != 0 || len(empty.AllowedOrigins) != 0 {
		t.Fatalf("显式空列表应覆盖默认配置: %v", err)
	}
}

func TestLoadFXPollInterval(t *testing.T) {
	clearEnv(t)
	for _, tc := range []struct {
		raw   string
		want  time.Duration
		valid bool
	}{
		{"", 12 * time.Hour, true},
		{"0", 0, true},
		{"-1h", 0, false},
	} {
		t.Setenv("FX_POLL_INTERVAL", tc.raw)
		cfg, err := Load()
		if (err == nil) != tc.valid || err == nil && cfg.FXPollInterval != tc.want {
			t.Errorf("FX_POLL_INTERVAL %q: got %s, %v", tc.raw, cfg.FXPollInterval, err)
		}
	}
}
