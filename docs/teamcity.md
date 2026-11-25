# TeamCity CI/CD

使用原生 TeamCity Pipelines YAML。Pipelines 自 TeamCity 2026.2 起正式可用。按服务器版本在 Pipeline 的 **Code** 编辑器中校验并保存两份配置。[JetBrains Pipelines 文档](https://www.jetbrains.com/help/teamcity/create-and-edit-pipelines.html)

| Pipeline | YAML | 运行方式 |
| --- | --- | --- |
| Mars CI | [`.teamcity.yml`](../.teamcity.yml) | GitFlow 分支有新提交时自动运行 |
| Mars Production | [`.teamcity/deploy.yml`](../.teamcity/deploy.yml) | 发布人员选择 `vX.Y.Z` tag 手动运行，验证成功后部署 |

## Windows Agent

Mars CI 使用 JetBrains 托管的 `Windows-Small`。`Set up Go, Node.js, and pnpm` 步骤从 `go.mod` 读取 Go 版本，安装 Node.js 24.15.0 和 `package.json` 指定的 pnpm。工具安装在 TeamCity 的构建临时目录，供同一作业的验证步骤使用。

Mars Production 的两类自托管 Agent 都需要 Git、Windows PowerShell 5.1、Go 1.25.1 或兼容版本，以及仓库 `package.json` 要求的 Node 和固定版本的 pnpm。TeamCity Agent 服务账号须能从 `PATH` 调用 `go.exe`、`node.exe` 和 `pnpm.cmd`。在各 Agent 的 `conf/buildAgent.properties` 设置以下属性后重启 Agent。

| Agent | 属性 | 用途 |
| --- | --- | --- |
| CI | `system.mars.agent.role=ci` | 执行 Go build/test/vet、锁文件安装、前端单测和 Nitro 构建后的 SSR 测试 |
| 生产部署 | `system.mars.agent.role=deploy` | 运行 SSH 发布，额外需要 `tar.exe`、`ssh.exe` 和 `scp.exe` |

生产 Agent 放在仅授权给生产 TeamCity 项目的独立 Agent Pool。将生产配置放在 checkout 外的受保护文件中，给生产 Agent 服务账号设置 `MARS_DEPLOY_ENV_FILE` 为该文件的绝对路径。配置文件中的 `SSH_KEY_PATH` 和 `SSH_KNOWN_HOSTS` 也使用绝对路径。文件内容和 Ubuntu 端准备步骤沿用现有部署说明。CI Agent 不持有生产配置和密钥。[部署说明](deployment.md)

## 配置 CI

创建 Mars CI Pipeline，连接仓库，默认分支为 `refs/heads/dev`。在 **Repository** 的 Branch specification 跟踪 GitFlow 分支。

```text
+:refs/heads/main
+:refs/heads/feature/*
+:refs/heads/release/*
+:refs/heads/hotfix/*
```

导入 `.teamcity.yml`。在 **Auto-Run Pipeline → On New Changes** 打开 Branches 并选择这些分支及默认分支 `dev`。仓库跟踪和自动触发开关由 TeamCity 界面管理。[TeamCity Pipeline 设置](https://www.jetbrains.com/help/teamcity/pipeline-settings.html)

需要运行数据库集成测试时，在 TeamCity 的 `Verify` 作业参数中添加名为 `env.MARS_TEST_POSTGRES_URL` 的 Password 参数，填入专用测试库的连接串。TeamCity 通过环境变量 `MARS_TEST_POSTGRES_URL` 将值传给测试进程。连接串明文只填到 TeamCity 的密码字段。未配置该参数时，Go 会跳过数据库集成测试，其余 CI 检查正常运行。[TeamCity 参数说明](https://www.jetbrains.com/help/teamcity/configuring-build-parameters.html)

CI 的 SSR 测试使用本地模拟上游。真实数据库和 API 的端到端冒烟可用仓库 `scripts/smoke.ps1` 单独执行。

## 配置和运行生产发布

1. 在生产 TeamCity 项目创建 Mars Production Pipeline，把 `.teamcity/deploy.yml` 导入 **Code**，将配置存储在 TeamCity 服务端。限制生产 Pipeline 的编辑和运行权限，保护仓库的 `main` 分支和 `v*` tag。
2. 连接同一仓库，默认分支设为 `refs/heads/main`，Branch specification 只配置 `+:refs/tags/v*`。启用 Git VCS root 的 **Use tags as branches** 和 Agent-side checkout，保留完整历史。生产 Agent 服务账号还需具备向 checkout 的 `origin` 执行非交互 `git fetch` 的只读权限，私有仓库可为该账号配置只读 Git 凭据。关闭 **Auto-Run Pipeline** 中的触发器。[TeamCity Git VCS root 设置](https://www.jetbrains.com/help/teamcity/git.html)
3. 按 Git 工作流在 `main` 上创建并推送正式 tag。手动运行 Mars Production，在分支选择器选择 `vX.Y.Z`。TeamCity 先在 CI Agent 验证该 revision。部署作业核对检出的提交、远端 tag 和远端 `main` 历史，再调用 `scripts/deploy.ps1` 构建产物、SSH 上传、执行迁移、重启和健康检查。[Git 工作流](git工作流说明.md)

从包含本流水线及现有部署脚本的正式 tag 开始使用。重试时选择同一个 tag，回滚按部署说明评估数据库兼容性后选择旧 tag。[部署说明](deployment.md)
