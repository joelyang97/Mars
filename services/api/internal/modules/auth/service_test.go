package auth

import (
	"net/http"
	"testing"
	"time"

	"github.com/joelabx/mars/services/api/internal/errs"
)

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
