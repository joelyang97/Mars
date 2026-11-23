# Mars

个人站点。前端 Nuxt 4 + TypeScript，后端 Go，数据库 PostgreSQL。

功能按“纵向切片”逐条添加；当前有四条：**登录（不含注册）**、**日历**、**RSS 订阅**、**世界时钟**。

## 目录

```
apps/web/                 Nuxt 4 前端（SSR + 同源反代）
services/api/             Go 后端
  cmd/api/                唯一入口：serve / migrate / db-create / user-create / user-passwd / user-delete / version
  internal/app/           唯一组装点
  internal/modules/<cap>/ 按能力垂直切分：每条切片自带 handler/service/repo/routes（现有 auth、calendar、rss、worldclock）
  internal/               平台能力以顶层平级包存在：config / logger / db / httpx / errs / authn / ratelimit / buildinfo
  migrations/             内嵌进二进制的 SQL 迁移
docs/adr/                 架构决策记录
```

平台能力刻意保持扁平（不建 `internal/platform/` 聚合目录），理由见 ADR 0001。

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

后端另外可调 `RSS_POLL_INTERVAL`（默认 `30m`，`0` 关闭轮询）与 `RSS_FETCH_TIMEOUT`（默认 `8s`），完整清单见 `.env.example`。

前端反代目标 `API_ORIGIN` 默认 `http://127.0.0.1:8080`。两种覆盖方式不同：`process.env.API_ORIGIN` **只在构建期求值**，构建完成就固定了；运行期覆盖必须用 Nuxt 的惯例名 **`NUXT_API_ORIGIN`**（容器/进程环境变量）。

## 账号管理

没有注册端点，账号只能通过 CLI 创建：

| 命令 | 用途 |
|---|---|
| `api user-create --email x --name y` | 交互式输入密码（不回显），至少 12 位 |
| `api user-passwd --email x` | 重置密码；**默认吊销该账号全部会话**（改密即强制下线），加 `--keep-sessions` 保留 |
| `api user-delete --email x --yes` | 删除账号并级联删除会话 |

## 接口

| 模块 | 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|---|
| auth | POST | `/api/auth/login` | 公开 | `{email,password}` → 200 `{user}` + `Set-Cookie`；失败 401，限流 429 |
| auth | POST | `/api/auth/logout` | requireUser | 204，删除数据库会话并清 cookie |
| auth | GET | `/api/auth/me` | requireUser | 200 `{user}` / 401 |
| calendar | GET | `/api/calendar/month` | requireUser | 当前用户某月的日历事件 |
| calendar | POST | `/api/calendar/events` | requireUser | 新建日历事件 |
| calendar | DELETE | `/api/calendar/events/{id}` | requireUser | 删除日历事件 |
| rss | GET | `/api/rss/feeds` | requireUser | 列出订阅源 |
| rss | POST | `/api/rss/feeds` | requireOwner | 新建订阅源；数量上限 200，超限 409 |
| rss | DELETE | `/api/rss/feeds/{id}` | requireOwner | 删除订阅源 |
| rss | POST | `/api/rss/feeds/{id}/refresh` | requireOwner | 刷新单个订阅源 |
| rss | POST | `/api/rss/refresh` | requireOwner | 全量刷新（同步，单轮并发抓取上限 8） |
| rss | GET | `/api/rss/items` | requireUser | 列出条目，支持 `limit` 与 `feedId` |
| worldclock | GET | `/api/world-clock/zones` | requireUser | 列出当前用户选择的时区 |
| worldclock | POST | `/api/world-clock/zones` | requireUser | 添加 IANA 时区；重复或超过 12 个返回 409 |
| worldclock | DELETE | `/api/world-clock/zones/{id}` | requireUser | 移除当前用户的一个时区 |
| 运维 | GET | `/healthz` | 公开 | 进程存活，返回 `{status, version}` |
| 运维 | GET | `/readyz` | 公开 | 包含数据库连通性 |

**auth / calendar / rss / worldclock 四个模块的端点全部要求登录，唯一例外是登录本身**；RSS 的写端点额外要求 `owner`，`editor` 只能读取。`/healthz`、`/readyz` 是运维探针。

错误统一为 `{"error":{"code","message"},"requestId"}`（`requestId` 字段恒在，缺失时为空串），前端只应依赖 `code`。

## 架构约定

