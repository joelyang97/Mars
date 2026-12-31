# Git 工作流

本项目采用 GitFlow 分支模型：`main` 只承载可发布状态，`dev` 承载下一个版本，功能、发布、热修各有独立分支。

## 分支说明

| 分支 | 作用 | 进出规则 |
| --- | --- | --- |
| `main` | 生产分支，每次合并都对应一个已发布版本 | 只接受 `release/*` 与 `hotfix/*` 的合并；禁止直接提交 |
| `dev` | 集成分支，存放下一个版本的全部功能 | 受 GitHub Ruleset `protect-dev` 保护（Bypass list 留空，禁止直接推送、强推与删除）；所有合入（`feature/*` 及发布/热修回灌）均须经 PR 通过 CI 后以 Merge commit 合入 |
| `feature/*` | 单个功能 | 从 `dev` 拉出，推送后经 PR 合并回 `dev` |
| `release/*` | 发布准备：只修 bug、只改版本号与 CHANGELOG，不加功能 | 从 `dev` 拉出，先合并回 `main` 并打 tag，再经 PR 回灌 `dev`，最后清理分支 |
| `hotfix/*` | 线上紧急修复 | 从 `main` 拉出，先合并回 `main` 并打 tag，再经 PR 回灌 `dev`，最后清理分支 |

## 标准工作流程

### 新功能开发

```bash
git switch dev
git pull --ff-only origin dev
git switch -c feature/login-redirect
# 开发、本地验证、提交
git push -u origin feature/login-redirect
# 在 GitHub 创建 feature/login-redirect -> dev 的 PR，并开启 Auto-merge（Merge commit）
# 待 Go checks 与 Web checks 通过后，GitHub 自动合入 dev 并删除远端分支
git switch dev
git pull --ff-only origin dev
git branch -d feature/login-redirect
```

合并回的是 **dev**，不是 feature 自己；`dev` 禁止直接推送，禁止在本地合并后直推 `origin/dev`。

### 版本发布

```bash
git switch dev
git pull --ff-only origin dev
git switch -c release/1.2.0
# 只做：修 bug、改版本号、整理 CHANGELOG 并提交
# 发布前自检（校验双 package.json 版本、CHANGELOG 章节、工作区干净与 -ldflags 注入 api version）
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\release-check.ps1 -Version 1.2.0
git push -u origin release/1.2.0

# 1. 先合入 main 并打 tag
git switch main
git pull --ff-only origin main
git merge --no-ff release/1.2.0
git tag -a v1.2.0 -m "v1.2.0"
git push origin main v1.2.0

# 2. 再经 PR（release/1.2.0 -> dev）回灌 dev（开启 Auto-merge，CI 通过后自动合入并删除远端分支）
# 3. 合并完成后同步本地 dev 并清理本地 release 分支
git switch dev
git pull --ff-only origin dev
git branch -d release/1.2.0
```

顺序不能反：先合 `main` 打 tag 再提回灌 `dev` 的 PR，既保证 tag 落在正确的父线上，也避免 PR 合并后远端 `release/*` 提前被自动删除。

### 紧急修复

