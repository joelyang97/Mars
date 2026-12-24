# Mars

个人站点。前端 Nuxt 4 + TypeScript，后端 Go，数据库 PostgreSQL。

功能按“纵向切片”逐条添加，现有**登录（不含注册）**、**日历**、**RSS 订阅**、**世界时钟**和**记账**。

记账入口为 `/ledger`，支持录入与补记、转账、信用账户还款和关联退款。`/ledger/accounts` 提供账户和收支分类管理。信用欠款账户提供信用卡、支付宝花呗、京东白条和个人欠账预设，结清后可归档。新建个人欠账时，可补录已有欠款，也可选择银行卡、支付余额或现金账户记录本次借款到账。信用卡可按人民币、美元、欧元或日元分别建账，外币还款按手填汇率计算人民币扣款。`/ledger/budget` 支持先分配再消费，提供预算拨款、挪款、退回、超支处理及历史月份回看。`/ledger/reports` 提供按币种查看的月度收支、六个月趋势和净支出分类排行，可从分类跳转到同月流水。`/ledger/import` 支持支付宝、微信、京东金融、工商银行和交通银行五个渠道的账单导入；`/ledger/reconcile` 复用账单解析与入账内核，支持多选账户与多份账单文件的双向对账、期末余额核对、对账历史沉淀及已对账状态标记。详见[记账模块接口契约](docs/记账功能/记账模块接口契约.md)。

## 目录

```
apps/web/                 Nuxt 4 前端（SSR + 同源反代）
services/api/             Go 后端
  cmd/api/                唯一入口：serve / migrate / db-create / user-create / user-passwd / user-delete / version
  internal/app/           唯一组装点
  internal/modules/<cap>/ 按能力垂直切分：每条切片自带 handler/service/repo/routes
  internal/               平台能力以顶层平级包存在：config / logger / db / httpx / errs / authn / ratelimit / buildinfo；testdb 仅用于测试
  migrations/             内嵌进二进制的 SQL 迁移
docs/adr/                 架构决策记录
```

平台能力刻意保持扁平（不建 `internal/platform/` 聚合目录），理由见 ADR 0001。

## 本地开发

前置：Go 1.25.1+、Node `^22.22.3 || ^24.15.0 || >=26.0.0`、pnpm 11、一个可连接的 PostgreSQL。Node 范围与锁定的 Nuxt 依赖一致，根目录 `package.json` 同时声明该范围。

```bash
cp .env.example .env.local        # 填 POSTGRES_URL；该文件已被 git 忽略
go run ./services/api/cmd/api db-create    # 按 URL 里的库名建库（幂等）
go run ./services/api/cmd/api migrate
go run ./services/api/cmd/api user-create --email you@example.com
go run ./services/api/cmd/api serve        # :8080

pnpm install
pnpm dev                                   # Windows 一键同时启动 Go API (:8080) 与 Nuxt Web (:3000)
# 如需分终端单独启动前端：pnpm dev:web      # :3000，/api/** 反代到 :8080
```

国内网络建议先配一次 Go 代理：`go env -w GOPROXY=https://goproxy.cn,direct`。

后端另外可调 `RSS_POLL_INTERVAL`（默认 `30m`，`0` 关闭轮询）与 `RSS_FETCH_TIMEOUT`（默认 `8s`），完整清单见 `.env.example`。

前端反代目标 `API_ORIGIN` 默认 `http://127.0.0.1:8080`。两种覆盖方式不同：`process.env.API_ORIGIN` **只在构建期求值**，构建完成就固定了；运行期覆盖必须用 Nuxt 的惯例名 **`NUXT_API_ORIGIN`**（容器/进程环境变量）。

Nuxt 直接对外时使用 socket 客户端地址、实际协议和 Host，覆盖客户端提交的转发头。若前面部署 Caddy 等反代，通过进程环境变量 `NUXT_TRUSTED_PROXIES` 列出其精确 IP（逗号分隔，默认空）；只有这些直接连接方的转发头会被采信。外层代理必须覆盖原始 Host/协议头并向 `X-Forwarded-For` 追加实际对端地址；多层代理的可信 IP 应全部列出。Go 的 `TRUSTED_PROXIES` 则配置直接连接 Go 的 Nitro 地址。两者分别约束两段连接，详见 [ADR 0002](docs/adr/0002-proxy-and-session-boundaries.md)。

## 部署

GitHub Actions 在正式 tag 上构建并验收 Go API 与 Nuxt Web 镜像，发布到 GHCR，再按 digest 部署到已配置的 Linux Docker 主机。镜像地址、生产环境配置与验收步骤见[容器镜像发布与部署](docs/container-publishing.md)。

## 账号管理

没有注册端点，账号只能通过 CLI 创建：

