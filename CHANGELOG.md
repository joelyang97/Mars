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

### Changed

- 前端切换为 Warm Mars Editorial 视觉：暖白纸张底色、火星红强调、衬线大标题，统一登录、首页、日历与 RSS 页面样式

### Fixed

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
