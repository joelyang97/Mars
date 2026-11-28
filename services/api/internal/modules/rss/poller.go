package rss

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Poller 按固定间隔刷新全部订阅源。Refresh 可注入，便于不连数据库验证退出行为。
type Poller struct {
	interval time.Duration
	log      *slog.Logger
	refresh  func(context.Context)
}

func NewPoller(svc *Service, log *slog.Logger, interval time.Duration) *Poller {
	return &Poller{
		interval: interval,
		log:      log,
		refresh: func(ctx context.Context) {
			results, err := svc.RefreshAll(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				log.Warn("rss poll failed", "reason", err.Error())
				return
			}
			for _, r := range results {
				if r.Error != "" {
					log.Warn("rss poll feed failed", "feed_id", r.FeedID, "reason", r.Error)
				}
			}
		},
	}
}

// Run 阻塞到 ctx 取消；interval <= 0 表示关闭轮询，直接返回。
// 启动先抓一次，再进入 ticker，避免刚配好源要等满一个周期。
func (p *Poller) Run(ctx context.Context) {
	if p.interval <= 0 {
		return
	}
	p.refresh(ctx)

	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.refresh(ctx)
		}
	}
}
