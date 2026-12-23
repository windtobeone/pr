# NetOps Bastion 双端容器化部署指南

本文档说明如何在 **甲骨文 VPS（公网入口）** 与 **公司内网 Linux 主机（设备管理执行端）** 上容器化部署 NetOps Bastion，实现：
- **公司内网直连**：通过内置双监听 HTTPS（如 `https://<内网IP>:9443`）低延迟访问；
- **家里 / 公网远程访问**：通过内网 `frpc`（TLS 反向隧道）穿透至甲骨文 VPS（`frps` + `Caddy` 自动签发 HTTPS/WSS 证书）。

---

## 一、 端口与网络规划

| 节点 | 运行容器 | 监听/放行端口 | 说明 |
| :--- | :--- | :--- | :--- |
| **甲骨文 VPS** | `netops-frps` + `netops-caddy`（或宿主机既有 `Nginx`） | 公网入站 `TCP 80, 443, 7000` | `80/443` 用于证书签发与公网 HTTPS/WSS 访问；`7000` 用于接收内网 `frpc` TLS 隧道（`18080` 仅对内部反代可见，不暴露公网） |
| **公司内网主机** | `netops-web` + `netops-frpc` | `127.0.0.1:8080`（给 `frpc`）<br>`0.0.0.0:9443`（内网直连 HTTPS） | 采用 `network_mode: host`，共享宿主机内网路由与 DNS，避免 Docker 默认网段与企业内网冲突（端口 `9443` 亦可按需调整以避开宿主机既有端口） |

---

## 二、 甲骨文 VPS 端部署

### 1. 环境预检、域名解析与防火墙放行

1. **端口与多网卡预检（决定采用 Caddy 还是复用宿主机 Nginx）**：
   ```bash
   # 检查 80 / 443 / 7000 是否已被宿主机其他服务（如 Nginx、xray 等）占用
   ss -tlnp | grep -E ':(80|443|7000)\b'

   # 若 VPS 挂载了多张网卡 / 多个公网 IP，检查网卡内网 IP 与策略路由规则
   ip -4 -o addr show
   ip rule show
   ```
   - 若 `80/443` **均空闲**：使用 **2.2 模式一（`frps` + `Caddy`）**。
   - 若 `80/443` **已被宿主机既有 Nginx（或其他站点/代理）占用**：切勿强行用 Caddy 抢占 `80/443`，请使用 **2.3 模式二（宿主机 Nginx 共存模式）**，与现有业务零冲突共存。
2. **DNS 解析**：在域名服务商处添加 `A` 记录，将域名（如 `bastion.example.com`）解析到甲骨文 VPS 目标网卡对应的公网 IP，并用 `getent hosts <你的域名>` 确认生效。
3. **OCI 安全列表（Security List）**：在甲骨文控制台对应 VCN 子网的 Ingress Rules 中放行：
   - `TCP 80`（来源 `0.0.0.0/0`，ACME HTTP-01 证书校验）
   - `TCP 443`（来源 `0.0.0.0/0`，公网 HTTPS / WSS 访问）
   - `TCP 7000`（来源 `0.0.0.0/0`；公司主机经 NAT 公网地址池出网 IP 会变化，勿绑死单个来源 IP）
4. **VPS 操作系统防火墙**（Oracle Linux / Ubuntu 常见默认拦截）：
   ```bash
   # 若使用单网卡默认 ufw：
   sudo ufw allow 80/tcp
   sudo ufw allow 443/tcp
   sudo ufw allow 7000/tcp
   sudo ufw reload

   # 若为多网卡精细化 ufw 规则（如副网卡 enp1s0 绑定内网 IP 10.0.1.146）：
   sudo ufw allow in on enp1s0 to 10.0.1.146 port 7000 proto tcp comment 'NetOps frps TLS tunnel'
   sudo ufw reload

   # 若使用原生 iptables（OCI Ubuntu 默认镜像常见带有前置 REJECT 规则）：
   sudo iptables -L INPUT -n --line-numbers
   # 确认未在放行或 Docker 规则之前 REJECT 80/443/7000
   ```

