# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/zh-CN/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

<!--
发布时把 [Unreleased] 改名为 "## [x.y.z] - YYYY-MM-DD"；在包含该条目的 main 发布合并提交上打 git tag。
分类只保留用到的：Added / Changed / Fixed / Removed。
-->

## [Unreleased]

## [0.3.6] - 2026-12-18

### Added

- 记账新增账户对账页面 `/ledger/reconcile`。可同时选择多个账户、合并多份账单并去重，核对跨账户转账和期末余额，找出漏记、错记与多记的流水。确认后保存对账历史和账户级「已对账」标记，仅在有差异时调整流水和余额。

### Changed

- 首页放大顶部导航，缩小日历和表盘。桌面端左侧显示月历与当日日程，右侧默认展示四个世界时钟，可展开查看全部。最新订阅移至下方，桌面端分两列显示。

### Fixed

- 点击订阅列表和管理订阅源页面左上角的 MARS 可返回主页。在当月点击「今天」也能重新选中当天。
- 会话达到绝对过期上限后停止重复写库和续发 Cookie，登出直接删除有效会话。
- Nitro 会在写请求的客户端断连后取消上游请求，并统一处理代理目标的尾斜杠。
- 账单导入审核会清理已失效的分类与汇率。预览退款时按同批更新后的原支出金额、日期与币种校验。
- 修复 RSS、CLI 密码读取及开发和冒烟脚本的边界问题，并在 CI 和前端构建中执行严格类型检查。

## [0.3.5] - 2026-12-12

### Added

- 记账可导入支付宝、微信支付、京东金融、工商银行和交通银行的个人流水。导入前可映射账户、核对重复项、逐笔确认更新并预览余额变化。
- 账户新增微信零钱与个人欠账，可记录个人借款到账和还款。
- 信用卡可分别记录美元、欧元和日元欠款，并按实际汇率从人民币账户还款。

### Fixed

- 修复 Nuxt 会话请求封装的严格 TypeScript 检查错误。

## [0.3.4] - 2026-12-05

### Fixed

- 生产部署状态和日志使用 `/overlay/mars-state`。

## [0.3.3] - 2026-12-05

### Added

- 主页新增记账入口，可管理账户和收支分类，手动记录、补记、编辑和筛选流水。信用欠款账户支持信用卡、支付宝花呗和京东白条。
- 记账支持账户间转账、信用账户还款预览、跨月关联退款及结清账户归档。
- 记账新增独立预算页，支持先分配资金、挪款、退回、覆盖超支和按月追查预算明细。支出录入可预览分类可用额，余额归零的分类可归档。
- 记账新增统计页，展示月度收支、六个月趋势及净支出分类排行，可跳到同月同分类的流水。

### Removed

- 移除 Windows 手动部署入口及配套文件。生产部署统一使用 GitHub Actions 和容器镜像。

### Fixed

- 生产部署改由带 `mars-production` 标签的自托管 Linux runner 执行。

## [0.3.2] - 2026-11-28

### Fixed

- 修复镜像发布工作流漏传两项 SSH 密钥的问题，使生产部署任务在审批后可以读取 `production` 环境中的部署凭据

## [0.3.1] - 2026-11-28

### Changed

- 切换到 GitHub Actions 执行 CI，正式标签构建并验证 API 与 Web 容器镜像，发布至 GHCR 后触发 Ubuntu 生产部署

### Fixed

- 修复登录限流预约退还归零未删除空桶导致的内存增长风险，并为限流桶增加容量上限
- 补齐 5xx 内部错误根因日志与 Panic 调用栈；校验入站 `X-Request-Id` 并在可信代理场景以转发来源为准
- 仅在会话实际续期时下发 `Set-Cookie`，消除登出双 Cookie、403 下发 Cookie 与 SSR 重复头，并新增过期会话定时清理与停机等待
- 加强 RSS 外链协议清洗、重定向 scheme 校验、响应体读超时归类与全量刷新取消处理；规范订阅源主机名大小写与世界时钟 IANA 时区校验；修复 CLI 账号邮箱空白与改密查询顺序
- 修复日历节气日重复显示、翻月重复请求与年份越界、RSS 相对时间水合不匹配、世界时钟偏移格式化重复构造及 Nitro 断连未取消上游问题，清理已重定向的废弃页面与冗余样式
- 修复冒烟脚本前端端口检查、临时目录清理及后台进程启动参数

## [0.3.0] - 2026-11-25

### Added

- worldclock 模块与时区管理接口（`GET/POST /api/world-clock/zones`、`DELETE /api/world-clock/zones/{id}`），每个用户最多保存 12 个 IANA 时区，配套迁移 `0004_world_clock.sql`
- 主页新增世界时钟，可添加或移除时区，每个时区显示模拟表盘与 `YYYY-MM-DD HH-mm-ss` 日期时间，逐秒更新

### Changed

- 全站切换为雾蓝主题：冷白底色、青蓝强调色、无衬线标题、无卡片阴影；`MARS` 字标保留衬线字体
- 清理装饰性介绍文案、重复小标题和无内容占位模块；登录页改为单一登录卡片
- `/world-clock` 重定向到主页世界时钟区块，位于日历与 RSS 下方

### Fixed

