package db

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // 注册 database/sql 驱动，供 goose 使用
	"github.com/pressly/goose/v3"

	"github.com/joelabx/mars/services/api/migrations"
)

// Open 建立连接池并做一次健康检查，失败即返回，避免“起来了但用不了”。
func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("解析 POSTGRES_URL: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MinConns = 1
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 30 * time.Minute
	cfg.ConnConfig.ConnectTimeout = 10 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("创建连接池: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("连接数据库: %w", err)
	}
	return pool, nil
}

// Migrate 用内嵌的 SQL 文件做迁移，二进制自带 schema，不需要额外交付文件。
// 使用独立的 goose.Provider 避免修改包级全局状态，支持并发隔离测试。
func Migrate(ctx context.Context, databaseURL string, log *slog.Logger) error {
	sqlDB, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("打开迁移连接: %w", err)
	}
	defer sqlDB.Close()

	provider, err := goose.NewProvider(
		goose.DialectPostgres,
		sqlDB,
		migrations.FS,
		goose.WithLogger(gooseLogger{log: log}),
	)
	if err != nil {
		return fmt.Errorf("初始化迁移器: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("执行迁移: %w", err)
	}
	return nil
}

type gooseLogger struct{ log *slog.Logger }

func (g gooseLogger) Fatalf(format string, v ...any) { g.log.Error(fmt.Sprintf(format, v...)) }
func (g gooseLogger) Printf(format string, v ...any) { g.log.Info(fmt.Sprintf(format, v...)) }

var identRe = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// CreateDatabase 用 POSTGRES_URL 里的库名建库；已存在则直接返回。
// 建库必须连到维护库 postgres，因为目标库此时还不存在。
func CreateDatabase(ctx context.Context, databaseURL string, log *slog.Logger) (string, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return "", fmt.Errorf("解析 POSTGRES_URL: %w", err)
	}
	name := cfg.Database
	if !identRe.MatchString(name) {
		return "", fmt.Errorf("库名 %q 只允许小写字母/数字/下划线，且以字母或下划线开头", name)
	}

	admin := cfg.Copy()
	admin.Database = "postgres"
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return "", fmt.Errorf("连接维护库 postgres: %w", err)
	}
	defer conn.Close(ctx)

	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return "", fmt.Errorf("查询库是否存在: %w", err)
	}
	if exists {
		log.Info("数据库已存在，跳过创建", "database", name)
		return name, nil
	}

	stmt := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize() + " TEMPLATE template0 ENCODING 'UTF8'"
	if _, err := conn.Exec(ctx, stmt); err != nil {
		return "", fmt.Errorf("创建数据库 %s: %w", name, err)
	}
	log.Info("数据库已创建", "database", name)
	return name, nil
}
