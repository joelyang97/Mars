# AGENTS.md

给在本仓库工作的 AI 代理的操作说明。**先读这一页，再读代码。**

## 1. 项目定位与硬性事实

个人站点，功能按“纵向切片”逐条演进。

- **技术栈**：前端 Nuxt 4 + TypeScript（`apps/web`）；后端 Go 1.25.1（`services/api`，唯一数据入口）；数据库 PostgreSQL（本地连接串在 `.env.local` 的 `POSTGRES_URL`）。
- **Go module**：`github.com/joelabx/mars`，`go.mod` 在**仓库根目录**，不在 `services/api`。
- **后端唯一入口**：`services/api/cmd/api`（`serve` / `migrate` / `db-create` / `user-create` / `user-passwd` / `user-delete` / `version`）。
- **无注册端点**：账号只能由 CLI 创建，不要顺手添加注册接口。
- **版本号**：唯一真相源为 git tag `vX.Y.Z`；构建时通过 `-ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=vX.Y.Z"` 注入，未注入时为 `dev`。
- **凭据与日志红线**：`.env.local` 已被忽略，仅 `*.example` 为模板。**绝不把凭据写进代码、提交或日志**；日志绝不记录密码、token 或 Cookie 值（`scripts/smoke.ps1` 会断言）。

## 2. 常用命令、验证矩阵与环境限制

| 场景 | 命令 | 说明 |
| --- | --- | --- |
| 后端编译/单测/检查 | `go build ./... && go test ./... && go vet ./...` | 改 Go 后必跑 |
| 启动后端 / 迁移 | `go run ./services/api/cmd/api migrate` / `serve` | 监听 `:8080` |
| 本地联动启动前后端 | `pnpm dev`（或 `scripts/dev.ps1`） | 同时启动 Go API（`:8080`）与 Nuxt Web（`:3000`），支持 `-ApiPort` / `-WebPort` / `-Migrate` / `-DisableRssPoll` |
| 数据库回归测试 | `go test -count=1 ./services/api/internal/modules/auth ./services/api/internal/modules/calendar ./services/api/internal/modules/rss ./services/api/internal/modules/worldclock ./services/api/internal/modules/ledger` | 需先设置 `MARS_TEST_POSTGRES_URL`；自动建随机 `mars_test_*` schema 并清理 |
| 前端开发 / 构建 | `pnpm install` / `pnpm dev:web` / `pnpm build:web` | `:3000`，`/api/**` 反代到 `:8080` |
| Web 单测 / SSR 回归 | `pnpm test:web` / `pnpm --filter @mars/web test:ssr` | 覆盖代理头、64 KiB 限制、超时与断连、记账导入与金额处理，以及 SSR Cookie 续期 |
| Web 类型检查 | `pnpm --filter @mars/web typecheck` | CI 与前端构建均执行 Nuxt / Vue 严格类型检查 |
| 端到端冒烟（18 项） | `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\smoke.ps1` | 唯一临时账号、关 RSS 轮询、真实 Nitro；可用 `SMOKE_PORT` / `SMOKE_WEB_PORT` 覆盖端口 |

**PowerShell 与编码**：本机默认策略为 `RemoteSigned`，运行 `.ps1` 必须显式带 `-ExecutionPolicy Bypass`。脚本兼容 Windows PowerShell 5.1 与 pwsh 7，修改 `.ps1` 须保持 **UTF-8 BOM + LF**（5.1 无 BOM 会按 ANSI 误解析中文注释）。

**已知环境限制（别浪费时间重试）**：