### 2. 模式一：纯净 VPS 编排（`frps` + `Caddy` 自动证书）

适用于 `80/443` 完全空闲的独立 VPS。参考仓库模板：[deploy/vps/docker-compose.yml](../deploy/vps/docker-compose.yml)、[deploy/vps/frps.toml.example](../deploy/vps/frps.toml.example)、[deploy/vps/Caddyfile.example](../deploy/vps/Caddyfile.example)。

1. 生成强随机 `frp` 认证 Token（内网 `frpc.toml` 需保持一致）：
   ```bash
   openssl rand -hex 24
   ```
2. 在 VPS 部署目录（如 `/opt/netops-vps` 或 `deploy/vps/`）准备好 `docker-compose.yml`、`frps.toml` 与 `Caddyfile`：
   - `frps.toml`：
     ```toml
     bindPort = 7000

     auth.method = "token"
     auth.token = "替换为上面生成的随机Token"

     transport.tls.force = true
     transport.maxPoolCount = 10
     ```
   - `Caddyfile`（替换首行为实际域名）：
     ```caddyfile
     bastion.example.com {
     	encode gzip

     	header {
     		Strict-Transport-Security "max-age=31536000; includeSubDomains"
     		X-Content-Type-Options "nosniff"
     		X-Frame-Options "DENY"
     		Referrer-Policy "same-origin"
     	}

     	reverse_proxy frps:18080 {
     		header_up Host {host}
     		header_up X-Real-IP {remote_host}
     		header_up X-Forwarded-Proto {scheme}
     	}
     }
     ```
3. 启动服务并检查证书签发日志：
   ```bash
   docker compose up -d
   docker compose logs -f caddy frps
   ```

### 3. 模式二：宿主机既有 Nginx 共存模式（含多网卡策略路由场景）

适用于以下场景：
- 宿主机 `80/443` 已被现有 Nginx（承载其他站点）或其他代理服务（如 `xray` 等）占用；
- 或 VPS 挂载了多张网卡 / 多个公网 IP 并配置了源地址策略路由（如 `ip rule` 中存在 `from <副网卡内网IP> lookup <table>`）。

> **多网卡关键避坑说明**：
> 若 `frps` 运行在默认 Docker bridge 网络并通过端口映射监听副网卡（如 `10.0.1.146:7000`），当外部 `frpc` 连入时，容器回包源地址在路由阶段仍为容器内网 `172.x.x.x`，无法命中 `from <副网卡IP> lookup <table>` 的策略路由表，回包可能误走主网卡默认网关并被 OCI VNIC 丢弃。
> 因此共存模式采用 [deploy/vps/docker-compose.nginx.yml](../deploy/vps/docker-compose.nginx.yml) 中的 `network_mode: host`，并在 `frps.toml` 中显式配置 `bindAddr`（绑定目标网卡 IP）与 `proxyBindAddr = "127.0.0.1"`（仅对本机回环暴露 `18080`，防止公网绕过 Nginx TLS 直连）。同时该模式下 `ufw` / `iptables INPUT` 规则可直接生效。

参考仓库模板：[deploy/vps/docker-compose.nginx.yml](../deploy/vps/docker-compose.nginx.yml)、[deploy/vps/frps.nginx.toml.example](../deploy/vps/frps.nginx.toml.example)、[deploy/vps/nginx-netops.conf.example](../deploy/vps/nginx-netops.conf.example)。

