package ratelimit

import (
	"log/slog"
	"sync"
	"time"
)

const defaultMaxBuckets = 10_000

// Limiter 是固定窗口计数器：单实例、无外部依赖，够用且可预测。
// 多实例部署时换成 Redis 实现，接口保持不变。
type Limiter struct {
	mu                  sync.Mutex
	limit               int
	window              time.Duration
	maxBuckets          int
	buckets             map[string]*bucket
	nextGC              time.Time
	nextCapacityWarning time.Time
}

type bucket struct {
	start time.Time
	count int
}

func New(limit int, window time.Duration) *Limiter {
	return &Limiter{
		limit:      limit,
		window:     window,
		maxBuckets: defaultMaxBuckets,
		buckets:    make(map[string]*bucket),
		nextGC:     time.Now().Add(window),
	}
}

// Allow 返回是否放行；被拒时同时返回建议的重试等待时间。
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	_, ok, wait := l.take(key)
	return ok, wait
}

func (l *Limiter) Reserve(key string) (bool, time.Duration, func()) {
	reserved, ok, wait := l.take(key)
	if !ok {
		return false, wait, nil
	}
	var once sync.Once
	return true, 0, func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.buckets[key] == reserved && reserved.count > 0 {
				reserved.count--
				// 退还后归零立即删除，防止被其他维度拒绝的随机 key 滞留导致内存膨胀。
				if reserved.count == 0 {
					delete(l.buckets, key)
				}
			}
		})
	}
}

func (l *Limiter) take(key string) (*bucket, bool, time.Duration) {
	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if now.After(l.nextGC) {
		l.gc(now)
		l.nextGC = now.Add(l.window)
	}

	b, ok := l.buckets[key]
	if !ok || now.Sub(b.start) >= l.window {
		if !ok && l.maxBuckets > 0 && len(l.buckets) >= l.maxBuckets {
			l.gc(now)
			l.nextGC = now.Add(l.window)
			if len(l.buckets) >= l.maxBuckets {
				if !now.Before(l.nextCapacityWarning) {
					slog.Warn("rate limiter bucket capacity reached", "max_buckets", l.maxBuckets)
					l.nextCapacityWarning = now.Add(l.window)
				}
				return nil, false, l.window
			}
		}
		b = &bucket{start: now, count: 1}
		l.buckets[key] = b
		return b, true, 0
	}
	if b.count >= l.limit {
		return nil, false, b.start.Add(l.window).Sub(now)
	}
	b.count++
	return b, true, 0
}

// Reset 清除一个 key 的窗口计数。登录成功时只回退账号维度，
// IP 维度继续覆盖所有尝试，防止用成功登录兑换出额外的暴力破解配额。
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

func (l *Limiter) gc(now time.Time) {
	for k, b := range l.buckets {
		if now.Sub(b.start) >= l.window {
			delete(l.buckets, k)
		}
	}
}
