package auth

import (
	"net/http"
	"testing"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
	"github.com/joelabx/mars/services/api/internal/ratelimit"
)

func TestIPRejectionRefundsAccountQuota(t *testing.T) {
	svc := &Service{
		ipLimit: ratelimit.New(1, time.Minute),
		acctLim: ratelimit.New(1, time.Minute),
	}
	svc.ipLimit.Allow("ip:192.0.2.1")
	for attempt := 0; attempt < 3; attempt++ {
		_, err := svc.Login(t.Context(), LoginInput{Email: "user@example.com", Password: "test-value"}, LoginMeta{IP: "192.0.2.1"})
		if errs.From(err).Status != http.StatusTooManyRequests {
			t.Fatal("应由 IP 配额拒绝")
		}
	}
	if ok, _ := svc.acctLim.Allow("acct:user@example.com"); !ok {
		t.Fatal("尚未检查密码的请求不应消耗账号配额")
	}
}

func TestLoginRejectsEmptyInputBeforeExternalDependencies(t *testing.T) {
	svc := &Service{}
	_, err := svc.Login(t.Context(), LoginInput{}, LoginMeta{})
	if err == nil {
		t.Fatal("空邮箱和密码应返回 400")
	}
	e := errs.From(err)
	if e.Code != errs.CodeValidation || e.Status != http.StatusBadRequest {
		t.Fatalf("期望 validation_failed/400，实际 %s/%d", e.Code, e.Status)
	}
}

func TestLimitsNormalized(t *testing.T) {
	got := (Limits{}).normalized()
	want := DefaultLimits()
	if got != want {
		t.Fatalf("零值应归一成默认配额，期望 %+v，实际 %+v", want, got)
	}
}

func TestTooManyUsesStableErrorContract(t *testing.T) {
	err := tooMany(1500 * time.Millisecond)
	e := errs.From(err)
	if e.Code != errs.CodeTooManyRequests || e.Status != http.StatusTooManyRequests {
		t.Fatalf("期望 too_many_requests/429，实际 %s/%d", e.Code, e.Status)
	}
}
