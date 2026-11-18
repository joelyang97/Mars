package logger

import (
	"log/slog"
	"os"
)

// New 返回全局 logger：生产环境输出 JSON 便于采集，开发环境输出可读文本。
func New(level slog.Level, env string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if env == "prod" {
		h = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(h)
}
