# Mars

个人站点。前端 Nuxt 4 + TypeScript，后端 Go，数据库 PostgreSQL。

## 功能入口

| 页面 | 功能 |
| --- | --- |
| `/login` | 使用通过 CLI 创建的账号登录 |
| `/` | 月历、农历与节气、待办快捷区块、世界时钟和最新订阅条目。`/world-clock` 跳转到首页的时钟区块 |
| `/todo` | 管理单次待办（含无日期）与公历/农历周期任务、自定义标签筛选、单期完成/跳过/改期、一键跳过逾期与完成历史 |
| `/rss`、`/rss/feeds` | 阅读订阅条目。`owner` 可添加、删除和刷新订阅源 |
| `/ledger` | 录入与补记收支、转账、信用账户还款和关联退款 |
| `/ledger/accounts` | 管理账户与收支分类。信用账户支持信用卡、花呗、白条和个人欠账。可补录个人欠账，也可同时记录借款到账 |
| `/ledger/budget` | 按月拨款、挪款、退回、处理超支和查看历史预算 |
| `/ledger/reports` | 按币种查看月度收支、六个月趋势和净支出分类排行，支持从分类跳回流水 |
| `/ledger/import` | 预览并分批确认账单入账 |
| `/ledger/reconcile` | 多账户、多文件双向对账，核对期末余额并查看对账历史 |

账单文件由浏览器解析，预览与提交通过 Go API 处理。支持支付宝、京东金融和工商银行的 CSV，微信支付的 XLSX / CSV，以及交通银行可复制文字的电子流水 PDF。信用卡账户支持 CNY、USD、EUR 和 JPY，外币还款按该笔交易手填的汇率计算人民币扣款。[账单渠道与格式](apps/web/app/utils/ledger-statement.ts)

### 个人资产

资产管理与记账共用当前用户的账本，按 `Asia/Shanghai` 的报表日计算余额与估值。

| 页面 | 功能 |
| --- | --- |
| `/ledger/assets` | 查看资产负债、净资产变动和日 / 月 / 年趋势。按类型、机构或币种分组，可隐藏金额并导出筛选后的 CSV |
| `/ledger/assets/debts` | 管理应收款收回、核销、追回，以及贷款还款与调整，支持关联账本流水 |
| `/ledger/assets/investments` | 管理简单估值账户或详细持仓，记录投资转入转出、估值、交易与手工报价 |
| `/ledger/assets/physical` | 管理实物资产、手动估值、折旧、处置与撤销处置 |
| `/ledger/assets/health` | 查看财务健康指标、资产分布和异常提示 |
| `/ledger/assets/fx` | 查看报表日汇率、刷新欧洲央行参考汇率或设置手工修正 |

资产概览通过 SSR 先显示，净资产趋势在浏览器中单独请求并可单独重试。隐藏金额时，导出明文 CSV 需确认。[资产概览页](apps/web/app/pages/ledger/assets/index.vue)

报表支持 CNY、USD、EUR、JPY 和 HKD。汇率取报表日或之前的最近记录，同日手工汇率优先，超过 7 个自然日的汇率停止用于折算。投资报价目前由用户手工录入，刷新行情会返回待手工更新的数量。[汇率计算](services/api/internal/modules/ledger/assets_fx.go) · [投资服务](services/api/internal/modules/ledger/assets_holdings_service.go)

## 目录

```
apps/web/                 Nuxt 4 前端（SSR + 同源反代）
services/api/             Go 后端
  cmd/api/                唯一入口：serve / migrate / db-create / user-create / user-passwd / user-delete / version
  internal/app/           唯一组装点
  internal/modules/<cap>/ 按能力垂直切分：每条切片自带 handler/service/repo/routes
  internal/               平台能力以顶层平级包存在：config / logger / db / httpx / errs / authn / ratelimit / buildinfo；testdb 仅用于测试
  migrations/             内嵌进二进制的 SQL 迁移
scripts/                  开发启动、冒烟、容器发布和部署脚本
.github/workflows/        CI、容器发布和生产部署
docs/                     ADR、部署说明、设计资料和历史审查
```

平台能力使用 `services/api/internal/` 下的平级包。[ADR 0001](docs/adr/0001-modular-monolith.md)

## 本地开发

准备 Go 1.25.1 或更新版本、Node `^22.22.3 || ^24.15.0 || >=26.0.0`、pnpm 和可连接的 PostgreSQL。pnpm 版本以根目录 `packageManager` 为准。[go.mod](go.mod) · [package.json](package.json)

```bash
cp .env.example .env.local        # 填 POSTGRES_URL；该文件已被 git 忽略
go run ./services/api/cmd/api db-create    # 按 URL 里的库名建库（幂等）
go run ./services/api/cmd/api migrate
go run ./services/api/cmd/api user-create --email you@example.com
pnpm install
```

Windows 下可运行 `pnpm dev` 同时启动 Go API 和 Nuxt Web，默认端口分别为 `8080` 和 `3000`。如需在不同终端或其他系统分别启动，在一个终端运行 `go run ./services/api/cmd/api serve`，在另一个终端运行 `pnpm dev:web`。打开 `http://localhost:3000/login`，用刚创建的账号登录。

