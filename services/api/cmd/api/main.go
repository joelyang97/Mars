// Command api 是 Mars 的唯一后端入口。
//
//	api serve       启动 HTTP 服务
//	api migrate     执行数据库迁移（内嵌在二进制里）
//	api db-create   按 POSTGRES_URL 里的库名建库（库不存在时先跑这个）
//	api user-create 创建账号，密码从终端或 stdin 读
//	api user-passwd 重置账号密码
//	api user-delete 删除账号及其会话
//	api version     打印构建版本号
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/joho/godotenv"
	"golang.org/x/term"

	"github.com/joelabx/mars/services/api/internal/app"
	"github.com/joelabx/mars/services/api/internal/authn"
	"github.com/joelabx/mars/services/api/internal/buildinfo"
	"github.com/joelabx/mars/services/api/internal/config"
	"github.com/joelabx/mars/services/api/internal/db"
	"github.com/joelabx/mars/services/api/internal/logger"
	"github.com/joelabx/mars/services/api/internal/modules/auth"
)

const minPasswordLen = 12

func main() {
	// 开发期从仓库根目录读；已存在的环境变量不会被覆盖，所以线上不受影响
	_ = godotenv.Load(".env.local", ".env")

	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "serve":
		err = runServe()
	case "migrate":
		err = runMigrate()
	case "db-create":
		err = runDBCreate()
	case "user-create":
		err = runUserCreate(os.Args[2:])
	case "user-passwd":
		err = runUserPasswd(os.Args[2:])
	case "user-delete":
		err = runUserDelete(os.Args[2:])
	case "version":
		fmt.Println(buildinfo.Version)
		return
	case "help", "-h", "--help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "未知子命令 %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Mars API

用法: api <command> [flags]

  serve         启动 HTTP 服务
  migrate       执行数据库迁移
  db-create     按 POSTGRES_URL 的库名建库（幂等）
  user-create   创建账号
  user-passwd   重置账号密码
  user-delete   删除账号（级联删除其会话）
  version       打印构建版本号
`)
}

func runServe() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := loggerFor(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	appHandler := app.New(cfg, pool, log)
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           appHandler.Handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	// 轮询与清理任务挂在同一个 ctx 上；退出时等它们全部返回后再关闭连接池。
	waitBackground := appHandler.StartBackground(ctx)

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "env", cfg.Env, "cookie", cfg.CookieName, "version", buildinfo.Version)
		errCh <- srv.ListenAndServe()
	}()

	var serveErr error
	select {
	case err := <-errCh:
		stop()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			serveErr = err
		}
	}
	waitBackground()
	return serveErr
}

func runMigrate() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := loggerFor(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := db.Migrate(ctx, cfg.DatabaseURL, log); err != nil {
		return err
	}
	log.Info("migrations applied")
	return nil
}

func runDBCreate() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := loggerFor(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name, err := db.CreateDatabase(ctx, cfg.DatabaseURL, log)
	if err != nil {
		return err
	}
	fmt.Printf("目标库: %s\n下一步: go run ./services/api/cmd/api migrate\n", name)
	return nil
}

func runUserCreate(args []string) error {
	fs := flag.NewFlagSet("user-create", flag.ExitOnError)
	email := fs.String("email", "", "登录邮箱")
	name := fs.String("name", "", "显示名（可选）")
	role := fs.String("role", "owner", "角色: owner 或 editor")
	passwordStdin := fs.Bool("password-stdin", false, "从 stdin 读取密码，用于自动化")
	if err := fs.Parse(args); err != nil {
		return err
	}
	trimmedEmail := strings.TrimSpace(*email)
	if err := validateUserFlags(trimmedEmail, *role); err != nil {
		return err
	}

	password, err := readNewPassword(*passwordStdin)
	if err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := loggerFor(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	hash, err := authn.HashPassword(password)
	if err != nil {
		return fmt.Errorf("计算密码哈希: %w", err)
	}
	repo := auth.NewRepo(pool)
	id := uuid.NewString()
	if err := repo.CreateUser(ctx, id, trimmedEmail, hash, strings.TrimSpace(*name), *role); err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("邮箱 %s 已存在", trimmedEmail)
		}
		return err
	}
	log.Info("user created", "user_id", id, "email", trimmedEmail, "role", *role)
	fmt.Printf("已创建账号: %s (id=%s)\n", trimmedEmail, id)
	return nil
}

func runUserPasswd(args []string) error {
	fs := flag.NewFlagSet("user-passwd", flag.ExitOnError)
	email := fs.String("email", "", "要重置密码的邮箱")
	passwordStdin := fs.Bool("password-stdin", false, "从 stdin 读取密码，用于自动化")
	keepSessions := fs.Bool("keep-sessions", false, "保留该账号的现有会话（默认改密即强制下线）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	trimmedEmail := strings.TrimSpace(*email)
	if err := validateEmail(trimmedEmail); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := loggerFor(cfg)
	lookupCtx, lookupCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer lookupCancel()

	pool, err := db.Open(lookupCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	repo := auth.NewRepo(pool)
	user, err := repo.UserByEmail(lookupCtx, trimmedEmail)
	if errors.Is(err, auth.ErrNotFound) {
		return fmt.Errorf("邮箱 %s 不存在", trimmedEmail)
	}
	if err != nil {
		return err
	}

	password, err := readNewPassword(*passwordStdin)
	if err != nil {
		return err
	}
	hash, err := authn.HashPassword(password)
	if err != nil {
		return fmt.Errorf("计算密码哈希: %w", err)
	}
	updateCtx, updateCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer updateCancel()
	revoked, err := repo.ChangePassword(updateCtx, user.ID, hash, *keepSessions)
	if err != nil {
		return err
	}
	log.Info("password updated", "user_id", user.ID)

	// 改密默认吊销全部会话：密码重置的常见动机就是账号已被接管，
	// 留着旧 token 等于让接管者继续用。「仍然有效」的提示文案与这个默认相反，别再改回去。
	if *keepSessions {
		fmt.Println("密码已更新；按 --keep-sessions 保留了现有会话。")
		return nil
	}
	log.Info("sessions revoked after password change", "user_id", user.ID, "revoked", revoked)
	fmt.Printf("密码已更新；已强制下线该账号的 %d 个会话。需要保留时用 --keep-sessions。\n", revoked)
	return nil
}

func runUserDelete(args []string) error {
	fs := flag.NewFlagSet("user-delete", flag.ExitOnError)
	email := fs.String("email", "", "要删除的邮箱")
	confirm := fs.Bool("yes", false, "确认删除（必填）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	trimmedEmail := strings.TrimSpace(*email)
	if trimmedEmail == "" {
		return errors.New("--email 必填")
	}
	if !*confirm {
		return errors.New("删除不可恢复，请加 --yes 确认")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := loggerFor(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	repo := auth.NewRepo(pool)
	user, err := repo.UserByEmail(ctx, trimmedEmail)
	if errors.Is(err, auth.ErrNotFound) {
		return fmt.Errorf("邮箱 %s 不存在", trimmedEmail)
	}
	if err != nil {
		return err
	}
	if err := repo.DeleteUser(ctx, user.ID); err != nil {
		return err
	}
	log.Info("user deleted", "user_id", user.ID, "email", trimmedEmail)
	fmt.Printf("已删除账号 %s 及其全部会话\n", trimmedEmail)
	return nil
}

func validateUserFlags(email, role string) error {
	if err := validateEmail(email); err != nil {
		return err
	}
	if role != "owner" && role != "editor" {
		return fmt.Errorf("--role 只能是 owner 或 editor，收到 %q", role)
	}
	return nil
}

func validateEmail(email string) error {
	if email == "" {
		return errors.New("--email 必填")
	}
	if len(strings.ToLower(email)) > auth.MaxEmailBytes || len(email) > auth.MaxEmailBytes {
		return fmt.Errorf("邮箱不能超过 %d 字节", auth.MaxEmailBytes)
	}
	if strings.ContainsAny(email, " \t\r\n\x00") || !strings.Contains(email, "@") || strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@") {
		return errors.New("邮箱格式不合法")
	}
	return nil
}

func readNewPassword(fromStdin bool) (string, error) {
	if fromStdin || !term.IsTerminal(int(os.Stdin.Fd())) {
		return readPasswordInput(os.Stdin, fromStdin)
	}
	return confirmPassword(readTerminalPassword)
}

func readPasswordInput(input io.Reader, fromStdin bool) (string, error) {
	if fromStdin {
		const maxInput = auth.MaxPasswordBytes + len("\r\n")
		b, err := io.ReadAll(io.LimitReader(input, int64(maxInput+1)))
		if err != nil {
			return "", err
		}
		if len(b) > maxInput {
			return "", passwordTooLong()
		}
		return checkPassword(strings.TrimRight(string(b), "\r\n"))
	}

	reader := bufio.NewReaderSize(input, auth.MaxPasswordBytes+len("\r\n"))
	return confirmPassword(func(_ string) (string, error) {
		line, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return "", passwordTooLong()
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(string(line), "\r\n"), nil
	})
}

func confirmPassword(read func(string) (string, error)) (string, error) {
	pw, err := read("密码: ")
	if err != nil {
		return "", err
	}
	if _, err := checkPassword(pw); err != nil {
		return "", err
	}
	again, err := read("再输一次: ")
	if err != nil {
		return "", err
	}
	if pw != again {
		return "", errors.New("两次输入不一致")
	}
	return pw, nil
}

func passwordTooLong() error {
	return fmt.Errorf("密码不能超过 %d 字节", auth.MaxPasswordBytes)
}

func checkPassword(pw string) (string, error) {
	if len(pw) > auth.MaxPasswordBytes {
		return "", passwordTooLong()
	}
	if utf8.RuneCountInString(pw) < minPasswordLen {
		return "", fmt.Errorf("密码至少 %d 个字符", minPasswordLen)
	}
	return pw, nil
}

func readTerminalPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return string(b), err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

func loggerFor(cfg config.Config) *slog.Logger {
	return logger.New(cfg.LogLevel, cfg.Env)
}
