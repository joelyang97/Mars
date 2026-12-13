package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/ratelimit"
)

const (
	MaxEmailBytes    = 320
	MaxPasswordBytes = 1024
)

var errSessionExpired = errs.New(errs.CodeUnauthorized, http.StatusUnauthorized, "会话已失效，请重新登录")

// 登录失败一律返回同一句话：不区分“邮箱不存在”和“密码错误”。
var errInvalidCredentials = errs.New(errs.CodeInvalidCredentials, http.StatusUnauthorized, "邮箱或密码错误")

type LoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type LoginMeta struct {
	IP        string
	UserAgent string
}

type LoginResult struct {
	Token     string
	ExpiresAt time.Time
	Principal authn.Principal
}

// Limits 是登录限流的可调参数；测试与本地开发可以放宽。
type Limits struct {
	IPLimit       int
	AccountLimit  int
	IPWindow      time.Duration
	AccountWindow time.Duration
}

func DefaultLimits() Limits {
	return Limits{
		IPLimit:       10,
		AccountLimit:  5,
		IPWindow:      5 * time.Minute,
		AccountWindow: 15 * time.Minute,
	}
}

func (l Limits) normalized() Limits {
	if l.IPLimit <= 0 {
		l.IPLimit = 10
	}
	if l.AccountLimit <= 0 {
		l.AccountLimit = 5
	}
	if l.IPWindow <= 0 {
		l.IPWindow = 5 * time.Minute
	}
	if l.AccountWindow <= 0 {
		l.AccountWindow = 15 * time.Minute
	}
	return l
}

type Service struct {
	repo     *Repo
	log      *slog.Logger
	idle     time.Duration
	absolute time.Duration
	ipLimit  *ratelimit.Limiter
	acctLim  *ratelimit.Limiter
}

func NewService(repo *Repo, log *slog.Logger, idle, absolute time.Duration, limits Limits) *Service {
	authn.WarmPasswordHashing()
	limits = limits.normalized()
	return &Service{
		repo:     repo,
		log:      log,
		idle:     idle,
		absolute: absolute,
		ipLimit:  ratelimit.New(limits.IPLimit, limits.IPWindow),
		acctLim:  ratelimit.New(limits.AccountLimit, limits.AccountWindow),
	}
}