1. 生成强随机 `frp` Token 并创建 `deploy/vps/frps.toml`：
   ```bash
   cd /root/pr/deploy/vps
   cp frps.nginx.toml.example frps.toml
   chmod 600 frps.toml
   openssl rand -hex 24
   ```
   编辑 `frps.toml`：
   - `bindAddr`：单网卡填 `"0.0.0.0"`；多网卡/多公网 IP 填域名所在网卡的内网 IP（例如 `"10.0.1.146"`）。
   - `proxyBindAddr = "127.0.0.1"`（必须保留，确保 `18080` 仅限本机 Nginx 访问）。
   - `auth.token`：填入上面生成的强随机 Token。
2. 仅启动 `frps` 容器：
   ```bash
   docker compose -f docker-compose.nginx.yml up -d
   docker compose -f docker-compose.nginx.yml ps
   ss -tlnp | grep -E ':(7000|18080)\b'
   ```
   确认 `7000` 已监听在目标地址，且内网 `frpc` 未上线前 `18080` 暂未监听（`frpc` 成功建立代理后 `frps` 会自动监听 `127.0.0.1:18080`）。
3. 配置宿主机 Nginx 站点与 HTTPS 证书：
   - 若全局 `/etc/nginx/nginx.conf` 或 `/etc/nginx/conf.d/*.conf` 尚未包含 `map $http_upgrade $connection_upgrade`，请先创建 `/etc/nginx/conf.d/websocket.conf`：
     ```nginx
     map $http_upgrade $connection_upgrade {
         default upgrade;
         ''      close;
     }
     ```
   - 基于 [deploy/vps/nginx-netops.conf.example](../deploy/vps/nginx-netops.conf.example) 创建站点配置 `/etc/nginx/sites-available/netops-bastion` 并软链至 `/etc/nginx/sites-enabled/`：
     - 多网卡机器需将 `listen 80;` / `listen 443 ssl http2;` 改为对应网卡内网 IP（如 `listen 10.0.1.146:80;` 与 `listen 10.0.1.146:443 ssl http2;`），避免与另一张网卡上的服务冲突；
     - 证书路径：若已有覆盖该域名的通配符证书（如 `/root/cert/example.com/fullchain.pem`）可直接复用；若为独立新域名，可先仅开启 80 端口 `/.well-known/acme-challenge/` 后使用 `certbot` / `acme.sh` 签发；
     - 必须保留 `proxy_http_version 1.1`、`Upgrade` / `Connection $connection_upgrade`、`proxy_buffering off` 及 `proxy_read_timeout 86400s` / `proxy_send_timeout 86400s`，防止 SSH/Telnet WebSocket 终端在空闲 60 秒后被 Nginx 断开；
     - 必须保留 `X-Real-IP`、`X-Forwarded-For`、`X-Forwarded-Proto`，确保后端正确识别 `HTTPS`（自动启用 `Secure` Cookie）与记录审计真实公网来源 IP。
4. 校验并平滑重载 Nginx：
   ```bash
   sudo nginx -t && sudo systemctl reload nginx
   ```

### 4. 网关限流与 Fail2ban 自动封禁加固（Nginx 模式推荐）

虽然 `netops-web` 后端已内置每 IP 5 分钟 5 次失败锁定（429），但该校验位于公司内网主机内存中；若在甲骨文 VPS 侧的 Nginx + Fail2ban 增加前置防护，可将高频爆破与漏洞扫描直接拦截在公网入口，避免无效流量穿透 `frp` 隧道消耗内网资源。

参考仓库模板：[deploy/vps/nginx-netops.conf.example](../deploy/vps/nginx-netops.conf.example)、[deploy/vps/fail2ban-netops-auth.filter.example](../deploy/vps/fail2ban-netops-auth.filter.example)、[deploy/vps/fail2ban-netops-scan.filter.example](../deploy/vps/fail2ban-netops-scan.filter.example)、[deploy/vps/fail2ban-netops.jail.example](../deploy/vps/fail2ban-netops.jail.example)。

