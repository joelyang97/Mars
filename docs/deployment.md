# Windows → Ubuntu 部署

`scripts/deploy.ps1` 在 Windows 本地构建已发布的 `vX.Y.Z`，通过 SSH 上传 Go Linux 二进制和 Nuxt Nitro 产物，在 Ubuntu 上执行迁移、安装或更新 `mars-api.service` / `mars-web.service`，然后检查健康状态。沿用服务器已有的 HTTPS 反向代理；脚本不会安装或改写代理、创建数据库或账号，也不会发布版本。

## 前置条件和首次准备

本机需要 Windows PowerShell 5.1 或 Windows 上的 PowerShell 7、Git、Windows 自带 OpenSSH 的 `ssh.exe` / `scp.exe`、支持 `-czf` 的 `tar.exe`、Go（版本满足所选 tag 的 `go.mod`），以及满足该 tag 的 `package.json` 的 Node 和**完全一致**的 pnpm。当前为 Go 1.25.1+、Node `^22.22.3 || ^24.15.0 || >=26.0.0`、pnpm 11.28.9。所有命令须在普通终端运行；受限沙箱可能拒绝 Nuxt 子进程和 pnpm 的文件链接。脚本不安装工具链。

服务器需要 Ubuntu、正在运行的 systemd、Bash、GNU tar/coreutils、curl、flock、受支持的 Node（当前范围同上）和与 `TARGET_ARCH` 对应的 CPU：`amd64` = x86_64，`arm64` = aarch64。需要已经存在的非 root `SERVICE_USER`，其账号和目录允许 systemd 服务访问安装目录。Node 应位于系统目录，例如 `/usr/bin/node`，不能依赖 nvm、交互式 shell 或用户家目录。`ProtectHome=true` 会隐藏家目录。

事先准备数据库、数据库角色及 CLI 创建的应用账号；脚本仅运行现有 `api migrate`。数据库角色需有现有 schema 的迁移权限，数据库应可从服务器访问，生产连接串应使用适当的 TLS 校验。安装目录限定为 `/opt/<name>` 或 `/srv/<name>`，其已有目录必须由 root 拥有且不可由组或其他用户写入。服务运行账号不可写安装目录。每台机器仅管理一套固定名称的 Mars 服务。首次使用前确认没有同名的其他服务。

SSH 用户需要可使用指定密钥非交互登录，并有执行 `sudo -n /bin/bash /tmp/mars-deploy-*/deploy-remote.sh ...` 所需的非交互 sudo 权限。这是能够安装 systemd 服务和运行上传程序的管理员权限；只授予可信部署账号。脚本统一在一次 `sudo -n /bin/bash` 中完成远程系统操作，服务及迁移由 systemd 以 `SERVICE_USER` 运行，不依赖 sudo 保留环境变量。

先通过可信渠道核对服务器 SSH 主机密钥指纹，再将对应密钥写入 `SSH_KNOWN_HOSTS` 指定的本地文件。自定义 SSH 端口的条目应使用 `[host]:port` 格式。可以用 `ssh-keyscan` 收集候选密钥，但必须另外核实指纹；它本身不能证明服务器身份。部署始终启用 `StrictHostKeyChecking=yes`、`BatchMode=yes` 和 `IdentitiesOnly=yes`，不会自动接受新密钥。需要无交互可用的密钥；脚本不继承 SSH agent 环境。主机参数支持 DNS 名或 IPv4，不支持 IPv6 字面量。

已有 HTTPS 代理应转发到 `127.0.0.1:<NITRO_PORT>`，保留正确外部 Host、覆盖协议头为 HTTPS，并按 ADR 0002 追加实际对端 IP。浏览器的 `/api/**` 继续由 Nuxt 反代 Go；不要让外部代理绕过 Nuxt 直达 Go。Go 和 Nuxt 均强制绑定 `127.0.0.1`，不对公网开放。服务器要能解析并访问 `PUBLIC_ORIGIN`，现有证书链应被 curl 信任。脚本不会关闭 TLS 校验或修改防火墙。

