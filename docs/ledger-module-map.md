# Ledger 模块文件职责索引

`ledger` 是仓库中体量最大的纵向切片（覆盖日常记账、账单导入与对账、预算计划与复盘、个人资产与汇率估值）。修改前先按职责定位对应文件，避免全量盲读。

## 后端（`services/api/internal/modules/ledger/`）

| 职责领域 | 文件 | 核心内容 |
| --- | --- | --- |
| 路由与公共模型 | `routes.go`, `model.go`, `currency.go` | 全部账本/预算/资产路由登记；核心领域结构体；币种规范化与有理数人民币折算 |
| 基础记账（账户/分类/流水/报表） | `handler.go`, `service.go`, `repo.go`, `transaction_rules.go`, `reports.go` | 账户、分类、流水 CRUD；交易引用/金额/备注校验与转账预览；收支报表与公共收支归类 SQL |
| 动账事实纯计算 | `postings_calc.go` | 单笔流水对各账户的原币动账事实纯函数（无 `pgx`/`net/http` 依赖） |
| 账单导入与双向对账 | `statement_engine.go`, `import_service.go`, `import_repo.go`, `reconcile_service.go`, `reconcile_repo.go` | 账单解析/去重/余额影响预测；分批导入与退款额度校验；四阶段对账提交与持久化 |
| 预算执行与拨款 | `budget_handler.go`, `budget_service.go`, `budget_repo.go`, `budget.go` | 月度预算概览、拨款/调拨、预算占用与边界校验（含外币转账仅扣人民币规则） |
| 预算计划与复盘 | `budget_plan_service.go`, `budget_plan_repo.go`, `budget_plan_calc.go`, `budget_review_service.go`, `budget_review_calc.go` | 年度/月度预算计划 CRUD、按计划拨款、预算复盘统计与纯计算 |
| 资产 HTTP 入口与通用模型 | `assets_handler.go`, `assets_model.go`, `assets_repo.go`, `assets_math.go` | 资产/贷款/应收/投资/实物/汇率接口解码与编码；资产数据存取；高精度数值辅助 |
| 资产负债与应收业务 | `assets_debt_service.go` | 贷款（创建/还款/调整）、应收（创建/回款/事件）及资产关联流水统一写入与最终态预算校验 |
| 资产持仓与实物业务 | `assets_holdings_service.go` | 投资账户/持仓/划转/估值、实物资产购入与处置 |
| 资产概览与纯计算引擎 | `assets_overview_service.go`, `assets_overview_calc.go`, `assets_networth_calc.go`, `assets_health_calc.go` | `REPEATABLE READ` 多日期批量快照加载；净资产估值、净资产变动归因、财务健康纯计算 |
| 汇率抓取与折算服务 | `assets_fx_service.go`, `assets_fx.go` | 基于 `httpx.NewSafeHTTPClient` 的自动汇率拉取与手工汇率维护 |

## 前端（`apps/web/app/`）

| 职责领域 | 文件 | 核心内容 |
| --- | --- | --- |
| API 请求封装 | `composables/useLedger.ts`, `composables/useLedgerAssets.ts` | 账本/预算与资产接口请求（SSR 走 `useAuthorizedFetch`） |
| 记账与金额纯模块 | `utils/ledger.ts`, `utils/ledger-assets.ts` | 共用最小单位金额解析（`parseMinorAmount`）、货币格式化、资产 CSV 导出 |
| 预算纯模块 | `utils/ledger-budget.ts` | 年度拆分、计划金额解析与按计划拨款预览计算 |
| 账单导入与对账纯模块 | `utils/ledger-statement.ts`, `utils/ledger-import.ts`, `utils/ledger-import-documents.ts`, `utils/ledger-reconcile.ts`, `utils/ledger-reconcile-workflow.ts` | CSV/PDF 账单解析、渠道识别、浏览器端四阶段对账与步骤状态机 |

## 测试入口

- Go 单测 / 架构守卫：`go test ./services/api/internal/modules/ledger -run TestXxx`、`go test ./services/api/internal/app`
- PostgreSQL 单用例回归：`.\scripts\test-db.ps1 -Packages ./services/api/internal/modules/ledger -Run TestXxx`
- Web 纯模块单测：`node --test apps/web/tests/ledger-*.test.mjs`
