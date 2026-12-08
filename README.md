# NetOps Bastion

容器化部署的轻量级 WebSSH / WebTelnet 网络设备运维平台（仿 MobaXterm 多标签、分屏与 MultiExec 批量执行工作台），支持通过 `frpc`（TLS 反向隧道）+ 甲骨文 VPS（`frps` + `Caddy` HTTPS/WSS）从公网安全管理公司内网网络设备。

## 核心特性

- **仿 MobaXterm 工作台**：顶部功能工具栏 + 左侧分组会话树与实时搜索 + 右侧多标签终端（切换标签或分屏不断连）。
- **SSH & Telnet 双协议**：
  - SSH 支持按设备开启 **Legacy 兼容算法**（`diffie-hellman-group1-sha1` / `aes128-cbc` / `ssh-rsa` / `keyboard-interactive`），适配老旧思科、华为、H3C 设备。
  - Telnet 自研 RFC 854 状态机，支持 `NAWS` 窗口尺寸同步、`TTYPE`、`UTF-8 / GBK` 中文转码与可选自动登录填充。
- **Split 分屏 & MultiExec 批量执行**：支持 `1x1` / `1x2` / `2x1` / `2x2` 分屏与跨标签移动，支持勾选多个终端进行批量指令广播或实时按键同步。
- **安全基线与审计**：首次启动引导初始化管理员、bcrypt 密码、TOTP 2FA 双因素认证、IP 登录限流、AES-256-GCM 静态凭证加密、WebSocket 一次性短时票据以及完整操作审计与终端输出转录。

## 快速构建与启动

### 1. 构建与测试（本地）
```bash
docker build -t netops-bastion:latest .
```

### 2. 甲骨文 VPS 端部署
1. 在 OCI 安全列表及系统防火墙（iptables/ufw）放行 `TCP 80`、`443`、`7000`。
2. 进入 `deploy/vps/`，复制配置模板：
   ```bash
   cp frps.toml.example frps.toml
   cp Caddyfile.example Caddyfile
   # 编辑填入域名与强随机 Token
   docker compose up -d
   ```

### 3. 公司内网 Linux 主机端部署
1. 进入 `deploy/intranet/`，复制配置模板：
   ```bash
   cp .env.example .env
   cp frpc.toml.example frpc.toml
   chmod 600 .env frpc.toml
   # 编辑填入 APP_MASTER_KEY、JWT_SECRET、VPS 域名与一致的 Token
   docker compose up -d --build
   ```

详细架构、数据库 Schema 与 REST/WebSocket API 契约请参阅 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

