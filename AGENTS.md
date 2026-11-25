# AGENTS.md

给在本仓库工作的 AI 代理（以及人类协作者）的操作说明。**先读这一页，再读代码。**

## 项目是什么

个人站点，功能未知、按“切片”逐个长出来。当前有四条切片：**登录（不含注册）**、**日历**、**RSS 订阅**、**世界时钟**。

- 前端：Nuxt 4 + TypeScript（`apps/web`）
- 后端：Go（`services/api`），唯一数据入口
- 数据库：PostgreSQL（云上实例，连接串在 `.env.local` 的 `POSTGRES_URL`）

架构依据见 [docs/adr/0001-modular-monolith.md](docs/adr/0001-modular-monolith.md)，人读的说明见 [README.md](README.md)。

## 硬性事实

- Go module 是 `github.com/joelabx/mars`，`go 1.25.1`；go.mod 在**仓库根目录**，不在 `services/api`。
- 后端唯一入口：`services/api/cmd/api`（`serve` / `migrate` / `db-create` / `user-create` / `user-passwd` / `user-delete` / `version`）。
- `.env.local` 已被 git 忽略；`.env.example` 是模板。**任何情况下不要把凭据写进代码或提交。**
- 没有注册端点，账号只能由 CLI 创建。不要“顺手加一个注册接口”。
- 版本号唯一真相源是 git tag `vX.Y.Z`；构建时用 `-ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=vX.Y.Z"` 注入，`api version` 与 `/healthz` 会显示它，未注入时为 `dev`。

## 常用命令

```bash
# 后端
go build ./...
go run ./services/api/cmd/api serve
go run ./services/api/cmd/api migrate
go test ./... && go vet ./...

# 前端
pnpm install
pnpm dev:web          # :3000，/api/** 反代到 :8080
pnpm build:web

# 端到端（构建前后端，自建唯一临时账号，关闭 RSS 轮询，跑完自动清理）
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\smoke.ps1
```

冒烟脚本必须用上面这条显式带 `-ExecutionPolicy Bypass` 的方式调用：本机默认策略是 `RemoteSigned`，直接 `.\scripts\smoke.ps1` 会被拒绝执行。脚本同时兼容 Windows PowerShell 5.1 与 pwsh 7（本机没有 `pwsh`），修改时保持文件为 **UTF-8 BOM + LF** —— 5.1 在没有 BOM 时会按 ANSI 读取，中文注释会被解析成乱码。

本机网络/沙箱需要时：

```powershell
go env -w GOPROXY=https://goproxy.cn,direct
$env:GOTOOLCHAIN = 'local'
```

## 架构约束（改代码前先确认没违反）

1. **依赖方向单向**：`internal/app → internal/modules/* → 顶层的平台包`（`config` / `logger` / `db` / `httpx` / `errs` / `authn` / `ratelimit`），平台包永不 import `modules`。**平台能力以顶层平级包存在，不设 `platform` 聚合目录**——扁平布局已经满足单向依赖，聚合目录只会多一层。
2. **模块拥有自己的表**，禁止跨模块 SQL/JOIN。需要聚合就在调用方建 read model，或调对方 service。跨模块外键允许，跨模块查询禁止。
3. **平台层定义接口、模块实现接口**（参照 `authn.Authenticator`：函数类型定义在平台包，`auth.Service.Authenticate` 实现它）。不要在平台包里 import 业务包。
4. **只有一个组装点**：`internal/app/app.go`。路由、中间件顺序、依赖注入全部在那一个文件里接线；模块不自己 init 全局状态。中间件顺序固定为 `RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux`，改动等于改全局策略。
5. **单实现不写 interface**。Go 接口是隐式的，等真要替换时再加。
6. **不引入**事件总线、消息队列、微服务、k8s、通用 CRUD 引擎。个人站没有这些收益。
7. **前端不碰数据库**，一切走 `/api`；浏览器只与 Nuxt 同源通信，反代在 `apps/web/server/routes/api/[...path].js`（单次反代超时 300s）。
8. **公开读接口可缓存，写接口必须过鉴权**。两类接口的安全模型不同，不要混。**现状：auth / calendar / rss / worldclock 四个模块的全部端点都要求登录；RSS 写端点额外要求 `owner`，`editor` 只读。只有登录本身与 `/healthz`、`/readyz` 是公开的——目前没有公开读接口。**