```bash
git switch main
git pull --ff-only origin main
git switch -c hotfix/login-500
# 修复、更新版本号与 CHANGELOG 并本地验证
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\release-check.ps1 -Version 1.2.1
git push -u origin hotfix/login-500

# 1. 先合入 main 并打 tag
git switch main
git merge --no-ff hotfix/login-500
git tag -a v1.2.1 -m "v1.2.1"
git push origin main v1.2.1

# 2. 再经 PR（hotfix/login-500 -> dev）回灌 dev（开启 Auto-merge，CI 通过后自动合入并删除远端分支）
# 3. 合并完成后同步本地 dev 并清理本地 hotfix 分支
git switch dev
git pull --ff-only origin dev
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

## 合并策略与分支保护

- 仓库层面仅保留 **Merge commit**（已禁用 Squash 与 Rebase），开启 **Allow auto-merge** 与 **Automatically delete head branches**。
- `dev` 分支已启用 GitHub Ruleset **`protect-dev`**：
  - **Bypass list 留空**（包括仓库管理员在内均不可绕过 PR 或 CI 直接推送 `dev`）；
  - 禁止删除分支与强推（`deletion`、`non_fast_forward`）；
  - 必须经 PR 合入，仅允许 **Merge commit**，`Required approvals = 0`（个人仓库作者无法自审，由仓库写权限与必需 CI 把关）；
  - 强制要求 `Go checks` 与 `Web checks`（GitHub Actions）通过，且分支须先与最新 `dev` 同步（`strict`）。
- `release/hotfix → main` 继续使用 `git merge --no-ff`，保留分支边界，便于回溯与回滚。
- 冲突在**源分支**上解决，不要在 `main` 上解冲突——`main` 上出现冲突解决提交，说明流程走错了。
- 要撤销一次发布：`git revert -m 1 <merge-commit>`，不要 `reset` 已发布的 `main`。

## 删除策略

- **远端分支**：仓库已开启合并后自动删除源分支（`delete_branch_on_merge`），PR 合入 `dev` 后远端 `feature/*` / `release/*` / `hotfix/*` 分支会自动清理。
- **本地分支**：PR 合入后同步本地 `dev`，立即执行 `git branch -d <branch>` 删除已合并的本地分支。

## 提交规范

- 信息格式：`type: 中文简述`，允许的 `type` 为 `feat` / `fix` / `chore` / `docs` / `refactor` / `perf` / `merge`。
- 本地合并分支必须使用 `merge: 中文简述`，通过 GitHub PR 的 Merge commit 合并时保留默认的 `Merge pull request #N ...` 或改写为 `merge: 中文简述`——**不得用 `feat:` 标记纯合并**，避免 CHANGELOG 的 `feat → Added` 映射产生虚条目。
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

## 自动交付到 dev（AI 代理操作规程）

当用户明确授权本次或本仓库默认自动交付后，实现功能、修复和重构按以下流程执行（咨询与只读审查按各自任务范围处理；发布和热修复遵循上文「版本发布」「紧急修复」）：

1. **开发**：根据需求和验收条件确定范围，检查当前工作区，从最新 `dev` 创建 `feature/<name>` 分支；保留已有的无关改动。
2. **验证**：按 `AGENTS.md` 完成定义运行适用检查，核对最终 diff 和 `git status`。检查失败时修复并重跑；必需的本地检查因环境或依赖受阻时，报告具体检查和原因并停在验证阶段。
3. **提交与提 PR**：验证通过后按上文提交规范提交，推送功能分支，创建目标为 `dev` 的 PR。PR 说明写明验收条件、用户可见变化、涉及的 API 或数据库变更及实际验证结果。
4. **启用自动合并**：确认 GitHub 已允许自动合并和 merge commit，且 `dev` 的 Ruleset（通过 `GET /rules/branches/dev` 核对，勿仅看旧版 classic protection 接口）要求通过 PR 合并并通过必需的 CI 检查（`Go checks`、`Web checks`）。为 PR 启用自动合并（merge commit），由 GitHub 在必需检查全部满足后自动合并并删除远端分支；设置缺失或权限不足时保留 PR 并报告具体阻塞。
5. **报告状态**：提供 PR 链接、验证结果和当前状态。等待 CI 时标为待合并，确认 GitHub 显示已合并后再同步本地 `dev`、删除本地功能分支并报告合并完成。

## PR 审查与复查

- **审查 PR**：以目标分支和待审提交为基准，对照原始需求、`AGENTS.md` 及 [CODING_STANDARDS.md](../CODING_STANDARDS.md) 检查；仅审查的任务保持只读。每条发现给出严重程度、文件行号、触发条件和影响，并记录审查的提交 SHA。
- **修复后复查**：PR 更新后，针对最新提交检查原问题是否解决、修复是否引入回归，以及该提交对应的必需 CI 检查是否通过。

## 首次落地说明

本约定引入前，仓库的所有提交都在 `main` 上且没有 tag。为使流程从第一天就成立，已执行一次基线操作：

- 从 `main` 创建 `dev`；
- 在 `dev` 上完成约定相关的改动；
- `main` 以 `--no-ff` 合并 `dev`，并打第一个 tag `v0.1.0`。

此后：功能走 `feature/* → dev`，发布走 `release/* → main`，不再直接向 `main` 提交。
