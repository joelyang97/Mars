package ratelimit

import (
	"testing"
	"time"
)

func TestReservationRefundIsIsolated(t *testing.T) {
	limiter := New(2, time.Minute)
	_, _, refund := limiter.Reserve("account")
	limiter.Allow("account")
	refund()
	refund()
	if ok, _ := limiter.Allow("account"); !ok {
		t.Fatal("退还后应恢复一个名额")
	}
	if ok, _ := limiter.Allow("account"); ok {
		t.Fatal("退还不能清除其他尝试，且只能执行一次")
	}
}

func TestOldReservationCannotRefundNewWindow(t *testing.T) {
	limiter := New(1, time.Minute)
	_, _, refund := limiter.Reserve("account")
	limiter.Reset("account")
	limiter.Allow("account")
	refund()
	if ok, _ := limiter.Allow("account"); ok {
		t.Fatal("旧预约不能退还重建后的窗口")
	}
}

func TestLimiterBlocksAfterLimit(t *testing.T) {
	l := New(2, time.Minute)
	for i := 0; i < 2; i++ {
		if ok, _ := l.Allow("k"); !ok {
			t.Fatalf("第 %d 次不应被拒", i+1)
		}
	}
	ok, wait := l.Allow("k")
	if ok {
		t.Fatal("超过上限仍被放行")
	}
	if wait <= 0 {
		t.Fatalf("应给出正的重试等待时间，得到 %v", wait)
	}
}

func TestLimiterIsolatesKeys(t *testing.T) {
	l := New(1, time.Minute)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("a 首次应放行")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("a 第二次应被拒")
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("b 不应受 a 影响")
	}
}

func TestLimiterResetsAfterWindow(t *testing.T) {
	l := New(1, 30*time.Millisecond)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("首次应放行")
	}
	if ok, _ := l.Allow("k"); ok {
		t.Fatal("窗口内应被拒")
	}
	time.Sleep(60 * time.Millisecond)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("窗口过期后应重新放行")
	}
}

func TestLimiterReset(t *testing.T) {
	l := New(1, time.Minute)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("首次应放行")
	}
	if ok, _ := l.Allow("k"); ok {
		t.Fatal("配额用尽后应被拒")
	}
	l.Reset("k")
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("Reset 后应重新放行")
	}
}

func TestReservationRefundDeletesEmptyBucket(t *testing.T) {
	l := New(5, time.Minute)
	ok, _, refund := l.Reserve("random-email@example.com")
	if !ok {
		t.Fatal("首次预约应放行")
	}
	refund()
	if got := len(l.buckets); got != 0 {
		t.Fatalf("退还归零后应清理空桶，实际残留 %d 个", got)
	}
}

func TestLimiterCapsBucketCount(t *testing.T) {
	l := New(5, time.Minute)
	l.maxBuckets = 2
	if ok, _ := l.Allow("k1"); !ok {
		t.Fatal("k1 应放行")
	}
	if ok, _ := l.Allow("k2"); !ok {
		t.Fatal("k2 应放行")
	}
	if ok, wait := l.Allow("k3"); ok || wait <= 0 {
		t.Fatalf("桶满时应拒绝新 key 并返回等待时间，实际 ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.Allow("k1"); !ok {
		t.Fatal("已有 key 在配额内仍应正常工作")
	}
}