- **Node/pnpm 在 DSH 沙箱内无法运行**：junction 与子进程 spawn（esbuild、Nitro worker）均会报 `EPERM`，前端命令请在普通终端或 CI 执行；Go 不受影响。
- Windows 下 `pnpm install` 若仍遇 junction 改写问题（`.npmrc` 已设 `node-linker=hoisted`），退化为：`cd apps/web && npm install --ignore-scripts && node node_modules/nuxt/bin/nuxt.mjs prepare`。
- Go 依赖钉在兼容 1.25 的版本（`goose v3.27.0`、`pgx v5.8.0`、`x/term v0.42.0`、`x/crypto v0.48.0`），升级必须验证 `$env:GOTOOLCHAIN = 'local'` 下可编译。
- 沙箱内 Go 缓存（`GOCACHE` / `GOMODCACHE` / `GOPATH`）指向 `.cache/`；国内网络可设 `go env -w GOPROXY=https://goproxy.cn,direct`。

## 3. 架构红线

1. **单向依赖与扁平平台包**：`internal/app → internal/modules/* → 顶层平台包`（`config` / `logger` / `db` / `httpx` / `errs` / `authn` / `ratelimit` / `buildinfo`，以及仅用于测试的 `testdb`）；平台包永不 import `modules`，**不设 `internal/platform/` 聚合目录**。
2. **接口归属与克制**：平台层定义接口、模块实现接口（如 `authn.Authenticator`）；单实现不写 interface。不引入事件总线、消息队列、微服务、k8s、通用 CRUD 引擎。
3. **模块表隔离**：模块拥有自己的表，禁止跨模块 SQL/JOIN（跨模块外键允许）；跨模块数据需求通过调用对方 service 或维护本模块 read model 解决。
4. **唯一组装点**：`services/api/internal/app/app.go` 负责全部路由、依赖注入、后台任务与中间件接线，模块不 init 全局状态。中间件顺序固定为：`RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux`。
5. **同源与唯一数据入口**：前端不碰库，浏览器仅与 Nuxt 同源通信，`/api/**` 由 `apps/web/server/routes/api/[...path].js`（实现见 `server/utils/apiProxy.js`）反代至 Go。
6. **鉴权基线**：公开读与写接口安全模型分离，禁止用 GET 做写操作。业务模块端点默认要求登录，写权限按模块收紧（如 RSS 写端点仅限 `owner`）；仅登录端点与 `/healthz`、`/readyz` 公开。

## 4. 标准变更剧本

### 新增一个切片（按顺序执行，不跳步）

1. 按 [Git 工作流](docs/git工作流说明.md) 从 `dev` 拉出 `feature/<name>` 分支。
2. 新增迁移 `services/api/migrations/000N_<name>.sql`（`-- +goose Up` / `-- +goose Down`）。
3. 新增模块 `services/api/internal/modules/<cap>/{repo,service,handler,routes}.go`：
   - `repo.go`：仅放本模块 SQL，返回领域结构体，`pgx.ErrNoRows` 归一为模块内 `ErrNotFound`。
   - `service.go`：放业务规则与错误语义（`errs.New` 带 HTTP 状态）。
   - `handler.go`：仅做解码/调用/编码，出口仅为 `httpx.WriteJSON` / `httpx.WriteError`。
   - `routes.go`：仅登记路由，中间件由组装层注入。
4. 在 `services/api/internal/app/app.go` 注册依赖与路由。
5. 新增前端页面 `apps/web/app/pages/<cap>.vue`（按需加 `app/composables/use<Cap>.ts`）。
6. 运行对应验证命令；涉及架构变更须补 ADR（改依赖方向、引入新中间件/存储、新增跨模块调用方式、更换会话/鉴权模型、引入 OpenAPI codegen）。

### 数据库与 API 契约

- **数据库**：只通过迁移改 schema（禁止手改线上库与 auto-migrate，已提交迁移只增不改）；命名 `snake_case`、时间列一律 `timestamptz`、主键 UUID 由 Go 生成（`uuid.NewString()`，不用 `gen_random_uuid()`）、大小写不敏感唯一性用函数索引（不用 `citext`）、加列须带默认值或 `NOT NULL DEFAULT`。
- **API**：JSON 字段 `camelCase`；写请求走 `httpx.DecodeJSON`（64 KiB 上限、禁未知字段、要求 `Content-Type: application/json`）；目前无 OpenAPI codegen，契约以 handler 与前端类型为准。
- **统一错误体**：`{"error":{"code":"...","message":"..."},"requestId":"..."}`——`requestId` 恒在（缺失为空串），**`code` 是稳定契约，前端只依赖 `code`**。
- **状态码语义**：`400` 参数错误、`401` 未认证/凭据错、`403` 跨站/无权、`409` 业务冲突、`413` 超 64 KiB（`validation_failed`）、`415` 非 JSON（`validation_failed`）、`429` 限流、`500` 内部错误、`204` 无 body。