## 本地配置

```powershell
Copy-Item .env.deploy.example .env.deploy.local
# 用编辑器填写 .env.deploy.local；不要把实际内容贴进日志或命令行。
```

所有服务器地址、路径和生产运行值都来自该文件；它被 `.gitignore` 忽略，只有 `.env.deploy.example` 模板被放行。请用本机 ACL 将本地文件和私钥限制为本人可读，勿在共享目录保存。`-EnvFile` 可指向另一个受保护文件；相对路径以及模板中的相对本地文件路径均从仓库根目录解析。不要将真实配置放在 `*.example` 文件中。

配置格式刻意简单：每行 `KEY=字面值`，空行和整行注释可用。键不可重复，不支持 `export`、引号解包、变量展开、命令执行、多行、行尾注释或前后空格剥离；例如 `$`、`#`、`=` 和引号在值内是普通字符。URL 中用户名和密码的保留字符需按 URL 规则编码。只接受模板列出的键，错误信息不打印值。不要在值外添加单引号或双引号。

| 配置 | 含义 |
| --- | --- |
| `SSH_HOST`, `SSH_USER`, `SSH_PORT` | 部署连接；端口 1–65535 |
| `SSH_KEY_PATH`, `SSH_KNOWN_HOSTS` | 本地私钥与已核实主机密钥文件；路径可含空格 |
| `TARGET_ARCH` | Go 的 Linux 目标：`amd64` 或 `arm64`；远端再次核对 CPU |
| `INSTALL_DIR`, `SERVICE_USER`, `NODE_PATH` | 系统安装根目录、已有服务账号、系统 Node 绝对路径 |
| `PUBLIC_ORIGIN` | HTTPS 站点 origin，无路径或尾斜杠，用于上线验证 |
| `DEPLOY_VERIFY_PUBLIC` | `true`（默认，包括未填写时）验证公开 HTTPS；`false` 仅跳过最后两项公开 HTTPS 探针 |
| `APP_ENV`, `COOKIE_SECURE`, `COOKIE_NAME` | 固定要求 `prod`、`true`、`__Host-` 开头；不允许不安全生产配置 |
| `APP_ADDR`, `TRUSTED_PROXIES` | Go 的 `127.0.0.1:<port>` 和精确的 `127.0.0.1` Nitro 对端 |
| `POSTGRES_URL` 及其他 API 键 | 生产数据库、会话、日志、限流与 RSS 参数；详见 `.env.example` |
| `NODE_ENV`, `NITRO_HOST`, `NITRO_PORT` | `production`、`127.0.0.1` 和 Nuxt 端口；端口不能与 Go 相同 |
| `NUXT_API_ORIGIN` | 运行时反代目标，必须等于 `http://` 加 `APP_ADDR` |
| `NUXT_TRUSTED_PROXIES` | 可信的已有外层代理精确 IP，逗号分隔；不能使用网段或通配符 |

生产运行值不注入构建进程：脚本清理子进程继承环境，仅保留 Windows 工具链所需变量及明确的构建参数。`API_ORIGIN` 是 Nuxt 构建期参数，不用于本部署；运行时始终由私有 `NUXT_API_ORIGIN` 覆盖。API 和 Nuxt 环境分开，Nuxt 不会收到数据库连接串。

## 执行

