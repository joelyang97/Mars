package ratelimit

import (
	"sync"
	"testing"
	"time"
)

// 并发下计数器不能被撕裂：N 个 goroutine 抢 M 个配额，
// 放行数必须恰好等于 M，既不多发也不少发。
func TestLimiterConcurrentAllow(t *testing.T) {
	const (
		limit      = 25
		goroutines = 64
	)

	l := New(limit, time.Minute)

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		allowed int
	)
	start := make(chan struct{})
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start // 尽量让所有 goroutine 同时起跑
			if ok, _ := l.Allow("shared"); ok {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()

	if allowed != limit {
		t.Fatalf("并发下放行 %d 次，期望恰好 %d 次", allowed, limit)
	}
}

// 不同 key 并发互不干扰，且 map 写入不 panic（-race 下会直接报数据竞争）。
func TestLimiterConcurrentDistinctKeys(t *testing.T) {
	l := New(1, time.Minute)

	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			key := string(rune('a' + n%26))
			l.Allow(key)
		}(i)
	}
	wg.Wait()
}
