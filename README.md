# NetOps Bastion

容器化部署的轻量级 WebSSH / WebTelnet 网络设备运维平台（仿 MobaXterm 多标签、分屏与 MultiExec 批量执行工作台），支持通过 `frpc`（TLS 反向隧道）+ 甲骨文 VPS（`frps` + `Caddy` HTTPS/WSS）从公网安全管理公司内网网络设备。

## 核心特性

- **仿 MobaXterm 工作台**：顶部工具栏（含快捷键与帮助弹窗）、左侧可拖拽调宽的多级嵌套分组树（支持设备克隆与 CSV/JSON 批量导入导出）、右侧多标签终端（切换标签或分屏不断连）。
- **SSH & Telnet 双协议**：
  - SSH 支持按设备开启 **Legacy 兼容算法**（`diffie-hellman-group1-sha1` / `aes128-cbc` / `ssh-rsa` / `keyboard-interactive`），适配老旧思科、华为、H3C 设备。
  - Telnet 自研 RFC 854 状态机，支持 `NAWS` 窗口尺寸同步、`TTYPE`、`UTF-8 / GBK` 中文转码与可选自动登录填充。
- **运维效率与终端手感**：支持 `1x1` / `1x2` / `2x1` / `2x2` 分屏、**MultiExec** 批量广播、**常用快捷命令栏**、一键原位重连、屏幕日志导出、`Ctrl+滚轮`/`Ctrl+=/-` 字号缩放、`Alt+F` 终端搜索高亮计数、选中即复制、智能 `Ctrl+C` 及标签/终端右键菜单。
- **安全基线与双监听 HTTPS**：首次启动引导初始化管理员、bcrypt 密码、TOTP 2FA 双因素认证、IP 登录限流、AES-256-GCM 静态凭证加密、WebSocket 一次性票据、审计日志与纯文本 ANSI 清洗转录；支持内置 HTTP（给 `frpc`）+ 内网直连 HTTPS 双监听（含自动生成 IP-SAN 自签证书）。

## 快速构建与部署

- 完整双端容器化部署步骤（含防火墙放行、测试数据迁移与离线镜像导入）请参阅 **[docs/DEPLOY.md](docs/DEPLOY.md)**。
- 详细系统架构、数据库 Schema 与 REST/WebSocket API 契约请参阅 **[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)**。