1. **Nginx 侧配置登录限流与扫描阻断**：
   - 创建 `/etc/nginx/conf.d/netops_limits.conf` 定义限流区：
     ```nginx
     limit_req_zone $binary_remote_addr zone=netops_login:10m rate=10r/m;
     ```
   - 按 [deploy/vps/nginx-netops.conf.example](../deploy/vps/nginx-netops.conf.example) 配置站点：
     - 对 `location ~ ^/api/v1/auth/login(?:/totp)?$` 启用 `limit_req zone=netops_login burst=5 nodelay;`、`limit_req_status 429;` 与 `error_page 429 =429 @netops_rate_limited;`（`rate=10r/m` + `burst=5` 可兼容开启 2FA 后一次登录连续请求 `/login` 与 `/login/totp` 的正常行为，触发限流时返回标准 JSON `{"code":"RATE_LIMITED","error":"请求过于频繁，请稍后再试"}`，且不误限 `/api/v1/auth/status`）；
     - 在 `location /` 之前对 `/.git`、`/.env`、`.php`/`.asp`/`.sql`、`wp-login.php`、`phpmyadmin`、`actuator` 等常见扫描路径直接 `return 444;`。
2. **Fail2ban 精确封禁（避坑要点）**：
   - **禁止全站无差别匹配 `401`**：普通接口在 JWT 过期刷新时可能正常返回 `401`，因此 `netops-auth` 仅匹配 `POST /api/v1/auth/login` 与 `POST /api/v1/auth/login/totp` 的 `401`/`429`；`netops-scan` 仅匹配恶意路径触发的 `444`。
   - **显式覆盖默认参数**：`jail.d/defaults-debian.conf` 常设 `backend = systemd`，且 `jail.local` `[DEFAULT]` 可能设较长统计窗口（如 `1d`）。因此必须在 jail 中显式配置 `backend = auto`、`findtime = 10m`、`maxretry = 3`、`bantime = 30m`。
   - **仅封 `port = http,https`**：切勿在该 jail 使用 `allports` 封禁动作，防止公司共享出口 IP 触发封禁后连带切断 `TCP 7000` 的 `frpc` 隧道。
3. **部署并验证 Fail2ban**：
   ```bash
   sudo cp /root/pr/deploy/vps/fail2ban-netops-auth.filter.example /etc/fail2ban/filter.d/netops-auth.conf
   sudo cp /root/pr/deploy/vps/fail2ban-netops-scan.filter.example /etc/fail2ban/filter.d/netops-scan.conf
   sudo cp /root/pr/deploy/vps/fail2ban-netops.jail.example /etc/fail2ban/jail.d/netops-bastion.conf
   sudo systemctl reload fail2ban
   sudo fail2ban-client status netops-auth
   sudo fail2ban-client status netops-scan
   ```

---

## 三、 公司内网 Linux 生产机一键部署（免拉取源码，基于 GitHub 构建产物）

当推送版本标签（如 `git tag v1.0.0 && git push origin v1.0.0`）或手动在 GitHub Actions 运行 **Release & Multi-Arch Build**（[release.yml](../.github/workflows/release.yml)）后，CI 会自动构建并发布两套产物到公开仓库 `windtobeone/pr`：
- **GHCR 多架构镜像**：`ghcr.io/windtobeone/pr:vX.Y.Z` / `:latest`（`amd64` + `arm64`）
- **GitHub Release 裸机二进制包与一键脚本**：`netops-bastion-vX.Y.Z-linux-<arch>.tar.gz`、`SHA256SUMS.txt`、`docker-compose.ghcr.yml`、`install-docker.sh`、`install-host.sh`

生产机**无需 `git clone` 仓库代码**，按需求选择 **Docker 部署** 或 **主机原生 `systemd` 部署** 执行一条命令即可。

### 方式 A：生产机 Docker 一键部署 / 升级

适合已安装 Docker 与 Docker Compose v2 的生产主机：

1. **仅内网直连部署**（默认开启本机 `:9443` 自签 HTTPS，数据保存在 `/opt/netops-bastion/data`）：
   ```bash
   curl -fsSL https://github.com/windtobeone/pr/releases/latest/download/install-docker.sh | sudo bash
   ```