先按 git 工作流完成发布，确保本地 `main` 和目标 tag 已更新，并自行核实 tag 的来源。脚本不 fetch、不切换分支、不改 tag：它要求精确的本地 `refs/tags/vX.Y.Z`，并确认其提交已在本地 `main` 历史中。此检查不替代签名验证或发布审批。

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\deploy.ps1 -Tag v0.2.0
# 可选：-EnvFile C:/private/mars.env
```

脚本解析一次 tag 为提交 SHA，使用 `git archive --output=<file>` 导出该提交，构建源码不受当前分支或工作区未提交文件影响，也不复制 `.env.local`。归档以文件传给 tar，避免 PowerShell 5.1 的二进制 stdout 文本转换。导出若含非模板 `.env` 文件会拒绝构建。pnpm 使用 tag 的固定版本及 `--frozen-lockfile`，Go 使用 `GOOS=linux`、所选 `GOARCH`、`CGO_ENABLED=0`，并注入 tag 版本、关闭工作区 VCS 信息。相同 tag 固定源码与依赖锁文件；不同工具链/平台仍可能产生不同字节，不承诺逐字节可复现。

Nuxt 在 Windows 上构建 `node-server` 产物。当前依赖应提供可移植的 Node 输出；若将来新增原生 `.node` 扩展，脚本会拒绝上传，需另行设计 Linux 构建。远端也拒绝包含符号链接、设备或越界路径的产物。不会在服务器执行 pnpm install，也不上传整个仓库或构建依赖。

产物只有 `api`、`web/` 和 tag/SHA 清单。运行配置通过 SSH stdin 分别传输，不写入本地产物包或命令参数；远端 staging 为 0700，配置文件为 0600。进入安装目录后配置归 root 所有、0600；systemd 在降权启动服务前读取，不用 shell source/eval。部署进程捕获并隐藏外部命令输出，失败返回非零，只报告失败命令和退出码，避免凭据随工具输出进入终端。

远端持有安装目录锁，校验 SHA-256、清单、`api version`、Node 与 CPU；将每次部署放入独立的 `releases/<tag>-<sha>-<id>/`，使用该 release 的环境执行迁移。成功后安装两个 unit、原子替换 `current` 链接、enable 并 restart。unit 启用 `NoNewPrivileges`、`PrivateTmp`、只读文件系统和受限 home。健康检查通过后，脚本自动保留最近 5 个 release（以及 `current` 与 `previous`），清理更早的旧版本目录以避免磁盘与旧配置堆积。

验证包含：两个 unit active、Go `/healthz` 的 tag 版本、Go `/readyz`、Nuxt `/login`、Nuxt `/api/auth/me` 未登录时的 401，以及默认启用的 HTTPS 域名对应登录页和 API 401。本地与公开健康探针均有单次超时和有限重试（公开 HTTPS 探针最多重试 5 次、单次超时 20 秒）。公开探针只验证现有代理路径可用，不证明 CDN 后端版本；Go 本地探针负责核对部署版本。成功退出码为 0，任一步失败为 1。

若已明确选择先完成应用部署、稍后自行配置 DNS/HTTPS，可在忽略的本地部署配置中设置 `DEPLOY_VERIFY_PUBLIC=false`。它只跳过最后两项公开 HTTPS 探针，服务状态、版本、数据库 readiness、Nuxt 页面和内部 API 反代仍必须全部通过。成功消息会明确标注 `local services only; public HTTPS verification skipped`，不代表公网或 HTTPS 已可用；生产安全 Cookie、loopback 绑定和 HTTPS origin 配置仍保持强制。DNS/HTTPS 就绪后恢复 `true` 并重新部署验证。该值只接受小写字面值 `true` / `false`。

## 补齐 DNS 与 Nginx HTTPS

先将站点 DNS 的 A 记录指向实际服务器 IPv4；仅在服务器具备可达 IPv6 时配置对应 AAAA，删除指向其他主机或不可达 IPv6 的旧记录。确认域名解析正确、TCP 443 可从公网访问，并通过已有的证书管理方式签发和续期证书；DNS、TLS 证书及防火墙配置都不由部署脚本完成。

下面仅为新增站点的 Nginx HTTPS 示例：保留现有站点，在现有配置布局中单独添加或调整本域名的 server 块，不覆盖其他配置。将域名与证书路径替换为实际值；若自定义了 `NITRO_PORT`，同步修改 `proxy_pass` 的端口。

```nginx
server {
    listen 443 ssl;
    server_name example.com;

    ssl_certificate /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:3000;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 310s;
    }
}
```

全部路径（包括 `/api/`）都交给 Nuxt；310 秒读取超时留出应用内部 300 秒反代截止时间的余量。同机 Nginx 通过 IPv4 loopback 连接时，确保 `NUXT_TRUSTED_PROXIES` 包含 `127.0.0.1`；多层代理按 ADR 0002 配置精确可信地址。应用仍保持 loopback 绑定和生产 Secure Cookie。

先运行 `sudo nginx -t`；仅在检查成功后运行 `sudo systemctl reload nginx`。确认公开 `https://example.com/login` 可正常访问，且未登录请求 `https://example.com/api/auth/me` 返回 401。随后将忽略的本地部署配置中的 `PUBLIC_ORIGIN` 对齐实际 HTTPS origin，设置 `DEPLOY_VERIFY_PUBLIC=true`，使用同一已发布 tag 重新运行部署命令，直到显示本地服务与公开 HTTPS 均已验证。