## 5. 编码与安全不变量

### 安全不变量（细则与设计理由见 ADR 0001 / 0002）

- **会话与 Cookie**：数据库仅存 token 的 SHA-256（`sessions.token_hash`）；Cookie 为 `HttpOnly` + `SameSite=Lax` + `Path=/`，生产强制 `Secure` 与 `__Host-` 前缀并由 `config.Load()` 启动校验；仅在剩余时间不足滑动窗口的一半、且过期时间实际延长时续发 `Set-Cookie`。绝对过期时间是续期上限。
- **代理与跨站**：Go `TRUSTED_PROXIES` 与 Nuxt `NUXT_TRUSTED_PROXIES` 分别只采信各自直接对端；`httpx.SameOriginOnly` 按协议、主机、有效端口比较完整来源。改动代理或同源逻辑须核对 `middleware_test.go` 与 `apps/web/tests/api-proxy.test.mjs`。
- **密码与改密**：Argon2id 参数随 PHC 字符串存储，改参数必须保留 `VerifyPassword` 的 rehash 路径；账号不存在须执行 `authn.VerifyDummy` 且返回统一失败文案；改密默认同事务吊销全部会话（`--keep-sessions` 除外），与登录签发/rehash 通过用户行锁协调。
- **登录限流**：判定顺序固定为**账号维度在前、IP 维度在后**，账号采用 `ratelimit.Reserve` 预约与幂等退还；保持 `Allow(key) (bool, time.Duration)` 签名以便多实例替换。
- **出站抓取（SSRF 防护）**：只允许公网地址（拦截回环、内网、链路本地、组播、未指定及保留网段），重定向最多 3 跳且逐跳复验，业务层不得绕过。

### 代码风格

- **Go**：`gofmt` 干净；错误使用 `fmt.Errorf("做什么: %w", err)` 包装；handler 仅 `httpx.WriteJSON` / `httpx.WriteError` 双出口；测试用表驱动，纯逻辑必须有不依赖数据库的测试。
- **TypeScript / Vue**：`typescript.strict` 开启，禁 `any`；SSR 取数必须走 `useRequestFetch()` / `useAuthorizedFetch()`（经 `useSessionFetch` 的 `onResponse` 转发续期 Cookie，勿用普通 `$fetch`，勿假定 `useRequestFetch` 有 `.raw`）；跨页状态用 `useState`，不引 Pinia；页面用 `<script setup lang="ts">`，`definePageMeta` 置顶层；回跳仅允许 `p.startsWith('/') && !p.startsWith('//')`；401 统一由 `useAuth` / `useAuthorizedFetch` 清状态跳 `/login`，5xx 与网络错误原样抛出。

## 6. 按需阅读索引

| 当前任务 | 先读文档 |
| --- | --- |
| 了解功能现状、完整接口表、本地初始化 | [README.md](README.md) |
| 改动模块边界、平台包、单实例假设、出站抓取 | [docs/adr/0001-modular-monolith.md](docs/adr/0001-modular-monolith.md) |
| 改动代理头、64 KiB/300s 边界、SSR Cookie、改密锁行、限流或并发上限 | [docs/adr/0002-proxy-and-session-boundaries.md](docs/adr/0002-proxy-and-session-boundaries.md) |
| 分支操作、提交格式、版本递增、写 CHANGELOG | [docs/git工作流说明.md](docs/git工作流说明.md) |
| 改动镜像发布、生产部署、HTTPS 代理或回滚 | [docs/container-publishing.md](docs/container-publishing.md) |

