# AGENTS.md

给在本仓库工作的 AI 代理的操作说明。先读本页，再按任务核对当前分支上的实现和测试。

## 1. 项目定位与硬性事实

Mars 是一个按纵向切片组织的个人站点。现有模块为 `auth`、`calendar`、`todo`、`rss`、`worldclock` 和 `ledger`。资产管理是 `ledger` 的一部分，共用当前用户的账本。

**核对现状**时，先查路由与 handler 确认方法、权限和参数，再用 service、repo、迁移、前端调用与测试确认行为。命令和版本查清单、脚本及 CI。`README.md` 是现状索引，`docs/` 保存设计、ADR 和历史记录。设计与实现有出入时，用代码和测试描述当前行为。

- **技术栈**：前端 Nuxt 4 + TypeScript（`apps/web`）；后端 Go 1.25.1（`services/api`，唯一数据入口）；数据库 PostgreSQL（本地连接串在 `.env.local` 的 `POSTGRES_URL`）。
- **Go module**：`github.com/joelabx/mars`，`go.mod` 在**仓库根目录**，不在 `services/api`。
- **后端唯一入口**：`services/api/cmd/api`（`serve` / `migrate` / `db-create` / `user-create` / `user-passwd` / `user-delete` / `version`）。
- **无注册端点**：账号只能由 CLI 创建，不要顺手添加注册接口。
- **版本号**：唯一真相源为 git tag `vX.Y.Z`；构建时通过 `-ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=vX.Y.Z"` 注入，未注入时为 `dev`。
- **凭据与日志红线**：`.env.local` 已被忽略，仅 `*.example` 为模板。**绝不把凭据写进代码、提交或日志**；日志绝不记录密码、token 或 Cookie 值（`scripts/smoke.ps1` 会断言）。

## 2. 常用命令、验证矩阵与环境限制

| 场景 | 命令 | 说明 |
| --- | --- | --- |
| **单用例快速测试（TDD）** | `go test ./services/api/internal/modules/<mod> -run TestXxx` / `node --test apps/web/tests/<file>.test.mjs` | 红-绿循环优先跑最小受影响范围，避免反复跑全量慢测试 |
| 后端编译/单测/检查 | `go build ./... && go test ./... && go vet ./...` | 改 Go 后必跑 |
| 启动后端 / 迁移 | `go run ./services/api/cmd/api migrate` / `serve` | 监听 `:8080` |
| 本地联动启动前后端 | `pnpm dev`（或 `scripts/dev.ps1`） | 同时启动 Go API（`:8080`）与 Nuxt Web（`:3000`），支持 `-ApiPort` / `-WebPort` / `-Migrate` / `-DisableRssPoll` |
| 数据库回归测试 | `pnpm test:go:db`（或 `scripts/test-db.ps1`） | 自动从 `.env.local` 注入 `MARS_TEST_POSTGRES_URL`，建随机 `mars_test_*` schema 并清理 |
| 前端开发 / 构建 | `pnpm install` / `pnpm dev:web` / `pnpm build:web` | `:3000`，`/api/**` 反代到 `:8080` |
| Web 单测 / SSR 回归 | `pnpm test:web` / `pnpm --filter @mars/web test:ssr` | 覆盖代理边界、账单解析与对账、金额和资产 CSV、SSR Cookie 续期以及资产概览独立渲染 |
| Web 类型检查 | `pnpm --filter @mars/web typecheck` | CI 与前端构建均执行 Nuxt / Vue 严格类型检查 |
| 端到端冒烟 | `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\smoke.ps1` | 唯一临时账号、关闭 RSS 和汇率轮询、真实 Nitro；可用 `SMOKE_PORT` / `SMOKE_WEB_PORT` 覆盖端口 |
| Worktree 初始化 | `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\worktree-setup.ps1` | 在新建 `git worktree` 中复制 `.env.local` 并执行 `pnpm install --offline`（勿对 `node_modules` 建 junction） |
| 发布前自检 | `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\release-check.ps1 -Version X.Y.Z` | 校验双 `package.json` 版本、`CHANGELOG.md` 章节、工作区干净与 `-ldflags` 注入 `api version` |