国内网络建议先配一次 Go 代理：`go env -w GOPROXY=https://goproxy.cn,direct`。

RSS 轮询默认每 30 分钟运行一次，`RSS_POLL_INTERVAL=0` 可关闭。`RSS_FETCH_TIMEOUT` 默认 `8s`。资产汇率有独立后台任务，启动时和随后每 12 小时从欧洲央行同步最新参考汇率，写入已有账本的自动汇率记录并保留手工修正。可用 `FX_POLL_INTERVAL=0` 关闭启动和定时汇率同步。[配置模板](.env.example) · [后台任务组装](services/api/internal/app/app.go)

前端默认反代到 `http://127.0.0.1:8080`。Nuxt 读取配置时用 `API_ORIGIN` 作为默认值。部署构建后的 Nitro 服务时，使用进程环境变量 `NUXT_API_ORIGIN` 覆盖反代目标。[Nuxt 配置](apps/web/nuxt.config.ts)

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
| auth | POST | `/api/auth/logout` | 会话 Cookie，由登出处理器校验 | 成功返回 204 并删除会话、清除 Cookie。会话缺失或失效返回 401 并清除 Cookie |
| auth | GET | `/api/auth/me` | requireUser | 200 `{user}` / 401 |
| calendar | GET | `/api/calendar/month` | requireUser | 纯无状态万年历视图（42 格公历、农历、节气与节假日） |
| todo | GET / POST / PATCH / DELETE | `/api/todo/tags`、`/api/todo/tags/{id}` | requireUser | 管理当前用户的自定义待办标签（上限 50 个，大小写不敏感去重） |
| todo | GET | `/api/todo/board`、`/api/todo/occurrences`、`/api/todo/recurring`、`/api/todo/history` | requireUser | 查询待办分组视图、日期区间实例、周期规则列表与历史完成/跳过记录 |
| todo | POST / PATCH / DELETE | `/api/todo/items`、`/api/todo/items/{id}` | requireUser | 新建、编辑、启停或彻底删除单次待办与公历/农历周期任务 |
| todo | POST | `/api/todo/items/{id}/complete`、`/uncomplete`、`/occurrences/{scheduledDate}/{complete,uncomplete,skip,reschedule}`、`/api/todo/overdue/skip-all` | requireUser | 单次完成/取消、周期实例按期完成/取消/跳过/改期及一键跳过全部逾期 |
| rss | GET | `/api/rss/feeds` | requireUser | 列出订阅源 |
| rss | POST | `/api/rss/feeds` | requireOwner | 新建订阅源；数量上限 200，超限 409 |
| rss | DELETE | `/api/rss/feeds/{id}` | requireOwner | 删除订阅源 |
| rss | POST | `/api/rss/feeds/{id}/refresh` | requireOwner | 刷新单个订阅源；其他刷新进行中返回 409 |
| rss | POST | `/api/rss/refresh` | requireOwner | 全量刷新（同步，单轮并发抓取上限 8）；刷新忙返回 409 |
| rss | GET | `/api/rss/items` | requireUser | 列出条目，支持 `limit` 与 `feedId` |
| worldclock | GET | `/api/world-clock/zones` | requireUser | 列出当前用户选择的时区 |
| worldclock | POST | `/api/world-clock/zones` | requireUser | 添加 IANA 时区；重复或超过 12 个返回 409 |
| worldclock | DELETE | `/api/world-clock/zones/{id}` | requireUser | 移除当前用户的一个时区 |
| ledger | GET / POST | `/api/ledger/accounts`、`/api/ledger/categories` | requireUser | 查询或新建账户与分类 |
| ledger | PATCH | `/api/ledger/accounts/{id}`、`/api/ledger/categories/{id}` | requireUser | 编辑、归档或恢复账户与分类 |
| ledger | GET / POST | `/api/ledger/transactions` | requireUser | 查询或新增收支、转账、还款和退款 |
| ledger | GET / PATCH / DELETE | `/api/ledger/transactions/{id}` | requireUser | 查询、编辑或删除指定流水 |
| ledger | POST | `/api/ledger/transactions/preview` | requireUser | 预览支出对分类预算的影响，以及信用账户还款后的待还欠款与可抵扣额 |
| ledger | POST | `/api/ledger/imports/preview`、`/api/ledger/imports/commit` | requireUser | 核对账单候选、预览账户余额并分批确认入账 |
| ledger | GET | `/api/ledger/reconciliations`、`/api/ledger/reconciliations/snapshot` | requireUser | 查询对账历史与区间快照 |
| ledger | POST | `/api/ledger/reconciliations/preview`、`/api/ledger/reconciliations/commit` | requireUser | 预览并确认多账户双向对账 |
| ledger | GET | `/api/ledger/budget` | requireUser | 查询月度预算、待分配资金和分类可用额 |
| ledger | POST | `/api/ledger/budget/movements` | requireUser | 拨款、挪款、退回或覆盖当前月超支 |
| ledger | GET | `/api/ledger/budget/categories/{id}/activity` | requireUser | 分页查询分类预算扣减及退款明细 |
| ledger | GET | `/api/ledger/reports` | requireUser | 查询月度收支、六个月趋势和净支出分类排行 |
| 运维 | GET | `/healthz` | 公开 | 进程存活，返回 `{status, version}` |
| 运维 | GET | `/readyz` | 公开 | 包含数据库连通性 |