## 7. 完成定义与提交规范

声称“完成”前必须满足：

1. Go 改动：`go build ./...`、`go test ./...`、`go vet ./...` 全通过。
2. 鉴权 / 会话 / 中间件改动：`scripts/smoke.ps1` 18/18 通过；涉及改密原子性、RSS 幂等或数量上限时，另跑 `MARS_TEST_POSTGRES_URL` 对应模块测试。
3. 反代 / 前端改动：`pnpm --filter @mars/web typecheck`、`pnpm test:web`、`pnpm --filter @mars/web test:ssr` 通过，并在**普通终端**跑通 `pnpm dev:web` 确认 `/login` → 登录 → 首页 SSR 无闪烁。
4. 容器部署改动：校验改动的 Bash 脚本语法，并按[容器发布文档](docs/container-publishing.md)执行适用的容器验收。
5. 仓库卫生：`git status` 确认无 `.env*`、`.cache/`、`node_modules/` 等不应提交的文件。
6. 分支与发布：`dev` 受 Ruleset `protect-dev` 保护（Bypass list 留空，禁止直推），日常改动落在 `feature/*`，经 PR（Merge commit）通过 `Go checks` / `Web checks` 合入 `dev`；`main` 仅接受 `release/*`、`hotfix/*` 合并。发布时确保 `CHANGELOG.md`、`release/X.Y.Z`、`git tag vX.Y.Z` 与 `api version` 一致，回灌 `dev` 同样走 PR。

**提交格式**：`type: 中文简述`（`feat` / `fix` / `chore` / `docs` / `refactor` / `perf` / `merge`）。合并分支一律用 `merge:`（或 GitHub PR 默认 Merge commit 标题），**不得用 `feat:` 标记纯合并**；一次提交只做一件事，迁移与使用它的代码放在同一提交中。

### 自动交付到 dev

用户明确授权本次或本仓库默认自动交付后，实现功能、修复和重构时按以下流程执行。咨询和只读审查按各自的任务范围处理。发布和热修复遵循 [Git 工作流](docs/git工作流说明.md)。

1. **开发**。根据需求和验收条件确定范围，检查当前工作区，从最新 `dev` 创建 `feature/<name>` 分支。新增功能按第 4 节执行，修复和重构按涉及范围执行。保留已有的无关改动。
2. **验证**。按本节完成定义运行适用检查，核对最终 diff 和 `git status`。检查失败时修复并重跑。必需的本地检查因环境或依赖受阻时，报告具体检查和原因，停在验证阶段。
3. **提交与提 PR**。验证通过后，按本节的提交格式提交本任务改动，推送功能分支，创建目标为 `dev` 的 PR。PR 说明写明验收条件、用户可见变化、涉及的 API 或数据库变更及实际验证结果。
4. **启用自动合并**。确认 GitHub 已允许自动合并和 merge commit，且 `dev` 的 Ruleset（通过 `GET /rules/branches/dev` 核对，勿仅看旧版 classic protection 接口）要求通过 PR 合并并通过必需的 CI 检查（`Go checks`、`Web checks`）。为 PR 启用自动合并，使用 merge commit。GitHub 在必需检查全部满足后自动合并到 `dev` 并自动删除远端分支。设置缺失或权限不足时，保留 PR 并报告具体阻塞。
5. **报告状态**。提供 PR 链接、验证结果和当前状态。等待 CI 时标为待合并，确认 GitHub 显示已合并后再报告合并完成（并同步本地 `dev`、删除本地功能分支）。

### PR 审查与复查

- **审查 PR**。收到审查请求时，以目标分支和待审提交为基准，对照原始需求及本文件检查。仅审查的任务保持只读。每条发现给出严重程度、文件行号、触发条件和影响，并记录审查的提交 SHA。
- **修复后复查**。PR 更新后，针对最新提交检查原问题是否解决、修复是否引入回归，以及该提交对应的必需 CI 检查是否通过。
