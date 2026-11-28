# Git 工作流

本项目采用 GitFlow 分支模型：`main` 只承载可发布状态，`dev` 承载下一个版本，功能、发布、热修各有独立分支。

## 分支说明

| 分支 | 作用 | 进出规则 |
| --- | --- | --- |
| `main` | 生产分支，每次合并都对应一个已发布版本 | 只接受 `release/*` 与 `hotfix/*` 的合并；禁止直接提交 |
| `dev` | 集成分支，存放下一个版本的全部功能 | 由 `feature/*` 合并进入；发布后接收 `release/*` 回灌 |
| `feature/*` | 单个功能 | 从 `dev` 拉出，完成后合并回 `dev` |
| `release/*` | 发布准备：只修 bug、只改版本号与 CHANGELOG，不加功能 | 从 `dev` 拉出，合并回 `main`（打 tag）与 `dev`，然后删除 |
| `hotfix/*` | 线上紧急修复 | 从 `main` 拉出，合并回 `main`（打 tag）与 `dev`，然后删除 |

## 标准工作流程

### 新功能开发

```
git switch dev
git switch -c feature/login-redirect
# 开发、自测
git switch dev
git merge --no-ff feature/login-redirect
git branch -d feature/login-redirect
```

合并回的是 **dev**，不是 feature 自己。

### 版本发布

```
git switch dev
git switch -c release/1.2.0
# 只做：修 bug、改版本号、整理 CHANGELOG
git switch main
git merge --no-ff release/1.2.0
git tag -a v1.2.0 -m "v1.2.0"
git switch dev
git merge --no-ff release/1.2.0
git branch -d release/1.2.0
```

顺序不能反：先合 `main` 再回灌 `dev`，否则 tag 会落在没有该提交的父线上。

### 紧急修复

```
git switch main
git switch -c hotfix/login-500
# 修复
git switch main
git merge --no-ff hotfix/login-500
git tag -a v1.2.1 -m "v1.2.1"
git switch dev
git merge --no-ff hotfix/login-500
git branch -d hotfix/login-500
```

hotfix 不改版本号规划：PATCH 直接 +1。

## 分支命名

- `main`、`dev` 名称固定，不修改。
- `feature/<name>`，`<name>` 不超过 32 字符，如 `feature/post-editor`。
- `release/<x.y.z>`，如 `release/1.2.0`。
- `hotfix/<name>`，`<name>` 不超过 32 字符，如 `hotfix/login-500`。

分隔符必须用 `/`：**git 不接受反斜杠**，`feature\login` 会直接报 `not a valid branch name`。

命名统一小写、连字符；不要用中文、空格和点。

## 合并策略

- `feature → dev`、`release/hotfix → main`、`release/hotfix → dev` 一律 `git merge --no-ff`，保留分支边界，便于回溯与回滚。
- 冲突在**源分支**上解决，不要在 `main` 上解冲突——`main` 上出现冲突解决提交，说明流程走错了。
- 要撤销一次发布：`git revert -m 1 <merge-commit>`，不要 `reset` 已发布的 `main`。

## 删除策略
- **feature 分支清理**：`feature/*` 合并进 `dev` 后，必须立即删除对应的 feature 分支；若已推送远端，同时删除远端同名分支。

## 提交规范

- 信息格式：`type: 中文简述`，允许的 `type` 为 `feat` / `fix` / `chore` / `docs` / `refactor` / `perf` / `merge`。
- 合并分支必须使用 `merge: 中文简述`，**不得用 `feat:` 标记纯合并**——合并本身不新增产品行为，混用 `feat:` 会导致 CHANGELOG 的 `feat → Added` 映射产生虚条目。
- 一次提交只做一件事；数据库迁移与使用它的代码放在同一个提交里。

## 版本号

遵循 [Semantic Versioning](https://semver.org/spec/v2.0.0.html)，但需要先定义“对外接口”是什么——对一个站点而言不是代码 API，而是：

| 变更 | 版本位 | 例子 |
| --- | --- | --- |
| 公开 URL 结构变化、`/api` 字段或 `error.code` 变化、数据库不兼容变更 | **MAJOR** | 把 `/api/auth/me` 改成 `/api/session` |
| 新增能力，向后兼容 | **MINOR** | 新增文章列表接口 |
| 修复、内部重构、依赖升级 | **PATCH** | 修一个 500 |

补充规则：

- **唯一真相源是 git tag `vX.Y.Z`**，`release/X.Y.Z` 的分支名必须与之一致。
- `0.x.y` 阶段视为未稳定：可以随时破坏兼容，但要在 CHANGELOG 里写明；`1.0.0` 定义为“第一次正式对外可用”。
- 版本号要能在运行时读出来，三处必须一致：

```bash
go build -ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=v0.1.0" -o bin/api ./services/api/cmd/api
./bin/api version          # v0.1.0
curl localhost:8080/healthz # {"status":"ok","version":"v0.1.0"}
```

未注入时显示 `dev`，这是本地开发的正常状态。前端与工作区版本写在根目录 `package.json` 及 `apps/web/package.json` 的 `version` 字段，发布时与 tag 同步更新。

## CHANGELOG

- 文件是仓库根目录的 [CHANGELOG.md](../CHANGELOG.md)，格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.0.0/)。
- 日常开发把条目写进 `## [Unreleased]`，按 `Added` / `Changed` / `Fixed` / `Removed` 分类。
- **发布时**在 `release/*` 分支上把 `[Unreleased]` 改名为 `## [X.Y.Z] - YYYY-MM-DD` 并提交；随后在包含该条目的 `main` 发布合并提交上打 tag。
- 分类来源是提交类型：`feat → Added`、`fix → Fixed`、`refactor → Changed`、`perf → Changed`；`chore` / `test` / `docs` / `build` 一般不进 CHANGELOG。

## 首次落地说明

本约定引入前，仓库的所有提交都在 `main` 上且没有 tag。为使流程从第一天就成立，已执行一次基线操作：

- 从 `main` 创建 `dev`；
- 在 `dev` 上完成约定相关的改动；
- `main` 以 `--no-ff` 合并 `dev`，并打第一个 tag `v0.1.0`。

此后：功能走 `feature/* → dev`，发布走 `release/* → main`，不再直接向 `main` 提交。