**PowerShell 与编码**。运行 Windows 脚本使用 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File <path>`。保持 Windows PowerShell 5.1 与 pwsh 7 兼容，`.ps1` 使用 **UTF-8 BOM + LF**，便于 5.1 正确读取中文。

Node 和 pnpm 版本见 [根目录清单](package.json)，Go 版本与依赖见 [go.mod](go.mod)。[CI](.github/workflows/ci.yml) 用 PostgreSQL 运行 Go 数据库回归，并运行 Web 类型检查、单测和 SSR 回归。

**环境限制**

- 沙箱中的 junction 或 Nuxt 子进程若报 `EPERM`，在普通终端或 CI 执行前端命令。
- Windows 下 `pnpm install` 若仍遇 junction 改写问题（`.npmrc` 已设 `node-linker=hoisted`），退化为：`cd apps/web && npm install --ignore-scripts && node node_modules/nuxt/bin/nuxt.mjs prepare`。
- Windows 下使用 `git worktree` 时，**禁止对 `node_modules` 创建目录 junction**（会触发 pnpm `ERR_PNPM_UNSAFE_MODULES_DIR`）；统一运行 `scripts/worktree-setup.ps1` 复制 `.env.local` 并执行 `pnpm install --offline`。
- Go 依赖升级要用 `$env:GOTOOLCHAIN = 'local'` 验证当前工具链可编译。
- 沙箱内 Go 缓存（`GOCACHE` / `GOMODCACHE` / `GOPATH`）指向 `.cache/`；国内网络可设 `go env -w GOPROXY=https://goproxy.cn,direct`。
- **硬性命令红线**：禁止使用 `--no-verify`、`git push --force` 或静默跳过失败测试（`t.Skip` / `skip`）。

## 3. 架构红线

1. **单向依赖与扁平平台包**：`internal/app → internal/modules/* → 顶层平台包`（`config` / `logger` / `db` / `httpx` / `errs` / `authn` / `ratelimit` / `buildinfo`，以及仅用于测试的 `testdb`）；平台包永不 import `modules`，**不设 `internal/platform/` 聚合目录**。
2. **接口归属与克制**：平台层定义接口、模块实现接口（如 `authn.Authenticator`）；单实现不写 interface。不引入事件总线、消息队列、微服务、k8s、通用 CRUD 引擎。
3. **模块表隔离**：模块拥有自己的表，禁止跨模块 SQL/JOIN（跨模块外键允许）；跨模块数据需求通过调用对方 service 或维护本模块 read model 解决。
4. **唯一组装点**：`services/api/internal/app/app.go` 负责全部路由、依赖注入、后台任务与中间件接线，模块不 init 全局状态。中间件顺序固定为：`RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux`。
5. **同源与唯一数据入口**：前端不碰库，浏览器仅与 Nuxt 同源通信，`/api/**` 由 `apps/web/server/routes/api/[...path].js`（实现见 `server/utils/apiProxy.js`）反代至 Go。
6. **鉴权**。业务端点使用 `requireUser`，RSS 写端点使用 `requireOwner`，登出由处理器直接校验会话 Cookie。登录入口及 `/healthz`、`/readyz` 公开。业务写入使用写请求方法。

## 4. 标准变更剧本

### 新增一个切片（按顺序执行，不跳步）