2. **同时开启 `frpc` 公网穿透**（传入 `FRP_SERVER` 与 `FRP_TOKEN` 即可自动生成 `frpc.toml` 并启用 Compose `--profile frp`）：
   ```bash
   curl -fsSL https://github.com/windtobeone/pr/releases/latest/download/install-docker.sh | \
     sudo FRP_SERVER=161.153.100.87 FRP_PORT=7000 FRP_TOKEN="你的frpToken" bash
   ```
3. **保留旧测试/历史数据迁移部署**（将旧 `data/` 拷入并自动保持 `APP_MASTER_KEY` 留空以继续沿用原 `.master.key` 解密设备密码）：
   ```bash
   curl -fsSL https://github.com/windtobeone/pr/releases/latest/download/install-docker.sh | \
     sudo MIGRATE_DATA_DIR=/root/pr/deploy/intranet/data bash
   ```
   > **升级说明**：后续新版本发布后，在生产机直接重跑同一条安装命令（或指定 `NETOPS_VERSION=v1.0.1`），脚本会自动拉取新镜像重启容器，**且绝不覆盖已有 `.env`、`frpc.toml` 与 `.master.key`**。

### 方式 B：生产机主机原生 `systemd` 一键部署 / 升级（无需 Docker）

得益于后端 `CGO_ENABLED=0` 与前端静态资源内嵌，生产机无需安装 Docker、Go 或 Node.js：

1. **一键安装并启动 `netops-bastion.service`**（自动校验 `SHA256SUMS.txt`、创建低权限 `netops` 系统账号、收紧 `.env` 与 `data/` 权限）：
   ```bash
   curl -fsSL https://github.com/windtobeone/pr/releases/latest/download/install-host.sh | sudo bash
   ```
2. **可选参数（按需通过 `sudo KEY=VAL bash` 传入）**：
   - `WITH_FRP=true FRP_SERVER=161.153.100.87 FRP_TOKEN="你的frpToken"`：同步安装官方 `frpc` 二进制并托管为 `netops-frpc.service`；
   - `MIGRATE_DATA_DIR=/path/to/old/data`：迁移旧库 `netops.db` 与 `.master.key`（自动 `chown netops:netops` 与 `chmod 600`/`700`）；
   - `NETOPS_VERSION=v1.0.0`：指定安装特定 Release 版本；
   - `GH_PROXY=https://你的GitHub加速前缀/`：内网访问 GitHub 较慢时指定下载代理；
   - `LOCAL_TAR=/tmp/netops-bastion-v1.0.0-linux-amd64.tar.gz`：完全断外网主机离线安装。

---

## 三（备选）、 本地源码构建部署（开发机 / 自定义改码场景）

### 1. 如从临时测试容器切换至正式编排

若当前宿主机上正在运行临时测试容器 `netops-web-test`：

```bash
docker rm -f netops-web-test
cd /root/pr/deploy/intranet
```

> **数据迁移注意事项**：
> - 若需要保留 `/root/pr/data` 中的测试账号与已录入设备，请将 `/root/pr/data` 迁移至 `/root/pr/deploy/intranet/data`。由于既有数据库中的设备密码使用 `data/.master.key` 加密，**保留旧库时请保持 `.env` 中 `APP_MASTER_KEY` 留空**（继续使用原 `.master.key`），切勿更改为不同密钥导致解密失败。
> - 若希望重新初始化正式生产库，请清空旧目录并在 `.env` 中配置强随机 `APP_MASTER_KEY` 与 `JWT_SECRET`。

### 2. 配置 `.env` 与 `frpc.toml`

参考仓库模板：[deploy/intranet/docker-compose.yml](../deploy/intranet/docker-compose.yml)、[deploy/intranet/.env.example](../deploy/intranet/.env.example)、[deploy/intranet/frpc.toml.example](../deploy/intranet/frpc.toml.example)。

