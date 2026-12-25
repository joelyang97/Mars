# 容器镜像发布

指向 `dev` 或 `main` 的 PR，以及这两个分支上的更新，都会运行 GitHub Actions `CI`。`Go checks` 使用临时 PostgreSQL 执行构建、单元与数据库测试、`go vet`。`Web checks` 使用工作区锁定的 pnpm 执行严格类型检查、代理与记账单测及 SSR 回归。仓库已在 `dev` 的 `protect-dev` ruleset 中将这两个检查设为必需的合并条件（Bypass list 留空，配合 Auto-merge 在 CI 通过后自动以 Merge commit 合入）。

按 [Git 工作流](git工作流说明.md) 将 release 或 hotfix 合入 `main`，在对应的 `main` 提交上推送新的 `vX.Y.Z` tag。`Publish images` 校验 tag 和提交，重跑 CI，构建以下 `linux/amd64` 镜像。

| 镜像 | 运行入口 |
| --- | --- |
| `ghcr.io/joelyang97/mars-api:vX.Y.Z` | `api serve`。同一镜像可执行 `api migrate` 和账号管理命令。 |
| `ghcr.io/joelyang97/mars-web:vX.Y.Z` | Nitro 的 `server/index.mjs`。用 `NUXT_API_ORIGIN` 配置 API 的内部地址。 |

发布前用临时 Compose 环境迁移数据库，检查 API 探针、登录页、匿名请求、同源登录、会话 Cookie 和首页 SSR。测试后的镜像归档交给发布任务。发布任务直接使用仓库的 `GITHUB_TOKEN`。如果 GHCR 中已有同名包，需在包的 Actions 访问设置中给本仓库写入权限。镜像可见性和拉取权限在 GHCR 包设置中管理。

两个镜像都经过 GHCR 验证后，Actions 摘要和产物中的 `mars-images.json` 会列出 Git tag、提交 SHA 和镜像 digest。部署时保存这份清单，成对按 digest 拉取。遇到部分推送成功时，在镜像归档保留的 14 天内对原运行选择 **Re-run failed jobs**，复用已验收的归档。若远端同版本标签指向其他镜像，发布任务会停止。

## 自动部署到 Linux

`Publish images` 在两个镜像都验证并上传清单后，直接调用 `Deploy production`。这样，同一次发布使用 `GITHUB_TOKEN` 推送镜像后，就能把该次生成的清单交给部署。`production` 环境配置审批时，部署在审批后继续。

### 首次配置

准备一台 `amd64` Linux 主机，安装 Docker Engine、Docker Compose v2.30 或以上、OpenSSH Server、Bash、`curl`、`jq` 和 `flock`。部署工作流使用带 `self-hosted`、`linux` 和 `mars-production` 标签的自托管 GitHub Actions Runner。该 Runner 需要能通过 SSH 连接部署主机，以传送 `mars-images.json`。数据库和 HTTPS 反向代理继续由主机运维。

用管理员权限从可信的仓库版本安装部署入口和 Compose 文件。

```bash
sudo install -d -o root -g root -m 0700 \
  /etc/mars-containers /etc/mars-containers/docker /overlay/mars-state
sudo install -o root -g root -m 0755 scripts/deploy-containers.sh /usr/local/sbin/mars-deploy-containers
sudo install -o root -g root -m 0600 deploy/compose.production.yml /etc/mars-containers/compose.yml
```

- 在主机上用 `sudoedit` 创建 `/etc/mars-containers/api.env`，设置 `POSTGRES_URL` 及所需 API 参数。Compose 按原样读取 `KEY=value`，连接串中的保留字符按 URL 规则编码。文件归 root 所有，权限为 `0600`。
- 在 `/etc/mars-containers/public-origin` 写入站点 HTTPS 来源，例如 `https://mars.example.com`。使用标准 HTTPS 端口，省略路径和尾斜杠。API 和 Web 容器使用 Linux 主机网络，仅监听 `127.0.0.1:8080` 和 `127.0.0.1:3000`。现有 HTTPS 代理将全部请求转给 Web 的 `127.0.0.1:3000`。首次部署前确认两个端口可用。
- 私有 GHCR 包需要主机持有有权拉取两个包的只读凭据。由管理员安全地通过 `sudo docker --config /etc/mars-containers/docker login ghcr.io --username <用户名> --password-stdin` 登录，并保持 Docker 配置只有 root 可读。公开镜像可直接拉取。
- 使用专用 SSH 账号，例如 `mars-deploy`，并为 Actions 生成专用密钥。将该密钥的公钥配置为下方的强制命令，配合 `visudo` 安装对应 sudo 规则。部署账号只需执行这一个固定入口。