## 故障、回滚和迁移边界

部署前先备份数据库，审查迁移兼容性，并安排必要的维护窗口。迁移时旧进程可能仍在处理请求；不向后兼容的迁移需要运维先停流量/服务，不能依赖本脚本实现零停机。迁移失败不会切换 `current`，但数据库可能已应用前面的迁移；不要推断失败意味着数据库完全未变。迁移输出仅留在新 release 的 root-only `migrate.log`，必要时用 sudo 在受保护终端查看，避免分享包含连接信息的日志。

激活后健康失败会返回非零，并保留新 `current` 供排查；不会擅自回滚数据库。用 `sudo systemctl status mars-api mars-web` 和有权限的 journal 查看运行问题；日志应保密。构建期失败不会连接服务器；上传完成后尝试删除随机 staging，本机构建缓存总在 finally 中尝试清理：使用 Node 的递归删除处理 Windows 长路径和依赖目录链接，仅允许删除仓库 `.cache/deploy-<32位ID>` 的精确绝对路径，且不接受清理根目录本身为 junction/symlink。清理失败仅警告并保留路径，不会掩盖部署的成功或原始失败；按警告核实完整路径后人工清理。断电或强杀可能留下 `.cache/deploy-*` 和 `/tmp/mars-deploy-*`，人工核实完整路径后清理；staging 可能含生产配置。失败 release 保留供诊断。

仅当数据库 schema 与旧程序兼容时，才可回滚应用。最直接的方式是使用旧 tag 和合适的生产配置重新运行脚本；它会再次执行向前迁移，**不会执行 Down**。若需复用保留的本机 release，先查看当前 release 下 `previous-release.txt`，确认它位于本安装目录的 `releases/` 且配置仍适用，再由管理员将 `current` 原子链接到该目录，恢复该 release 中保留的两个 `.service` 文件到 `/etc/systemd/system/`，执行 `systemctl daemon-reload` 与 `systemctl restart mars-api mars-web`，并重新执行上面的本地与公开探针。不要将 `previous-release.txt` 当成待执行的 shell 文件。旧 release 保存旧配置，也可能保存旧凭据；轮换后须更新/淘汰对应版本。数据库降级或备份恢复是单独的人工操作，需先确认数据损失及兼容性，脚本不自动执行。

## 离线验证

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\deploy.Tests.ps1
# 在具备 Bash 的普通终端中检查远端脚本语法：
bash -n scripts/deploy-remote.sh
```

测试覆盖字面值解析、危险配置拒绝、双层 shell 引号、systemd 环境转义、PS5.1 的 native 非零退出和环境隔离，以及全 mock 的成功/构建失败/远端失败流程。mock 不访问 SSH、数据库或 systemd。它不替代在专用测试服务器上进行的真实部署演练；执行真实部署需单独授权。