### 资产接口

以下端点均通过 `requireUser`，按当前登录用户隔离账本。日期参数使用 `YYYY-MM-DD`。接受 `date` 的报表端点省略该参数时取账本当天。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/ledger/assets/overview` | 报表日资产负债、折算结果、较上月末的净资产变动和待办 |
| GET | `/api/ledger/assets/trend` | `granularity` 可用 `day`、`month` 或 `year`，默认按月。初始化账本返回近 14 日、6 个月或 5 年的报表点 |
| GET | `/api/ledger/assets/net-worth-change` | 查询 `startDate` 到 `endDate` 的净资产变动。结束日默认当天，起始日默认结束日所在月的上月末 |
| GET | `/api/ledger/assets/health` | 财务健康指标、资产分布和提醒 |
| GET | `/api/ledger/assets/linkable-transactions` | 查询可关联的流水，可按 `kind`、`accountId`、`currency` 筛选 |
| GET | `/api/ledger/assets/fx` | 查询报表日汇率、来源及过期状态 |
| POST | `/api/ledger/assets/fx/refresh` | 从欧洲央行刷新当前账本的参考汇率 |
| PUT | `/api/ledger/assets/fx/override` | 设置指定币种、指定日期的手工修正。空汇率撤销该修正 |
| GET | `/api/ledger/assets/debts` | 查询报表日的贷款及应收款 |
| POST | `/api/ledger/assets/loans`、`/api/ledger/assets/receivables` | 新建贷款或应收款 |
| GET | `/api/ledger/assets/loans/{id}`、`/api/ledger/assets/receivables/{id}` | 查询贷款或应收款详情 |
| POST | `/api/ledger/assets/loans/{id}/repayments`、`/api/ledger/assets/loans/{id}/adjustments` | 登记还款或贷款调整 |
| DELETE | `/api/ledger/assets/loans/{id}/repayments/{repaymentId}` | 撤销指定还款并更新关联记录 |
| POST | `/api/ledger/assets/receivables/{id}/events` | 登记应收款收回、核销或追回 |
| GET / POST | `/api/ledger/assets/investments` | 查询或创建投资账户 |
| GET | `/api/ledger/assets/investments/{id}` | 查询投资账户详情 |
| POST | `/api/ledger/assets/investments/{id}/valuations`、`/api/ledger/assets/investments/{id}/transfers`、`/api/ledger/assets/investments/{id}/holdings` | 记录账户估值、投资转账或新增持仓 |
| POST | `/api/ledger/assets/holdings/{holdingId}/trades` | 记录持仓交易 |
| PUT | `/api/ledger/assets/holdings/{holdingId}/quote` | 设置或撤销手工报价 |
| POST | `/api/ledger/assets/investments/refresh-quotes` | 查询缺失或过期报价的待手工更新数量 |
| GET / POST | `/api/ledger/assets/physical` | 查询或创建实物资产 |
| GET | `/api/ledger/assets/physical/{id}` | 查询实物资产详情 |
| POST | `/api/ledger/assets/physical/{id}/valuations`、`/api/ledger/assets/physical/{id}/dispose`、`/api/ledger/assets/physical/{id}/undo-dispose` | 新增估值、登记处置或撤销处置 |

路径、方法和权限由 Go 路由声明，参数和响应以处理器、前端类型及测试为准。[记账与资产路由](services/api/internal/modules/ledger/routes.go) · [资产处理器](services/api/internal/modules/ledger/assets_handler.go) · [前端资产类型](apps/web/app/utils/ledger-assets.ts)

API 错误结构为 `{"error":{"code":"...","message":"..."},"requestId":"..."}`。`requestId` 缺失时返回空串，前端按稳定的 `code` 处理错误。

## 架构约定

1. **只有 Go 碰数据库**，前端永远走 HTTP。
2. **模块化单体**：`app → modules → 顶层平台包`，平台包不 import modules；禁止跨模块查询（跨模块外键允许）。
3. **唯一组装点**在 `services/api/internal/app/app.go`。该文件接线模块依赖、路由、后台任务和中间件。中间件按 `RequestID → RealIP → AccessLog → Recover → SameOriginOnly → mux` 执行。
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

# 反代、账单导入与对账、金额处理和资产 CSV 单测
pnpm test:web

# Nuxt / Vue 严格类型检查
pnpm --filter @mars/web typecheck

# 构建并用隔离上游验证 SSR 会话续期、首页和资产概览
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

## 相关文档

`docs/` 保存设计背景和历史记录。当前行为以路由、前后端实现、迁移和测试为准。

- 开发约束与变更验证见 [AGENTS.md](AGENTS.md)。
- 记账字段示例与历史决策见 [记账模块接口契约](docs/记账功能/记账模块接口契约.md)。
- 资产功能设计、原型和历史审查见 [个人资产功能](docs/个人资产功能)。
