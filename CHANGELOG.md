# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/zh-CN/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

<!--
发布时把 [Unreleased] 改名为 "## [x.y.z] - YYYY-MM-DD"，与 git tag 放在同一个提交里。
分类只保留用到的：Added / Changed / Fixed / Removed。
-->

## [Unreleased]

### Added

- calendar 模块与月视图事件接口（`GET /api/calendar/month`、`POST /api/calendar/events`、`DELETE /api/calendar/events/{id}`），配套迁移 `0002_calendar.sql`
- rss 模块与订阅接口（`/api/rss/feeds` 读写删、单源刷新、全量刷新、`/api/rss/items`），配套迁移 `0003_rss.sql`；进程内定时抓取轮询，间隔由 `RSS_POLL_INTERVAL` 控制（`0` 关闭），抓取超时由 `RSS_FETCH_TIMEOUT` 控制
- 主页（日历 + 订阅摘要 3:1 布局）、RSS 订阅查看页与源管理页
- `api user-passwd` 新增 `--keep-sessions` 开关

### Changed

- 前端切换为 Warm Mars Editorial 视觉：暖白纸张底色、火星红强调、衬线大标题，统一登录、首页、日历与 RSS 页面样式
- 登录限流判定顺序改为**账号维度在前、IP 维度在后**：被账号维度拦下的请求不再消耗 IP 配额，避免同一 NAT 出口下的访客被连带限流
- `POST /api/rss/refresh` 等同步接口在 Nitro 反代侧增加 120s 超时预算
- 平台能力保持顶层平级包布局（`config` / `logger` / `db` / `httpx` / `errs` / `authn` / `ratelimit`），不设 `internal/platform/` 聚合目录

### Fixed

- 改密默认吊销该账号全部会话（此前重置密码后旧会话仍然有效）
- RSS 出站抓取增加 SSRF 防护：拦截回环、内网、链路本地与组播地址，重定向逐跳校验且上限 3 跳
- 删除遗留的 `apps/web/server/routes/api/[...path].ts`，反代只保留 `.js` 实现
- 装配期拦截两种自毁 Cookie 配置：`__Host-` 前缀却 `COOKIE_SECURE=false`、`APP_ENV=prod` 时显式关闭 Secure
- 错误响应中的 `requestId` 字段改为恒在（缺失时为空串），前端不必区分「字段不存在」与「字段为空」
- 请求解码区分 `415`（`Content-Type` 非 JSON）与 `413`（请求体超 64 KB），不再一律报 400
- 前端 401 统一处理：清空共享用户状态并跳回登录页，5xx 与网络错误不再被当成未登录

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
