# NetOps Bastion 双端容器化部署指南

本文档说明如何在 **甲骨文 VPS（公网入口）** 与 **公司内网 Linux 主机（设备管理执行端）** 上容器化部署 NetOps Bastion，实现：
- **公司内网直连**：通过内置双监听 HTTPS（如 `https://<内网IP>:9443`）低延迟访问；
- **家里 / 公网远程访问**：通过内网 `frpc`（TLS 反向隧道）穿透至甲骨文 VPS（`frps` + `Caddy` 自动签发 HTTPS/WSS 证书）。

---

## 一、 端口与网络规划

| 节点 | 运行容器 | 监听/放行端口 | 说明 |
| :--- | :--- | :--- | :--- |
| **甲骨文 VPS** | `netops-frps` + `netops-caddy` | 公网入站 `TCP 80, 443, 7000` | `80/443` 用于 Let's Encrypt 证书与公网 HTTPS/WSS 访问；`7000` 用于接收内网 `frpc` TLS 隧道（`18080` 仅在 Docker 内部网络对 Caddy 可见，不暴露公网） |
| **公司内网主机** | `netops-web` + `netops-frpc` | `127.0.0.1:8080`（给 `frpc`）<br>`0.0.0.0:9443`（内网直连 HTTPS） | 采用 `network_mode: host`，共享宿主机内网路由与 DNS，避免 Docker 默认网段与企业内网冲突（端口 `9443` 亦可按需调整以避开宿主机既有端口） |

---

## 二、 甲骨文 VPS 端部署

### 1. 域名解析与防火墙放行

1. **DNS 解析**：在域名服务商处添加 `A` 记录，将域名（如 `bastion.example.com`）解析到甲骨文 VPS 公网 IP。
2. **OCI 安全列表（Security List）**：在甲骨文控制台对应 VCN 子网的 Ingress Rules 中放行：
   - `TCP 80`（来源 `0.0.0.0/0`，ACME HTTP-01 证书校验）
   - `TCP 443`（来源 `0.0.0.0/0`，公网 HTTPS / WSS 访问）
   - `TCP 7000`（来源 `0.0.0.0/0`；公司主机经 NAT 公网地址池出网 IP 会变化，勿绑死单个来源 IP）
3. **VPS 操作系统防火墙**（Oracle Linux / Ubuntu 常见默认拦截）：
   ```bash
   # 若使用 ufw：
   sudo ufw allow 80/tcp
   sudo ufw allow 443/tcp
   sudo ufw allow 7000/tcp
   sudo ufw reload

   # 若使用原生 iptables（OCI Ubuntu 默认镜像常见带有前置 REJECT 规则）：
   sudo iptables -L INPUT -n --line-numbers
   # 确认未在放行或 Docker 规则之前 REJECT 80/443/7000
   ```

### 2. 配置并启动 VPS 编排

参考仓库模板：[deploy/vps/docker-compose.yml](../deploy/vps/docker-compose.yml)、[deploy/vps/frps.toml.example](../deploy/vps/frps.toml.example)、[deploy/vps/Caddyfile.example](../deploy/vps/Caddyfile.example)。

1. 生成强随机 `frp` 认证 Token（内网 `frpc.toml` 需保持一致）：
   ```bash
   openssl rand -hex 24
   ```
2. 在 VPS 部署目录（如 `/opt/netops-vps`）准备好 `docker-compose.yml`、`frps.toml` 与 `Caddyfile`：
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

---

## 三、 公司内网 Linux 主机端部署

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

> **离线/受限网络迁移提示**：若部署到另一台内网主机且访问 Docker Hub 不稳定，可在已构建机器导出镜像：
> ```bash
> docker save -o netops-bastion.tar netops-bastion:latest fatedier/frpc:v0.61.1
> # 传输到目标主机后执行：
> docker load -i netops-bastion.tar
> ```

---

## 四、 上线验证清单

1. **查看隧道状态（内网主机）**：
   ```bash
   docker logs --tail 30 netops-frpc
   # 出现 "login to server success" 与 "start proxy success" 表示反向隧道就绪
   ```
2. **双路径访问验证**：
   - **公司内网直连**：访问 `https://<内网主机IP>:9443`（首次信任自签证书后即可使用加密 WSS 与右键粘贴）。
   - **家里 / 公网访问**：访问 `https://bastion.example.com`（由 Caddy 自动签发可信 HTTPS 证书）。
3. **安全与业务闭环检查**：
   - 进入 **Settings** 绑定 TOTP 双因素认证并退出重登验证；
   - 测试连接内网 SSH 与 Telnet 设备，确认终端自适应大小、常用命令下发及 **Audit** 中的来源 IP（应记录真实公网来源 IP）与纯文本转录内容正确无误。
