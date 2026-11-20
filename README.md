# Mars

个人站点。前端 Nuxt 4 + TypeScript，后端 Go，数据库 PostgreSQL。

功能按“纵向切片”逐条添加；当前只有一条：**登录（不含注册）**。

## 目录

```
apps/web/                 Nuxt 4 前端（SSR + 同源反代）
services/api/             Go 后端
  cmd/api/                唯一入口：serve / migrate / db-create / user-create / user-passwd / user-delete
  internal/platform/      与功能无关的能力（config/logger/db/httpx/errs/authn/ratelimit）
  internal/modules/<cap>/ 按能力垂直切分：每条切片自带 handler/service/repo/routes
  internal/app/           唯一组装点
  migrations/             内嵌进二进制的 SQL 迁移
docs/adr/                 架构决策记录
```

## 本地开发

前置：Go 1.25+、Node 20+、pnpm 11、一个可连接的 PostgreSQL。

```bash
cp .env.example .env.local        # 填 POSTGRES_URL；该文件已被 git 忽略
go run ./services/api/cmd/api db-create    # 按 URL 里的库名建库（幂等）
go run ./services/api/cmd/api migrate
go run ./services/api/cmd/api user-create --email you@example.com
go run ./services/api/cmd/api serve        # :8080

pnpm install
pnpm dev:web                               # :3000，/api/** 反代到 :8080
```

国内网络建议先配一次 Go 代理：`go env -w GOPROXY=https://goproxy.cn,direct`。

## 账号管理

没有注册端点，账号只能通过 CLI 创建：

| 命令 | 用途 |
|---|---|
| `api user-create --email x --name y` | 交互式输入密码（不回显），至少 12 位 |
| `api user-passwd --email x` | 重置密码（不会踢掉现有会话） |
| `api user-delete --email x --yes` | 删除账号并级联删除会话 |

## 接口

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/auth/login` | `{email,password}` → 200 `{user}` + `Set-Cookie`；失败 401，限流 429 |
| POST | `/api/auth/logout` | 204，删除数据库会话并清 cookie |
| GET | `/api/auth/me` | 200 `{user}` / 401 |
| GET | `/healthz` | 进程存活 |
| GET | `/readyz` | 包含数据库连通性 |

错误统一为 `{"error":{"code","message"},"requestId"}`，前端只应依赖 `code`。

## 架构约定

1. **只有 Go 碰数据库**，前端永远走 HTTP。
2. **模块化单体**：`app → modules → platform`，platform 不 import modules；禁止跨模块 JOIN。
3. **一个模块一个组装点**：路由、依赖、中间件顺序只在 `internal/app/app.go` 里接线。
4. **单实现不写 interface**，等真需要替换时再加。
5. **迁移只进不退**：schema 变更只通过 `migrations/*.sql`，上线前单独跑 `migrate`。
6. **同源**：浏览器只和 Nuxt 通信，`/api/**` 由 Nitro 反代，因此不需要 CORS，也不需要 CSRF token。


## 鉴权设计要点

- 会话是**数据库里的随机 token**（只存 SHA-256），不是 JWT；登出立即失效。
- Cookie：`HttpOnly` + `SameSite=Lax` + `Path=/`；生产环境启用 `Secure` 和 `__Host-` 前缀。
- 7 天滑动过期 + 30 天绝对上限，剩余不足一半才写库续期。
- Argon2id（64 MiB / 2 轮），参数随哈希存，登录时按需 rehash。
- 账号不存在时也跑一次假校验，避免用响应时间枚举邮箱。
- 登录限流：IP 10 次/5 分钟、账号 5 次/15 分钟（内存实现，单实例够用）。

## 验证

```powershell
# 后端：起服务 → 建临时账号 → 17 项断言 → 清理
.\scripts\smoke.ps1

# 单元测试
go test ./...
```

## 版本与发布

版本号以 git tag `vX.Y.Z` 为唯一真相源，版本语义按 MAJOR/MINOR/PATCH 对应“公开 URL 与 `/api` 契约变化 / 新增能力 / 修复”，细则和分支流程见 [docs/git工作流说明.md](docs/git工作流说明.md)。

构建时注入版本，使其在运行时可见：

```bash
go build -ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=v0.1.0" -o bin/api ./services/api/cmd/api
./bin/api version             # v0.1.0
curl localhost:8080/healthz   # {"status":"ok","version":"v0.1.0"}
```

未注入时显示 `dev`。前端版本在 `apps/web/package.json` 的 `version` 字段，发布时与 tag 一起改。

## 已知限制

- **Node 工具链需要在普通终端里跑。** pnpm 安装依赖要用符号链接/junction，Nuxt 的 dev 与 build 会派生 esbuild、Nitro worker 等子进程；在受限沙箱里这些会报 `EPERM` 或 junction 指向被改写。Go 后端不受影响。
- `.npmrc` 里已配置国内镜像与 `node-linker=hoisted`（Windows 下更稳）。若 `pnpm install` 出问题，可在 `apps/web` 里退化为 `npm install --ignore-scripts`，再手动跑一次 `node node_modules/nuxt/bin/nuxt.mjs prepare`。
- 前端目前只验证到“客户端与服务端 bundle 均编译通过”，SSR 首屏与反代的运行时行为需要在普通终端里起 `pnpm dev:web` 复核。

## 下一步

1. 在普通终端跑通 `/login` → 登录 → 首页 SSR。
2. 自动化：把冒烟脚本里的断言迁到 Go 集成测试 + Playwright。
3. 第二个能力仍然照“复制一条切片”的方式加：迁移 + repo/service/handler/routes + 组装点注册。