| 命令 | 用途 |
|---|---|
| `api user-create --email x --name y` | `--role` 可选 `owner`（默认）或 `editor`。交互式输入不回显，密码至少 12 个字符且至多 1024 字节。可用 `--password-stdin` 从标准输入读取一次密码。 |
| `api user-passwd --email x` | 重置密码；**默认吊销该账号全部会话**（改密即强制下线），加 `--keep-sessions` 保留。支持 `--password-stdin`，密码长度限制同创建账号。 |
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
| rss | POST | `/api/rss/feeds/{id}/refresh` | requireOwner | 刷新单个订阅源；其他刷新进行中返回 409 |
| rss | POST | `/api/rss/refresh` | requireOwner | 全量刷新（同步，单轮并发抓取上限 8）；刷新忙返回 409 |
| rss | GET | `/api/rss/items` | requireUser | 列出条目，支持 `limit` 与 `feedId` |
| worldclock | GET | `/api/world-clock/zones` | requireUser | 列出当前用户选择的时区 |
| worldclock | POST | `/api/world-clock/zones` | requireUser | 添加 IANA 时区；重复或超过 12 个返回 409 |
| worldclock | DELETE | `/api/world-clock/zones/{id}` | requireUser | 移除当前用户的一个时区 |
| ledger | GET / POST / PATCH | `/api/ledger/accounts`、`/api/ledger/categories` | requireUser | 查询、新建、编辑、归档或恢复账户及分类，编辑使用 `/{id}` |
| ledger | GET / POST / PATCH / DELETE | `/api/ledger/transactions` | requireUser | 查询与维护收支、转账、还款和退款，详情、编辑和删除使用 `/{id}` |
| ledger | POST | `/api/ledger/transactions/preview` | requireUser | 预览支出对分类预算的影响，以及信用账户还款后的待还欠款与可抵扣额 |
| ledger | POST | `/api/ledger/imports/preview`、`/api/ledger/imports/commit` | requireUser | 核对账单候选、预览账户余额并分批确认入账 |
| ledger | GET / POST | `/api/ledger/reconciliations`、`/snapshot`、`/preview`、`/commit` | requireUser | 查询对账历史与区间快照、预览并确认多账户双向对账 |
| ledger | GET | `/api/ledger/budget` | requireUser | 查询月度预算、待分配资金和分类可用额 |
| ledger | POST | `/api/ledger/budget/movements` | requireUser | 拨款、挪款、退回或覆盖当前月超支 |
| ledger | GET | `/api/ledger/budget/categories/{id}/activity` | requireUser | 分页查询分类预算扣减及退款明细 |
| ledger | GET | `/api/ledger/reports` | requireUser | 查询月度收支、六个月趋势和净支出分类排行 |
| 运维 | GET | `/healthz` | 公开 | 进程存活，返回 `{status, version}` |
| 运维 | GET | `/readyz` | 公开 | 包含数据库连通性 |

业务端点要求登录，登录入口和 `/healthz`、`/readyz` 运维探针可公开访问。RSS 写端点需要 `owner` 权限。记账端点按当前登录用户隔离数据。

错误统一为 `{"error":{"code","message"},"requestId"}`（`requestId` 字段恒在，缺失时为空串），前端只应依赖 `code`。

## 架构约定

1. **只有 Go 碰数据库**，前端永远走 HTTP。
2. **模块化单体**：`app → modules → 顶层平台包`，平台包不 import modules；禁止跨模块查询（跨模块外键允许）。
3. **一个模块一个组装点**：路由、依赖、中间件顺序只在 `internal/app/app.go` 里接线。中间件顺序固定为 `RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux`。
4. **单实现不写 interface**，等真需要替换时再加。
5. **迁移只进不退**：schema 变更只通过 `migrations/*.sql`，上线前单独跑 `migrate`。
6. **同源**：浏览器只和 Nuxt 通信，`/api/**` 由 Nitro 反代（入口 `apps/web/server/routes/api/[...path].js`，实现 `server/utils/apiProxy.js`）。写请求比较协议、主机与有效端口，转发来源只对可信代理生效。反代在读取请求时执行 64 KiB 上限，Go 再独立校验；超过上限均返回 `413 / validation_failed`。向上游发起请求时通过 `AbortSignal` 执行 300s 截止时间。

## 鉴权设计要点

- 会话是**数据库里的随机 token**（只存 SHA-256），不是 JWT；登出立即失效。
- Cookie：`HttpOnly` + `SameSite=Lax` + `Path=/`；生产环境启用 `Secure` 和 `__Host-` 前缀。启动时拒绝缺少 Secure 的 `__Host-` Cookie，以及生产环境关闭 Secure 或覆盖为普通 Cookie 名称的配置。
- 默认滑动窗口为 7 天，绝对上限为 30 天。剩余时间不足滑动窗口的一半且过期时间能够延长时才更新数据库并续发 Cookie。SSR 取数通过 `useSessionFetch` 包装 `useRequestFetch()`，在响应钩子中将内部响应的 `Set-Cookie` 附加到页面响应。
- Argon2id（64 MiB / 2 轮），参数随哈希存，登录时按需 rehash。
- 账号不存在时也跑一次假校验，避免用响应时间枚举邮箱。
- 登录限流：IP 10 次/5 分钟、账号 5 次/15 分钟（内存实现，单实例够用）。**判定顺序是账号维度在前、IP 维度在后**：账号先预约配额，只在凭据失败时保留扣减；IP 拒绝或内部错误会退还本次预约，成功签发会话后清空账号计数。退还不会清除其他请求的计数，也不会作用于新窗口。反复打同一个已超限账号的请求不再消耗 IP 配额。限流响应包含以秒计的 `Retry-After`。
- 改密与默认吊销该账号全部会话在同一事务提交（`--keep-sessions` 可保留）。登录签发会话时锁定同一用户行，再核对已验证的哈希；rehash 在该事务内完成，旧验证结果无法覆盖重置密码或在重置后签发新会话。

