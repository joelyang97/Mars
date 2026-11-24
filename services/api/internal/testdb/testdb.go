package testdb

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/joelabx/mars/services/api/internal/db"
)

func Open(t *testing.T) *pgxpool.Pool {
	t.Helper()
	connectionURL := os.Getenv("MARS_TEST_POSTGRES_URL")
	if connectionURL == "" {
		t.Skip("设置 MARS_TEST_POSTGRES_URL 以在隔离 schema 中运行数据库回归测试")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, connectionURL)
	if err != nil {
		t.Fatal("连接测试数据库失败")
	}
	schema := "mars_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close(ctx)
		t.Fatalf("创建隔离 schema: %v", err)
	}
	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("清理隔离 schema: %v", err)
		}
		admin.Close(cleanupCtx)
	})
	parsed, err := url.Parse(connectionURL)
	if err != nil {
		t.Fatal("解析测试数据库 URL 失败")
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	isolatedURL := parsed.String()
	if err := db.Migrate(ctx, isolatedURL, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatalf("迁移隔离 schema: %v", err)
	}
	pool, err = db.Open(ctx, isolatedURL)
	if err != nil {
		t.Fatal("连接隔离 schema 失败")
	}
	return pool
}