## 新增一个能力的标准动作

严格按顺序，别跳步：

1. 按照[开发约定](#开发约定)中的git工作流，创建工作分支，后续动作都在该分支下执行。
2. `services/api/migrations/000N_<name>.sql`（goose 注释格式，见下）
3. `internal/modules/<cap>/{repo,service,handler,routes}.go`
   - `repo.go` 只放该模块的 SQL；返回领域结构体；`pgx.ErrNoRows` 归一成模块内的 `ErrNotFound`
   - `service.go` 放业务规则与错误语义（用 `errs.New` 带 HTTP 状态）
   - `handler.go` 只做解码/调用/编码，错误一律 `httpx.WriteError`
   - `routes.go` 只登记路由，中间件由组装层注入
4. `internal/app/app.go` 里注册（连接 repo → service → handler → 路由）
5. 前端：`apps/web/app/pages/<cap>.vue` + 需要时 `app/composables/use<Cap>.ts`
6. 测试：至少 `go test ./...` 通过；触及鉴权要跑 `scripts/smoke.ps1`

需要 ADR 的情形：改了依赖方向、引入新中间件/新存储、新增跨模块调用方式、换掉会话或鉴权模型。

## 数据库约定

- **只通过迁移改 schema**，禁止手改线上库、禁止 auto-migrate。
- 迁移文件格式：

```sql
-- +goose Up
-- 正向变更

-- +goose Down
-- 回滚
```

- 迁移只增不改：已提交的迁移文件不要编辑，写新的。
- 命名 `snake_case`；时间列一律 `timestamptz`。
- 主键 uuid **由 Go 生成**（`uuid.NewString()`），不要用 `gen_random_uuid()`——那会把最低 PG 版本抬到 13。
- 大小写不敏感的唯一性用函数索引：`CREATE UNIQUE INDEX ... ON users (lower(email))`，不要引入 `citext`。
- 加列时给默认值或用 `NOT NULL DEFAULT`，避免破坏已有行。

## API 约定

- JSON 字段 `camelCase`；请求体解码走 `httpx.DecodeJSON`（有 64 KB 上限、拒绝未知字段、要求 `Content-Type: application/json`）。
- 错误响应固定为：

```json
{ "error": { "code": "invalid_credentials", "message": "邮箱或密码错误" }, "requestId": "..." }
```

- `requestId` 字段**恒在**：缺失时输出空串，前端不必区分「字段不存在」与「字段为空」。
- **`code` 是稳定契约，前端只依赖它**；`message` 可以随时改文案。
- 状态码语义：`400` 参数问题、`401` 未认证/凭据错误、`403` 跨站或无权、`409` 业务冲突（RSS 订阅源重复、数量上限、刷新忙；世界时钟重复时区、数量上限）、`413` 请求体超过 64 KiB、`415` `Content-Type` 不是 `application/json`、`429` 限流、`500` 其他。`204` 不带 body。
- `413` 由 Nitro 入口或 `DecodeJSON` 产生，`415` 由 `DecodeJSON` 产生，`code` 均为 `validation_failed`。
- 不要用 GET 做写操作。
- 目前没有 OpenAPI 生成链路，接口契约以 handler + 前端类型为准。要引入 codegen 先写 ADR。

## 安全约定

- 会话：数据库里只存 token 的 SHA-256（`sessions.token_hash` 主键），原文只出现在 Cookie。
- Cookie：`HttpOnly` + `SameSite=Lax` + `Path=/`；生产环境 `Secure` + `__Host-` 前缀。`config.Load()` 校验最终配置：`__Host-` 必须 Secure，生产环境必须 Secure 且名称以 `__Host-` 开头。SSR 响应钩子将内部 API 的续期 Cookie 附加到页面响应。
- 跨站校验：`httpx.SameOriginOnly` 按协议、主机、有效端口比较完整来源，只有 Go 的 `TRUSTED_PROXIES` 中的直接对端可提供转发来源。Nuxt 默认从 socket/Host/实际协议生成转发头；仅当其直接对端在 `NUXT_TRUSTED_PROXIES` 中时采信外层代理头。代理链配置与大小、超时边界见 [ADR 0002](docs/adr/0002-proxy-and-session-boundaries.md)，修改时核对 `middleware_test.go` 与 `apps/web/tests/api-proxy.test.mjs`。
- 密码：argon2id，参数随 PHC 字符串存储。**改参数时必须保留 `VerifyPassword` 的 rehash 路径**，否则老用户永远停在旧参数。
- 改密：`user-passwd` 通过 `auth.Repo.ChangePassword` 在同一事务中改密并默认吊销全部会话，只有显式 `--keep-sessions` 才保留。会话签发与 rehash 锁定同一用户行并核对已验证哈希。
- 登录失败：无论账号是否存在都返回同一文案；账号不存在时也要跑 `authn.VerifyDummy`，否则响应时间就是账号枚举接口。
- 限流：IP 与账号双维度，内存实现。换多实例时替换实现、保持 `Allow(key) (bool, time.Duration)` 签名。阈值可用 `LOGIN_IP_LIMIT` / `LOGIN_ACCOUNT_LIMIT` 覆盖，冒烟脚本会把 IP 维度放宽。
- 限流判定顺序是**账号维度在前、IP 维度在后**（`auth/service.go` 的 `Login`）：账号维度只惩罚失败尝试，成功登录会回退账号配额；IP 维度仍对全部尝试计数，用来挡住并发 Argon2 消耗。被账号维度挡下的请求不再消耗 IP 配额，这样反复打同一个已超限账号不会拖垮同一 NAT 出口下的其他访客；横扫多个邮箱时每个邮箱各消耗一次 IP 配额，仍然会被挡住。**调整这个顺序前先想清楚这两种攻击面。**
- 账号预约使用 `ratelimit.Reserve`：IP 拒绝或内部错误仅退还本次预约；退还幂等且不能修改重建后的窗口，成功签发会话后才清空账号计数。
- 出站抓取：RSS 抓取器只允许公网地址，回环 / 内网 / 链路本地 / 组播 / 未指定地址一律拦截，重定向上限 3 跳且每跳重新校验。不要在业务代码里绕过这道闸。
- 日志：可以记 user_id / ip / 失败原因，**绝不记密码、token、Cookie 值**。`scripts/smoke.ps1` 会断言这一点。

## 开发约定

1. **git工作流**：在进行开发时，遵循[git工作流](docs/git工作流说明.md)中的约定在开发、发布前操作分支。
2. **版本号**：项目中的版本号遵循[Semantic Versioning](https://semver.org/spec/v2.0.0.html)中的约定进行递增。
3. **CHANGELOG**: 在项目进入到release阶段时，在项目根目录的[CHANGELOG.md](./CHANGELOG.md)追加ChangeLog.

## 代码风格

**Go**

- `gofmt` 必须干净；错误用 `fmt.Errorf("做什么: %w", err)` 包装。
- handler 只有两个出口：`httpx.WriteJSON` / `httpx.WriteError`。
- 测试用表驱动；密码与限流这类纯逻辑必须有不依赖数据库的测试。

**TypeScript / Vue**

- `typescript.strict` 已开，不要用 `any` 绕过。
- SSR 期间取数**必须** `useRequestFetch()`，普通 `$fetch` 不会带 Cookie，会导致服务端渲染成未登录、客户端再闪一下。
- 鉴权取数统一经过 `useSessionFetch` 的响应钩子转发续期 Cookie；`useRequestFetch` 在当前 Nitro 下没有 `.raw` 方法，响应头从 `onResponse` 获取。
- 跨页面共享状态用 `useState`；**不要引 Pinia**，直到出现真正复杂的客户端状态。
- 页面用 `<script setup lang="ts">`；`definePageMeta` 必须在顶层。
- 回跳类参数只接受站内相对路径：`p.startsWith('/') && !p.startsWith('//')`。
- 401 统一由 `useAuth` 处理：清空共享 user 状态并跳回 `/login`（带 `redirect`）；5xx 与网络错误原样抛出，不要把它们也当成“未登录”。

## 完成定义

声称“做完了”之前，以下必须为真：

1. `go build ./...`、`go test ./...`、`go vet ./...` 全过。
2. 动了鉴权/会话/中间件 → `scripts/smoke.ps1` 18/18 通过。
   冒烟使用唯一随机邮箱，仅清理本轮账号，显式关闭 RSS 轮询；真实启动 Nitro 验证反代，默认 Go/Nitro 端口为 8080/3001，可用 `SMOKE_PORT` / `SMOKE_WEB_PORT` 覆盖。
3. 动了前端 → 在**普通终端**跑通 `pnpm dev:web`，确认 `/login` → 登录 → 首页 SSR 无闪烁。
4. 没有把 `.env*`、`.cache/`、`node_modules/` 提交进去（`git status` 自己看一眼）。
5. 改动落在 `dev` 或 `feature/*` 上；`main` 只由 `release/*`、`hotfix/*` 合并更新，不接受直接提交。
6. 发布时：`CHANGELOG.md` 有对应版本条目、`git tag vX.Y.Z` 与 `release/X.Y.Z` 一致、`api version` 输出与 tag 一致。

数据库回归测试使用 `MARS_TEST_POSTGRES_URL` 显式启用，在随机 `mars_test_*` schema 执行现有迁移并自动清理。涉及改密原子性、RSS 幂等或数量上限时运行相关模块测试；反代回归跑 `pnpm test:web`，SSR Cookie 回归跑 `pnpm --filter @mars/web test:ssr`。

## 已知环境限制（别浪费时间重试）

- **Node 工具链在 DSH 沙箱里跑不起来**：pnpm 装包要 junction、Nuxt dev/build 要 spawn（Nitro worker、esbuild），沙箱一律 `EPERM`。前端命令请在普通终端或 CI 执行。Go 后端不受影响。
- pnpm 在 Windows 下可能生成指向被改写的 junction（`Global\G:\...`）；`.npmrc` 已设 `node-linker=hoisted`。仍失败时退化为：`cd apps/web && npm install --ignore-scripts && node node_modules/nuxt/bin/nuxt.mjs prepare`。
- Go 依赖被钉在兼容 1.25 的版本（`goose v3.27.0`、`pgx v5.8.0`、`x/term v0.42.0`、`x/crypto v0.48.0`）。升级它们必须同时验证 `GOTOOLCHAIN=local` 下还能编译。
- `go` 的构建缓存默认在用户目录，沙箱内需要指到仓库内：`GOCACHE` / `GOMODCACHE` / `GOPATH` 指向 `.cache/`。

## 提交

- 信息格式：`type: 中文简述`（`feat` / `fix` / `chore` / `docs` / `refactor` / `perf` / `merge`）。
- 合并分支用 `merge: 中文简述`；**不得用 `feat:` 标记纯合并**——合并提交不改变产品行为，混进 feat 会让 CHANGELOG 的 `feat → Added` 映射产生虚条目。
- 一次提交只做一件事；迁移与使用它的代码放在同一个提交里。
- 提交前确认当前在 `dev` 或 `feature/*` 上，不在 `main` 上直接提交；分支与发布流程见 [docs/git工作流说明.md](docs/git工作流说明.md)。
