# Mars 编码规范（Code Review 基准）

本文件沉淀需人工判断的代码风格、结构与测试规范，供 `code-review` 审查与重构参考。机械性红线已由自动化守卫强制执行：

- 后端守卫：`services/api/internal/app/arch_test.go`（`gofmt` 干净、安全出站 HTTP 客户端、`*_calc.go` 纯度、平台包单向依赖、handler `httpx` 双出口、模块表隔离、模块函数位置参数上限 ≤ 6、`scripts/*.ps1` UTF-8 BOM + LF）与 CI `gofmt` 检查；
- 前端守卫：`apps/web/tests/arch-guard.test.mjs`（禁止单测读 `.vue` 源码或使用 `eval`）与 `pnpm --filter @mars/web typecheck`（`typescript.strict`）。

## 1. Go 后端规范

- **错误包装**：使用 `fmt.Errorf("做什么: %w", err)` 保留错误链；`repo.go` 将 `pgx.ErrNoRows` 归一为模块内 `ErrNotFound`，由 `service.go` 转换为带 HTTP 状态与稳定 `code` 的 `errs.New(...)`。
- **分层克制**：
  - `repo.go` 仅承载本模块 SQL 与扫描映射，不做业务规则判断；
  - `service.go` 承载业务校验、事务编排与错误语义；
  - `handler.go` 仅做解码、调用与编码，保持薄壳；
  - `routes.go` 仅登记路由，中间件由 `internal/app/app.go` 注入。
- **纯计算下沉**：复杂报表、估值、周期展开与指标计算放入无 `pgx` / `net/http` 依赖的 `*_calc.go` 纯函数文件，并配表驱动单元测试覆盖边界。
- **参数与拆分**：位置参数超过 6 个已由 `arch_test.go` 强制拦截（应收敛为具名请求/规格 struct，如 `bankTxLinkSpec`、`LinkableTransactionFilter`、`BoardQuery`）；达到 5–6 个且多为同类型标量时也建议提前收敛；单个 `service.go` 同时承载大量写入与复杂只读视图时，按职责拆分文件（如 `*_service.go` / `*_calc.go`）。
- **单实现不写 interface**：平台层定义接口、模块实现接口（如 `authn.Authenticator`），无替换需求时不提前抽象。
- **数据库与 API 契约**：
  - 命名：SQL `snake_case`，JSON `camelCase`；时间列一律 `timestamptz`；主键 UUID 由 Go 生成（`uuid.NewString()`）；大小写不敏感唯一性使用函数索引（不用 `citext`）；
  - 写操作统一使用 `httpx.DecodeJSON`（要求 `application/json`、64 KiB 上限、拒绝未知字段与尾随 JSON）；
  - 响应中切片字段一律初始化为非 `nil` 空切片（序列化为 `[]` 而非 `null`）。
- **测试要求**：表驱动优先；纯逻辑必须有不依赖数据库的单测；handler 层须有零值 Service 下的匿名 401 单测；涉及约束、迁移、并发上限与多用户隔离的路径须补 PostgreSQL 回归测试（`testdb.Open(t)`）。

## 2. TypeScript / Vue 前端规范

- **严格类型**：`typescript.strict` 开启，禁止 `any`；API 错误统一通过 `formatApiErrorMessage` 按稳定 `error.code` 映射。
- **SSR 与会话续期**：SSR 取数必须走 `useRequestFetch()` / `useAuthorizedFetch()`（经 `useSessionFetch` 转发续期 `Set-Cookie`），禁止用普通 `$fetch` 替代，也不得假定 `useRequestFetch` 带有 `.raw`。
- **状态与路由**：跨页共享状态用 `useState`，不引入 Pinia；页面使用 `<script setup lang="ts">`，`definePageMeta` 置于顶层；回跳路径仅允许 `p.startsWith('/') && !p.startsWith('//')`；401 统一由 `useAuth` / `useAuthorizedFetch` 清状态跳转 `/login`，5xx 与网络错误原样抛出。
- **页面壳层与顶栏一致性**：认证后页面统一使用 `.mars-page` + `.mars-shell` + `<MarsTopbar>` + `.mars-hero`；子模块统一通过左上角 `MARS` 返回主页，不额外放置返回主页按钮；列表与筛选区沿用白底圆角卡片（`--paper-raised` / `--line` / `--radius-md`）与常规可读字号。
- **逻辑下沉**：多步骤、状态机、表单归一化、批次构建与日期/金额格式化下沉至 `app/utils/*.ts` 纯模块，由 `apps/web/tests/*.test.mjs` 直接 `import` 单测；`.vue` 文件仅保留路由、数据加载与展示壳层。

## 3. 安全与运维红线复核清单

- 会话 token 数据库仅存 SHA-256，Cookie 为 `HttpOnly` + `SameSite=Lax` + `Path=/`（生产强制 `Secure` + `__Host-`），仅在剩余不足半窗且延长期限时续发；日志绝不记录密码、token 或 Cookie 值；
- 代理头（Go `TRUSTED_PROXIES` / Nuxt `NUXT_TRUSTED_PROXIES`）仅采信直接可信对端，`httpx.SameOriginOnly` 比较完整来源；改动须同步核对 `middleware_test.go` 与 `api-proxy.test.mjs`；
- 密码校验须保留 Argon2id rehash 路径与未知账号 `authn.VerifyDummy`，改密与登录通过用户行锁协调；
- 登录限流保持「账号维度在前（`ratelimit.Reserve` 预约退还）、IP 维度在后」语义；
- 出站抓取（SSRF 防护）一律复用 `httpx.NewSafeHTTPClient` + `httpx.ReadBodyLimited`（连前验 IP、重定向逐跳复验最多 3 跳、服务层依赖注入），禁止在模块内自建 `http.Client`/`Transport`；
- PowerShell 脚本保持 5.1 与 pwsh 7 兼容（UTF-8 BOM + LF 已由 `arch_test.go` 自动守卫）。