- 登录页在客户端加载完成前禁用提交，避免浏览器把登录字段放进 URL
- 改密与会话吊销原子提交，会话签发与 rehash 校验用户行中的当前哈希；IP 限流拒绝和内部错误退还本次账号预约
- Nitro 按可信代理边界重建转发头、读取时限制 64 KiB 请求体，并使用 AbortSignal 执行上游截止时间；Go 同源校验比较完整来源
- SSR 页面响应传递续期 Cookie，生产配置拒绝缺少 `__Host-` 前缀的会话名称
- RSS 保留计划在写入前计算，重复刷新不再重插裁剪旧文或虚报新增；订阅源与世界时钟数量上限在事务内串行检查
- RSS 允许完整三次重定向，JSON 尾部超过体积上限正确返回 413
- 冒烟脚本改用唯一临时账号并关闭 RSS 轮询，真实经 Nitro 验证反代；补充隔离数据库、反代及 SSR 回归测试
- 对齐 Node/Go 运行要求、409 契约与发布 tag 对应提交的说明

## [0.2.0] - 2026-11-22

### Added

- calendar 模块与月视图事件接口（`GET /api/calendar/month`、`POST /api/calendar/events`、`DELETE /api/calendar/events/{id}`），配套迁移 `0002_calendar.sql`
- rss 模块与订阅接口（`/api/rss/feeds` 读写删、单源刷新、全量刷新、`/api/rss/items`），配套迁移 `0003_rss.sql`；进程内定时抓取轮询，间隔由 `RSS_POLL_INTERVAL` 控制（`0` 关闭），抓取超时由 `RSS_FETCH_TIMEOUT` 控制
- 主页（日历 + 订阅摘要 3:1 布局）、RSS 订阅查看页与源管理页
- `api user-passwd` 新增 `--keep-sessions` 开关

### Changed

- 前端切换为 Warm Mars Editorial 视觉：暖白纸张底色、火星红强调、衬线大标题，统一登录、首页、日历与 RSS 页面样式
- 登录限流判定顺序改为**账号维度在前、IP 维度在后**：被账号维度拦下的请求不再消耗 IP 配额，避免同一 NAT 出口下的访客被连带限流
- Nitro 反代超时预算调整为 300s；Go 对全量刷新端点单独放宽写超时到 4 分钟，并让忙碌时的刷新请求快速返回 409
- 平台能力保持顶层平级包布局（`config` / `logger` / `db` / `httpx` / `errs` / `authn` / `ratelimit`），不设 `internal/platform/` 聚合目录

### Fixed

- 改密默认吊销该账号全部会话（此前重置密码后旧会话仍然有效）
- RSS 出站抓取增加 SSRF 防护：拦截回环、内网、链路本地与组播地址，重定向逐跳校验且上限 3 跳
- 删除遗留的 `apps/web/server/routes/api/[...path].ts`，反代只保留 `.js` 实现
- 装配期拦截两种自毁 Cookie 配置：`__Host-` 前缀却 `COOKIE_SECURE=false`、`APP_ENV=prod` 时显式关闭 Secure
- 错误响应中的 `requestId` 字段改为恒在（缺失时为空串），前端不必区分「字段不存在」与「字段为空」
- 请求解码区分 `415`（`Content-Type` 非 JSON）与 `413`（请求体超 64 KB），不再一律报 400
- 前端 401 统一处理：清空共享用户状态并跳回登录页，5xx 与网络错误不再被当成未登录
- 会话滑动过期时同步续发浏览器 Cookie，避免数据库还在续期但浏览器先丢 Cookie
- 登录限流成功后回退账号维度配额，避免正常用户反复登录触发 429
- RSS 出站抓取补齐 CGNAT、云元数据、文档网段等保留地址拦截，并限制单源条目数、超长 GUID 与链接
- 日历事件日期限制在 2000–2100，并固定按 Asia/Shanghai 计算“今天”
- 配置加载改为失败即报错，拒绝未知 `APP_ENV`、非法时长和非法日志级别
- RSS 写端点限制为 owner；editor 保持只读
- 修复冒烟脚本中缺少会话样本时自动通过的日志断言

## [0.1.0] - 2026-11-20

首个基线版本：登录切片（不含注册）。

### Added

- 邮箱 + 密码登录、登出、当前用户三个接口（`/api/auth/login|logout|me`）
- 会话持久化到 PostgreSQL，数据库只存 token 的 SHA-256，7 天滑动过期 + 30 天绝对上限
- 登录限流：IP 10 次/5 分钟、账号 5 次/15 分钟，可用 `LOGIN_IP_LIMIT` / `LOGIN_ACCOUNT_LIMIT` 覆盖
- Nuxt 4 前端：登录页、鉴权中间件、`/api/**` 同源反代、登录后回跳
- CLI：`db-create` / `migrate` / `user-create` / `user-passwd` / `user-delete`
- 端到端冒烟脚本（18 项断言）与 Go 单元测试
- 架构决策记录 ADR 0001：模块化单体 + 同源反代

### Security

- 密码使用 argon2id，参数随 PHC 字符串存储，登录时按需 rehash
- 账号不存在时执行假校验，消除登录接口的时序侧信道
- 写请求校验 `Origin`，兼容反代改写 `Host` 的情况
- 会话 Cookie 为 `HttpOnly` + `SameSite=Lax`，生产环境启用 `Secure` 与 `__Host-` 前缀