1. 复制模板并收紧文件权限：
   ```bash
   cp .env.example .env
   cp frpc.toml.example frpc.toml
   chmod 600 .env frpc.toml
   ```
2. 编辑 `.env`：
   ```env
   # HTTP 仅绑定本机回环给 frpc 转发，不向内网暴露明文 HTTP
   LISTEN_ADDR=127.0.0.1:8080

   # 内网直连 HTTPS 双监听端口（自签证书自动包含宿主机全部网卡 IP SAN）
   TLS_LISTEN_ADDR=0.0.0.0:9443
   AUTO_SELF_SIGNED_TLS=true

   # 建议正式环境使用 openssl rand -hex 32 生成强密钥（保留旧测试库时请留空沿用 .master.key）
   APP_MASTER_KEY=替换为32位以上随机密钥
   JWT_SECRET=替换为32位以上随机密钥

   # 公网 Caddy 与内网 9443 均为 HTTPS，正式环境设为 true
   COOKIE_SECURE=true
   # 建议正式环境开启强制 2FA 引导
   REQUIRE_2FA=true
   TRUSTED_PROXIES=127.0.0.1,::1,172.16.0.0/12
   ```
3. 编辑 `frpc.toml`：
   ```toml
   serverAddr = "bastion.example.com"
   serverPort = 7000

   auth.method = "token"
   auth.token = "与VPS端frps.toml完全一致的Token"

   transport.tls.enable = true
   transport.heartbeatInterval = 15
   transport.heartbeatTimeout = 45
   loginFailExit = false

   [[proxies]]
   name = "netops-bastion-web"
   type = "tcp"
   localIP = "127.0.0.1"
   localPort = 8080
   remotePort = 18080
   ```

### 3. 启动内网容器

```bash
# 网络畅通直接构建并启动：
docker compose up -d

# 若本机已提前构建好 netops-bastion:latest 镜像，可跳过重复构建直接拉起：
docker compose up -d --no-build
```

> **离线/受限网络迁移提示**：若 Docker 生产机无法直连 `ghcr.io`，可在联网机器拉取并导出：
> ```bash
> docker pull ghcr.io/windtobeone/pr:latest && docker pull fatedier/frpc:v0.61.1
> docker save -o netops-bastion.tar ghcr.io/windtobeone/pr:latest fatedier/frpc:v0.61.1
> # 传输到目标主机后执行：
> docker load -i netops-bastion.tar
> ```
> 主机原生部署可直接下载 Release 中的 `netops-bastion-vX.Y.Z-linux-<arch>.tar.gz` 与 `install-host.sh` 传至内网执行 `sudo LOCAL_TAR=... bash install-host.sh`。

---

## 四、 上线验证清单

1. **查看隧道状态（内网主机）**：
   ```bash
   docker logs --tail 30 netops-frpc
   # 出现 "login to server success" 与 "start proxy success" 表示反向隧道就绪
   ```
2. **双路径访问验证**：
   - **公司内网直连**：访问 `https://<内网主机IP>:9443`（首次信任自签证书后即可使用加密 WSS 与右键粘贴）。
   - **家里 / 公网访问**：访问 `https://bastion.example.com`（由 Caddy 自动签发或宿主机 Nginx 挂载的可信 HTTPS 证书；在公司内网 `frpc` 尚未接入前，Nginx 反代无上游会返回 `502 Bad Gateway` 属预期，待 `frpc` 上线即自动恢复正常）。
3. **安全与业务闭环检查**：
   - 进入 **Settings** 绑定 TOTP 双因素认证并退出重登验证；
   - 测试连接内网 SSH 与 Telnet 设备，确认终端自适应大小、常用命令下发及 **Audit** 中的来源 IP（应记录真实公网来源 IP）与纯文本转录内容正确无误。