func (s *Service) Login(ctx context.Context, in LoginInput, meta LoginMeta) (LoginResult, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" || in.Password == "" {
		return LoginResult{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "邮箱和密码不能为空")
	}
	if len(in.Password) > MaxPasswordBytes || len(email) > MaxEmailBytes {
		return LoginResult{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "邮箱或密码超出长度限制")
	}

	if strings.ContainsRune(email, '\x00') {
		return LoginResult{}, errs.New(errs.CodeValidation, http.StatusBadRequest, "邮箱含无效字符")
	}

	// 限流优先级：账号维度在前，IP 维度在后。
	// 反过来的话，一个攻击者横扫多个邮箱会先把同出口的 IP 配额打满，
	// 同一 NAT 下的真人会被连带 429。账号维度只锁定被攻击的那个邮箱，
	// 被它挡下的请求也就不再消耗 IP 配额。
	ok, wait, refund := s.acctLim.Reserve("acct:" + email)
	if !ok {
		return LoginResult{}, tooMany(wait)
	}
	failedCredentials := false
	defer func() {
		if !failedCredentials {
			refund()
		}
	}()
	if ok, wait := s.ipLimit.Allow("ip:" + meta.IP); !ok {
		return LoginResult{}, tooMany(wait)
	}

	user, err := s.repo.UserByEmail(ctx, email)
	switch {
	case errors.Is(err, ErrNotFound):
		failedCredentials = true
		// 账不存在也要真跑一次 argon2，否则响应时间就是账号枚举接口
		authn.VerifyDummy(in.Password)
		s.log.Warn("login failed", "reason", "unknown_user", "ip", meta.IP)
		return LoginResult{}, errInvalidCredentials
	case err != nil:
		return LoginResult{}, errs.Internal(fmt.Errorf("查询用户: %w", err))
	}
	if user.Disabled {
		failedCredentials = true
		authn.VerifyDummy(in.Password)
		s.log.Warn("login failed", "reason", "disabled", "user_id", user.ID, "ip", meta.IP)
		return LoginResult{}, errInvalidCredentials
	}

	matched, needsRehash, err := authn.VerifyPassword(user.PasswordHash, in.Password)
	if err != nil {
		return LoginResult{}, errs.Internal(fmt.Errorf("校验密码: %w", err))
	}
	if !matched {
		failedCredentials = true
		s.log.Warn("login failed", "reason", "bad_password", "user_id", user.ID, "ip", meta.IP)
		return LoginResult{}, errInvalidCredentials
	}
	// 参数升级：用户下次登录时顺手把旧哈希换成当前参数，不需要迁移脚本
	var rehash string
	if needsRehash {
		rehash, err = authn.HashPassword(in.Password)
		if err != nil {
			return LoginResult{}, errs.Internal(fmt.Errorf("升级密码哈希: %w", err))
		}
	}

	token, hash, err := authn.NewToken()
	if err != nil {
		return LoginResult{}, errs.Internal(fmt.Errorf("生成会话: %w", err))
	}
	now := time.Now()
	idleExp := now.Add(s.idle)
	absExp := now.Add(s.absolute)
	user, err = s.repo.CreateSession(ctx, hash, user, rehash, idleExp, absExp, meta.IP, meta.UserAgent)
	if errors.Is(err, ErrNotFound) {
		return LoginResult{}, errInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, errs.Internal(fmt.Errorf("写入会话: %w", err))
	}
	s.acctLim.Reset("acct:" + email)

	s.log.Info("login ok", "user_id", user.ID, "ip", meta.IP)
	return LoginResult{
		Token:     token,
		ExpiresAt: idleExp,
		Principal: authn.Principal{
			UserID:      user.ID,
			Email:       user.Email,
			DisplayName: user.DisplayName,
			Role:        user.Role,
		},
	}, nil
}

func (s *Service) Logout(ctx context.Context, rawToken string) error {
	err := s.repo.DeleteSession(ctx, authn.HashToken(rawToken))
	if errors.Is(err, ErrNotFound) {
		return errSessionExpired
	}
	if err != nil {
		return errs.Internal(fmt.Errorf("删除会话: %w", err))
	}
	return nil
}

// Authenticate 只在剩余寿命不足一半且过期时间仍可延长时尝试续期。
// 返回非零时间表示本次请求已延长会话，中间件可续发 Cookie。
func (s *Service) Authenticate(ctx context.Context, tokenHash []byte) (*authn.Principal, time.Time, error) {
	p, idleExp, absoluteExp, err := s.repo.SessionUser(ctx, tokenHash)
	if errors.Is(err, ErrNotFound) {
		return nil, time.Time{}, errSessionExpired
	}
	if err != nil {
		return nil, time.Time{}, errs.Internal(fmt.Errorf("读取会话: %w", err))
	}
	now := time.Now()
	renewBefore := now.Add(s.idle / 2)
	if idleExp.Before(absoluteExp) && idleExp.Before(renewBefore) {
		renewed, err := s.repo.TouchSession(ctx, tokenHash, now.Add(s.idle), renewBefore)
		if errors.Is(err, ErrNotFound) {
			return nil, time.Time{}, errSessionExpired
		}
		if err != nil {
			s.log.Warn("session touch failed", "user_id", p.UserID, "err", err)
		} else {
			return p, renewed, nil
		}
	}
	return p, time.Time{}, nil
}

// CleanupExpiredSessions 清理已过期或已吊销的会话行，避免 sessions 表长期膨胀。
func (s *Service) CleanupExpiredSessions(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredSessions(ctx)
}

func tooMany(wait time.Duration) error {
	secs := max(1, int(math.Ceil(wait.Seconds())))
	err := errs.New(errs.CodeTooManyRequests, http.StatusTooManyRequests,
		fmt.Sprintf("登录尝试过于频繁，请 %d 秒后重试", secs))
	err.RetryAfterSeconds = secs
	return err
}