## 验证

```powershell
# 构建前后端 → 建唯一临时账号 → 启动 Go 与 Nitro → 18 项断言 → 清理
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\smoke.ps1

# 后端编译、单元测试与静态检查
go build ./...
go test ./...
go vet ./...

# 反代回归与记账单测（账单导入、金额处理）
pnpm test:web

# Nuxt / Vue 严格类型检查
pnpm --filter @mars/web typecheck

# 构建并用隔离上游验证 Nuxt SSR 会话续期
pnpm --filter @mars/web test:ssr
```

冒烟脚本默认占用 Go `8080`、Nitro `3001`，分别可用 `SMOKE_PORT`、`SMOKE_WEB_PORT` 覆盖。脚本使用随机邮箱，仅删除本轮创建的账号；显式关闭 RSS 轮询，强制使用开发 Cookie 和独立日志目录。代理断言经过实际 Nitro，测试来源不在 Go 白名单中。运行需要数据库已经迁移，以及可用的前端依赖。

数据库回归测试默认跳过；显式设置 `MARS_TEST_POSTGRES_URL` 后，运行以下命令。每个测试只创建随机的 `mars_test_*` schema，在其中执行现有迁移并自动清理，不读写已有业务表。连接账号需要创建 schema 的权限。

```powershell
# 将测试数据库连接 URL 放入环境变量后运行；不要把真实 URL 写入代码或命令记录
go test -count=1 ./services/api/internal/modules/auth ./services/api/internal/modules/calendar ./services/api/internal/modules/rss ./services/api/internal/modules/worldclock ./services/api/internal/modules/ledger
```

## 版本与发布

版本号以 git tag `vX.Y.Z` 为唯一真相源，版本语义按 MAJOR/MINOR/PATCH 对应“公开 URL 与 `/api` 契约变化 / 新增能力 / 修复”，细则和分支流程见 [docs/git工作流说明.md](docs/git工作流说明.md)。

构建时注入版本，使其在运行时可见：

```bash
go build -ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=v0.3.0" -o bin/api ./services/api/cmd/api
./bin/api version             # v0.3.0
curl localhost:8080/healthz   # {"status":"ok","version":"v0.3.0"}
```

未注入时显示 `dev`。发布时同步根目录 `package.json` 和 `apps/web/package.json` 的 `version` 字段，使其与 tag 版本一致。

## 已知限制

- **Node 工具链需要在普通终端里跑。** pnpm 安装依赖要用符号链接/junction，Nuxt 的 dev 与 build 会派生 esbuild、Nitro worker 等子进程；在受限沙箱里这些会报 `EPERM` 或 junction 指向被改写。Go 后端不受影响。
- `.npmrc` 里已配置国内镜像与 `node-linker=hoisted`（Windows 下更稳）。若 `pnpm install` 出问题，可在 `apps/web` 里退化为 `npm install --ignore-scripts`，再手动跑一次 `node node_modules/nuxt/bin/nuxt.mjs prepare`。
- RSS 抓取的出站地址一律拦截回环、内网、链路本地与组播地址（SSRF 防护），重定向上限 3 跳；因此**无法订阅只在内网可达的源**。
- `rss_items` 每个源只保留按发布时间排序的最近 50 条，没有按时间的保留期。刷新先合并已存条目与本次内容，再决定插入和删除，在同一事务保存条目与抓取状态；同时间优先保留已存条目。`added` 只统计本次最终保留的新增条目，已裁掉的旧文不会被反复插入。200 个订阅源和每用户 12 个时区的数量检查均与写入在同一事务串行执行。
- `POST /api/rss/refresh` 是同步接口。默认 200 个源、并发 8、单源超时 8 秒，最坏约 200 秒；Go 侧为该端点放宽写超时到 4 分钟，反代侧给了 300s 硬上限。

## 下一步

1. 维护：前端在普通终端跑通 `/login` → 登录 → 首页 SSR，确认无闪烁。
2. 自动化：把冒烟脚本里的断言迁到 Go 集成测试 + Playwright。
3. 下一个能力仍照“复制一条切片”的方式加：迁移 + repo/service/handler/routes + 组装点注册 + 前端页面。
4. 发版：从 `dev` 拉出 `release/x.y.z`，按既定流程合并并打 tag。