1. 按 [Git 工作流](docs/git工作流说明.md) 从 `dev` 拉出 `feature/<name>` 分支。
2. 涉及 schema 变更时，添加下一序号的 `services/api/migrations/NNNN_<name>.sql`，包含 `-- +goose Up` 和 `-- +goose Down`。
3. 新增模块 `services/api/internal/modules/<cap>/{repo,service,handler,routes}.go`：
   - `repo.go`：仅放本模块 SQL，返回领域结构体，`pgx.ErrNoRows` 归一为模块内 `ErrNotFound`。
   - `service.go`：放业务规则与错误语义（`errs.New` 带 HTTP 状态）。
   - `handler.go`：仅做解码/调用/编码，出口仅为 `httpx.WriteJSON` / `httpx.WriteError`。
   - `routes.go`：仅登记路由，中间件由组装层注入。
4. 在 `services/api/internal/app/app.go` 注册依赖与路由。
5. 新增前端页面 `apps/web/app/pages/<cap>.vue`（按需加 `app/composables/use<Cap>.ts` 与 `app/utils/<cap>.ts`）。
6. 按需更新 `apps/web/tests/ssr-session.mjs`（新页面 SSR 回归）与 `scripts/smoke.ps1`（核心接口闭环冒烟）。
7. 运行对应验证命令；涉及架构变更须补 ADR（改依赖方向、引入新中间件/存储、新增跨模块调用方式、更换会话/鉴权模型、引入 OpenAPI codegen）。

### 数据库与 API 契约

- **数据库**：只通过迁移改 schema（禁止手改线上库与 auto-migrate，已提交迁移只增不改）；命名 `snake_case`、时间列一律 `timestamptz`、主键 UUID 由 Go 生成（`uuid.NewString()`，不用 `gen_random_uuid()`）、大小写不敏感唯一性用函数索引（不用 `citext`）、加列须带默认值或 `NOT NULL DEFAULT`。
- **API**。JSON 字段使用 `camelCase`。带 JSON 请求体的写操作使用 `httpx.DecodeJSON`，要求 `Content-Type: application/json`，上限 64 KiB，拒绝未知字段和尾随 JSON 值。契约以 handler、前端类型和测试为准。
- **统一错误体**：`{"error":{"code":"...","message":"..."},"requestId":"..."}`——`requestId` 恒在（缺失为空串），**`code` 是稳定契约，前端只依赖 `code`**。
- **状态码语义**：`400` 参数错误、`401` 未认证/凭据错、`403` 跨站/无权、`409` 业务冲突、`413` 超 64 KiB（`validation_failed`）、`415` 非 JSON（`validation_failed`）、`429` 限流、`500` 内部错误、`204` 无 body。

## 5. 编码与安全不变量

### 安全不变量（细则与设计理由见 ADR 0001 / 0002）

- **会话与 Cookie**：数据库仅存 token 的 SHA-256（`sessions.token_hash`）；Cookie 为 `HttpOnly` + `SameSite=Lax` + `Path=/`，生产强制 `Secure` 与 `__Host-` 前缀并由 `config.Load()` 启动校验；仅在剩余时间不足滑动窗口的一半、且过期时间实际延长时续发 `Set-Cookie`。绝对过期时间是续期上限。
- **代理与跨站**：Go `TRUSTED_PROXIES` 与 Nuxt `NUXT_TRUSTED_PROXIES` 分别只采信各自直接对端；`httpx.SameOriginOnly` 按协议、主机、有效端口比较完整来源。改动代理或同源逻辑须核对 `middleware_test.go` 与 `apps/web/tests/api-proxy.test.mjs`。
- **密码与改密**：Argon2id 参数随 PHC 字符串存储，改参数必须保留 `VerifyPassword` 的 rehash 路径；账号不存在须执行 `authn.VerifyDummy` 且返回统一失败文案；改密默认同事务吊销全部会话（`--keep-sessions` 除外），与登录签发/rehash 通过用户行锁协调。
- **登录限流**：判定顺序固定为**账号维度在前、IP 维度在后**，账号采用 `ratelimit.Reserve` 预约与幂等退还；保持 `Allow(key) (bool, time.Duration)` 签名以便多实例替换。
- **出站抓取（SSRF 防护）**：所有模块出站 HTTP 抓取一律复用 `internal/httpx/outbound.go`（`httpx.NewSafeHTTPClient` + `httpx.ReadBodyLimited`），禁止在模块内手写 `http.Client`/`Transport` 或 CIDR 黑名单（由 `internal/app/arch_test.go` 守卫）；连接前校验解析出的 IP，重定向逐跳复验，最多 3 跳，服务层通过依赖注入持有客户端以便单测。