`authorized_keys` 条目

```text
restrict,command="/usr/bin/sudo -n /usr/local/sbin/mars-deploy-containers" ssh-ed25519 <Actions 公钥>
```

`sudoers` 条目

```text
mars-deploy ALL=(root) NOPASSWD: /usr/local/sbin/mars-deploy-containers ""
```

在 GitHub 仓库创建 `production` 环境，填入以下变量和密钥，并确认部署 Runner 已上线且可为本仓库接单。将环境限定为 `v*` 标签，并用仓库 ruleset 限定正式标签的创建权限。需要人工批准上线时，在环境中配置审批人。

| GitHub 环境配置 | 值 |
| --- | --- |
| 变量 `DEPLOY_HOST`、`DEPLOY_USER` | 服务器 DNS 名或 IPv4、专用 SSH 账号 |
| 变量 `DEPLOY_PORT` | SSH 端口，默认 `22` |
| 密钥 `DEPLOY_SSH_KEY` | 专用 SSH 私钥 |
| 密钥 `DEPLOY_SSH_KNOWN_HOSTS` | 经独立核实的服务器主机密钥。自定义端口用 `[host]:port` 条目。 |

### DNS 与 HTTPS 反向代理

将站点 DNS 指向部署主机，确保证书有效、TCP 443 可从公网访问，并让反向代理将全部路径转发到 Web。以下是同机 Nginx 示例。将域名和证书路径替换为实际值。

```nginx
server {
    listen 443 ssl;
    server_name example.com;

    ssl_certificate /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:3000;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-Host $http_host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 310s;
    }
}
```

Nginx 将外部 Host、HTTPS 协议和实际对端地址转给 Nuxt。310 秒读取超时为应用内部 300 秒的代理截止时间留出余量。可信代理与会话边界见 [ADR 0002](adr/0002-proxy-and-session-boundaries.md)。

运行 `sudo nginx -t`，检查通过后执行 `sudo systemctl reload nginx`。确认 HTTPS 域名与主机上的 `/etc/mars-containers/public-origin` 一致。上线验收会从主机通过该域名访问登录页及匿名 API。

### 上线验收与失败处理

服务器串行处理请求，按 digest 拉取两个镜像并核对镜像的版本、Git 提交和仓库来源。迁移成功后，Compose 更新 API 和 Web。部署通过本地 API 版本与数据库 readiness、本地和公开 HTTPS 的登录页与匿名 API 检查后，记录为当前健康版本。

自动部署要求新增迁移与上一版应用兼容。迁移失败会保留正在运行的服务。切换后健康检查失败时，脚本尝试恢复上一次健康的两个镜像，数据库 schema 保留在迁移后的状态。首次部署失败则停止这一套 Compose 服务。迁移、切换和恢复日志留在主机 `/overlay/mars-state/`，由管理员查看。

运行中断可通过 **Re-run failed jobs** 重试同一发布。服务器拒绝低于已请求版本的自动部署，发布后需要回退时通过新的 hotfix 版本交付兼容代码。部署依赖的主机脚本或 Compose 定义变更时，由管理员重新安装对应文件。

## 本地容器验收

以下命令在仓库根目录运行，需要 Docker、Compose v2、Bash、curl、jq 和 OpenSSL。

```bash
docker build --platform linux/amd64 -f services/api/Dockerfile -t mars-api:dev .
docker build --platform linux/amd64 -f apps/web/Dockerfile -t mars-web:dev .
API_IMAGE=mars-api:dev WEB_IMAGE=mars-web:dev bash scripts/container-smoke.sh dev
```