1. **只有 Go 碰数据库**，前端永远走 HTTP。
2. **模块化单体**：`app → modules → 顶层平台包`，平台包不 import modules；禁止跨模块查询（跨模块外键允许）。
3. **一个模块一个组装点**：路由、依赖、中间件顺序只在 `internal/app/app.go` 里接线。中间件顺序固定为 `RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux`。
4. **单实现不写 interface**，等真需要替换时再加。
5. **迁移只进不退**：schema 变更只通过 `migrations/*.sql`，上线前单独跑 `migrate`。
6. **同源**：浏览器只和 Nuxt 通信，`/api/**` 由 Nitro 反代（`apps/web/server/routes/api/[...path].js`，单次反代超时 300s），因此不需要 CORS，也不需要 CSRF token。反代同时转发原始 Host，并在缺少 `X-Forwarded-For` 时补客户端 socket 地址。

## 鉴权设计要点

- 会话是**数据库里的随机 token**（只存 SHA-256），不是 JWT；登出立即失效。
- Cookie：`HttpOnly` + `SameSite=Lax` + `Path=/`；生产环境启用 `Secure` 和 `__Host-` 前缀。装配时会拦截两种自毁配置：`__Host-` 前缀却 `COOKIE_SECURE=false`、`APP_ENV=prod` 显式关掉 Secure。
- 7 天滑动过期 + 30 天绝对上限，剩余不足一半才写库续期；续期时数据库与浏览器 Cookie 一起延长。
- Argon2id（64 MiB / 2 轮），参数随哈希存，登录时按需 rehash。
- 账号不存在时也跑一次假校验，避免用响应时间枚举邮箱。
- 登录限流：IP 10 次/5 分钟、账号 5 次/15 分钟（内存实现，单实例够用）。**判定顺序是账号维度在前、IP 维度在后**：账号维度只惩罚失败尝试，成功登录会立即回退该账号配额；IP 维度仍对全部尝试计数，用来挡住并发 Argon2 消耗。反复打同一个已超限账号的请求不再消耗 IP 配额。
- 改密默认吊销该账号全部会话（`--keep-sessions` 可保留）。

## 验证

```powershell
# 后端：起服务 → 建临时账号 → 18 项断言 → 清理
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\smoke.ps1

# 单元测试
go test ./...
```

## 版本与发布

版本号以 git tag `vX.Y.Z` 为唯一真相源，版本语义按 MAJOR/MINOR/PATCH 对应“公开 URL 与 `/api` 契约变化 / 新增能力 / 修复”，细则和分支流程见 [docs/git工作流说明.md](docs/git工作流说明.md)。

构建时注入版本，使其在运行时可见：

```bash
go build -ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=v0.2.0" -o bin/api ./services/api/cmd/api
./bin/api version             # v0.2.0
curl localhost:8080/healthz   # {"status":"ok","version":"v0.2.0"}
```

未注入时显示 `dev`。前端版本在 `apps/web/package.json` 的 `version` 字段，发布时与 tag 一起改。

## 已知限制

- **Node 工具链需要在普通终端里跑。** pnpm 安装依赖要用符号链接/junction，Nuxt 的 dev 与 build 会派生 esbuild、Nitro worker 等子进程；在受限沙箱里这些会报 `EPERM` 或 junction 指向被改写。Go 后端不受影响。
- `.npmrc` 里已配置国内镜像与 `node-linker=hoisted`（Windows 下更稳）。若 `pnpm install` 出问题，可在 `apps/web` 里退化为 `npm install --ignore-scripts`，再手动跑一次 `node node_modules/nuxt/bin/nuxt.mjs prepare`。
- RSS 抓取的出站地址一律拦截回环、内网、链路本地与组播地址（SSRF 防护），重定向上限 3 跳；因此**无法订阅只在内网可达的源**。
- `rss_items` 每个源只保留最近 50 条，且没有按时间的保留期——条目会随抓取被裁剪。
- `POST /api/rss/refresh` 是同步接口。默认 200 个源、并发 8、单源超时 8 秒，最坏约 200 秒；Go 侧为该端点放宽写超时到 4 分钟，反代侧给了 300s 硬上限。

## 下一步

1. 维护：前端在普通终端跑通 `/login` → 登录 → 首页 SSR，确认无闪烁。
2. 自动化：把冒烟脚本里的断言迁到 Go 集成测试 + Playwright。
3. 下一个能力仍照“复制一条切片”的方式加：迁移 + repo/service/handler/routes + 组装点注册 + 前端页面。
4. 发版：`v0.2.0` 已发布；下一次从 `dev` 拉出 `release/x.y.z`，按既定流程合并并打 tag。