### 代码风格与自动化守卫

详细的 Go / TypeScript / Vue 编码与审查规范见 [CODING_STANDARDS.md](CODING_STANDARDS.md)。以下机械性规则由自动化测试直接守卫：

- **后端（`services/api/internal/app/arch_test.go` & CI）**：`gofmt` 干净、安全出站 HTTP 客户端、`*_calc.go` 纯度、平台包单向依赖、handler 仅走 `httpx.WriteJSON` / `httpx.WriteError` 双出口、模块表隔离、模块函数位置参数上限 ≤ 6。
- **前端（`apps/web/tests/arch-guard.test.mjs` & CI）**：`typescript.strict`、禁止单测读取 `.vue` 源码或使用 `eval`。

## 6. 按需阅读索引

| 当前任务 | 先读文档 |
| --- | --- |
| 代码审查与编码风格细节 | [CODING_STANDARDS.md](CODING_STANDARDS.md) |
| 了解功能现状、接口和本地初始化 | [README.md](README.md) |
| 改动记账导入或对账 | [账单解析](apps/web/app/utils/ledger-statement.ts)、[账本路由](services/api/internal/modules/ledger/routes.go)及同模块测试 |
| 改动资产页面、估值、趋势、汇率或关联流水 | [资产页面与接口](README.md#个人资产)、[资产前端请求](apps/web/app/composables/useLedgerAssets.ts)、[资产概览服务](services/api/internal/modules/ledger/assets_overview_service.go)、[资产迁移](services/api/migrations/0013_ledger_assets.sql) |
| 改动模块边界、平台包、单实例假设、出站抓取 | [docs/adr/0001-modular-monolith.md](docs/adr/0001-modular-monolith.md) |
| 改动代理头、64 KiB/300s 边界、SSR Cookie、改密锁行、限流或并发上限 | [docs/adr/0002-proxy-and-session-boundaries.md](docs/adr/0002-proxy-and-session-boundaries.md) |
| 分支操作、提交格式、版本递增、写 CHANGELOG | [docs/git工作流说明.md](docs/git工作流说明.md) |
| 改动镜像发布、生产部署、HTTPS 代理或回滚 | [docs/container-publishing.md](docs/container-publishing.md) |

**资产概览**。`/ledger/assets` 用 `useAuthorizedFetch` 的请求链在 SSR 加载概览，趋势在客户端独立加载。报表默认日期由概览响应提供，用户选日与趋势粒度各有自己的更新条件。改动时验证粒度切换只取趋势，日期变化同步两个报表，站内返回概览时各取一次。Go 端使用同一 `REPEATABLE READ` 只读事务批量加载资产数据和多日期余额。改动历史余额、估值或资产关联流水时，运行 Ledger 的 PostgreSQL 回归。

## Agent skills

### Issue tracker

Local markdown files under `.scratch/<feature>/`. See `docs/agents/issue-tracker.md`.

### Domain docs

Single-context (`GLOSSARY.md` at repo root + `docs/adr/`). See `docs/agents/domain.md`.

## 7. MCP 调用约定

本项目启用的 MCP Server 定义在 [.mcp.json](.mcp.json)（凭证均通过本机用户环境变量注入，不写入仓库）。

| MCP Server | 触发场景（何时用） | 约束与禁区（何时不用） |
| --- | --- | --- |
| `context7` | 查证 Go / Nuxt 4 / pgx 等第三方库最新 API、破坏性变更与官方用法 | 仓库源码或本地类型定义已明确的内容直接读本地文件，不浪费外网调用 |
| `github` | 查询 Issue、PR 评论、Ruleset 与 CI 失败日志 | 任何写操作（新建 PR、合入、删分支、改标签）须经用户明确确认或遵循下文“自动交付到 dev”授权 |
| `playwright` | 端到端页面观测、登录与 SSR 渲染实证、定位前端运行态问题 | 仅在需要真实浏览器态时调用；查询 DOM/日志注意控制输出体积 |

- **只读优先 & 降级兜底**：优先用 MCP 观测状态再决定写入；若某 MCP 未启动或超时，直接说明并回退到本机 CLI 工具链，禁止编造运行结果。

## 8. 与个人 Skills 体系的协作边界

本文件与用户全局挂载的个人 Skills 明确分工，不在两端重复维护同一套方法论：

| 载体 | 唯一职责 | 本项目如何配合 |
| --- | --- | --- |
| **`AGENTS.md`（本文件）** | 项目级静态事实、精确命令、架构/安全红线与特有踩坑 | 每次会话常驻加载（`CLAUDE.md` 仅通过 `@AGENTS.md` 引用） |
| **全局自动护栏 Skills** | `tdd`、`systematic-debugging`、`verification-before-completion`、`receiving-code-review`、`code-review`、`domain-modeling`、`research` | 默认直接生效，无需重复指示；仅在下方声明本项目特例 |
| **全局显式编排 Skills** | `/route`、`/grill-me`、`/grill-with-docs`、`/to-spec`、`/to-tickets`、`/implement`、`/implement-spec`、`/finishing-a-development-branch`、`/writing-skills` | 仅由用户手动 `/命令` 触发，Agent 不得擅自启动重型编排流程 |

- **TDD 边界特例**：Nuxt 页面布局/样式薄胶水层、PowerShell 冒烟脚本与容器部署脚本不强行写伪单测，改由 `pnpm --filter @mars/web typecheck`、`pnpm --filter @mars/web test:ssr`、`scripts/smoke.ps1` 或对应容器验收满足 `verification-before-completion` 门禁。
- **经验沉淀流向**：仅属于 Mars 的踩坑直接追加到本文件；跨项目可复用的排障流程或工具规程，任务结束后用 `/writing-skills` 沉淀回 `ai-dev-workbench`。

## 9. 完成定义与提交规范

声称“完成”前必须满足：

1. Go 改动：`go build ./...`、`go test ./...`、`go vet ./...` 全通过。
2. 鉴权 / 会话 / 中间件改动：`scripts/smoke.ps1` 18/18 通过；涉及改密原子性、RSS 幂等或数量上限时，另跑 `MARS_TEST_POSTGRES_URL` 对应模块测试。
3. 反代 / 前端改动：`pnpm --filter @mars/web typecheck`、`pnpm test:web`、`pnpm --filter @mars/web test:ssr` 通过，并在**普通终端**跑通 `pnpm dev:web` 确认 `/login` → 登录 → 首页 SSR 无闪烁。
4. 容器部署改动：校验改动的 Bash 脚本语法，并按[容器发布文档](docs/container-publishing.md)执行适用的容器验收。
5. 纯文档改动：对照代码核实新增或修改的接口、命令和验证说明，检查本地链接与 `git diff --check`。
6. 仓库卫生：`git status` 确认无 `.env*`、`.cache/`、`node_modules/` 等不应提交的文件。
7. 分支与发布：`dev` 受 Ruleset `protect-dev` 保护（Bypass list 留空，禁止直推），日常改动落在 `feature/*`，经 PR（Merge commit）通过 `Go checks` / `Web checks` 合入 `dev`；`main` 仅接受 `release/*`、`hotfix/*` 合并。发布时确保 `CHANGELOG.md`、`release/X.Y.Z`、`git tag vX.Y.Z` 与 `api version` 一致，回灌 `dev` 同样走 PR。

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
