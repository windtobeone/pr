# NetOps Bastion — 系统架构与开发规范文档

> **文档状态**: 规范基线 v1.0（文档先行，前后端及部署配置必须与本文档 100% 保持同步）  
> **目标场景**: 公司内网 Linux 主机容器化部署 WebSSH / WebTelnet 运维平台，通过 `frpc`（TLS 反向隧道）穿透至具备域名的甲骨文 VPS（`frps` + `Caddy` 或宿主机现有 `Nginx` HTTPS/WSS 反代），实现从家庭浏览器安全管理公司内网 SSH / Telnet 网络设备。

---

## 1. 总体架构与网络拓扑

```text
[家庭浏览器]
    │  HTTPS + WSS (TCP 443, Let's Encrypt TLS)
    ▼
[甲骨文 VPS: Caddy 容器 / 或宿主机既有 Nginx]
    │  HTTP/WS 反代 -> 127.0.0.1:18080 (或 frps:18080)
    ▼
[甲骨文 VPS: frps 容器]  (仅将后端映射端口绑定到 127.0.0.1 / Docker 内网)
    ▲  TLS 加密反向隧道 + 心跳保活 (适配公司 NAT 地址池出网)
    │
[公司内网 Linux 主机: frpc 容器]
    │  本地转发 -> 127.0.0.1:8080
    ▼
[公司内网 Linux 主机: netops-web 容器]  (推荐 network_mode: host)
    ├── HTTP  127.0.0.1:8080  <-- 专供 frpc 转发至甲骨文 VPS (Caddy 公网 HTTPS)
    ├── HTTPS 0.0.0.0:9443    <-- 可选内网直连 HTTPS (自签 IP SAN 证书或企业内网证书)
    │
    │  SSH (TCP 22/自定义) / Telnet (TCP 23/自定义)
    ▼
[公司内网网络设备: 交换机 / 路由器 / 防火墙 / Linux 服务器]
```

### 核心技术栈
- **后端**: Go 1.26（单二进制文件，内置 `embed.FS` 托管前端静态资源）
  - HTTP 路由: 标准库 `net/http` (Go 1.22+ 方法路径路由)
  - WebSocket: `github.com/gorilla/websocket`
  - SSH 客户端: `golang.org/x/crypto/ssh`（支持现代算法与老旧网络设备 Legacy 算法按设备切换，兼容 `password`、`keyboard-interactive`、`private_key`）
  - Telnet 客户端: 自研 RFC 854 状态机（支持 `IAC` 协商、`NAWS` 窗口尺寸同步、`TTYPE`、`ECHO/SGA`、以及 `UTF-8` / `GBK` 双向转码）
  - 存储: 纯 Go SQLite（`modernc.org/sqlite`，零 CGO 依赖，开启 WAL 模式）
- **前端**: Vue 3 + TypeScript + Vite + `xterm.js` (`@xterm/xterm`, `@xterm/addon-fit`, `@xterm/addon-search`) + `qrcode`
  - 仿 MobaXterm 桌面级工作台布局：顶部功能工具栏、左侧分组会话树与快速过滤、右侧多标签 + 分屏终端、MultiExec 批量命令广播、终端内搜索与快捷键体系。
- **容器化**:
  - 多阶段 `Dockerfile`（`node:20-alpine` 构建前端 → `golang:1.26-alpine` 静态编译含前端资源的 Go 二进制 → `alpine:3.21` 极简运行镜像）。
  - `deploy/intranet/` 与 `deploy/vps/` 提供完整的 `docker-compose.yml` 与配置模板。

---

## 2. 目录结构规范

```text
/root/pr
├── docs/
│   ├── ARCHITECTURE.md
│   └── DEPLOY.md
├── backend/
│   ├── cmd/server/main.go
│   ├── internal/
│   │   ├── config/config.go
│   │   ├── crypto/
│   │   │   ├── crypto.go
│   │   │   ├── crypto_test.go
│   │   │   ├── tls.go
│   │   │   └── tls_test.go
│   │   ├── db/
│   │   │   ├── db.go
│   │   │   └── models.go
│   │   ├── terminal/
│   │   │   ├── encoding.go
│   │   │   ├── manager.go
│   │   │   ├── ssh_client.go
│   │   │   ├── telnet_client.go
│   │   │   └── terminal_test.go
│   │   └── server/
│   │       ├── dist/
│   │       │   └── index.html
│   │       ├── audit_handlers.go
│   │       ├── auth_handlers.go
│   │       ├── router.go
│   │       ├── router_test.go
│   │       ├── session_handlers.go
│   │       ├── static.go
│   │       └── ws_handler.go
│   ├── go.mod
│   └── go.sum
├── frontend/
│   ├── index.html
│   ├── package.json
│   ├── package-lock.json
│   ├── tsconfig.json
│   ├── vite.config.ts
│   └── src/
│       ├── main.ts
│       ├── App.vue
│       ├── api/client.ts
│       ├── types/index.ts
│       ├── utils/
│       │   ├── ansiClean.ts
│       │   ├── csv.ts
│       │   └── terminalPrefs.ts
│       ├── components/
│       │   ├── LoginView.vue
│       │   ├── TopToolbar.vue
│       │   ├── SessionSidebar.vue
│       │   ├── SessionGroupNode.vue
│       │   ├── QuickCommandsBar.vue
│       │   ├── TerminalStage.vue
│       │   ├── TerminalPane.vue
│       │   ├── SessionModal.vue
│       │   ├── QuickConnectModal.vue
│       │   ├── ImportExportModal.vue
│       │   ├── AccountSecurityModal.vue
│       │   ├── AuditModal.vue
│       │   ├── DialogModal.vue
│       │   ├── HelpModal.vue
│       │   └── SettingsModal.vue
│       └── styles/main.css
├── deploy/
│   ├── intranet/
│   │   ├── docker-compose.yml
│   │   ├── frpc.toml.example
│   │   └── .env.example
│   └── vps/
│       ├── docker-compose.yml
│       ├── docker-compose.nginx.yml
│       ├── frps.toml.example
│       ├── frps.nginx.toml.example
│       ├── Caddyfile.example
│       ├── nginx-netops.conf.example
│       ├── fail2ban-netops-auth.filter.example
│       ├── fail2ban-netops-scan.filter.example
│       └── fail2ban-netops.jail.example
├── Dockerfile
├── .dockerignore
├── .gitignore
└── README.md
```

---

## 3. 安全设计规范

1. **首次初始化（Bootstrap）**:
   - 系统启动时若 `users` 表为空，仅允许通过 `POST /api/v1/auth/setup` 创建首个管理员账号，初始化完成后该接口永久失效（返回 `403`）。
2. **密码与双因素认证（2FA / TOTP）**:
   - 登录密码使用 `bcrypt`（cost 12）哈希存储。
   - 支持基于 RFC 6238 的 6 位 TOTP 动态口令（30 秒周期，容忍 ±1 步时间偏差）。
   - 登录接口受 IP 维度速率限制保护（5 分钟内连续失败 5 次触发临时锁定，返回 `429`；限流表设容量上限防内存膨胀）。
   - `X-Forwarded-For` 仅在来源属于 `TRUSTED_PROXIES` 时从右向左剥离可信代理并校验合法 IP，防止左端伪造头绕过限流或污染审计 IP。
   - TOTP 校验记录最近消费的时间步 `last_totp_step` 防止 90 秒窗口内重放；已开启 2FA 时拒绝调用 `/2fa/setup` 覆盖现行密钥。
   - 开启 TOTP 后，密码校验通过仅颁发 5 分钟有效期的 `challenge_token`，必须通过 `POST /api/v1/auth/login/totp` 校验动态口令后才签发正式会话 Cookie。
   - 支持环境变量 `REQUIRE_2FA=true` 强制开启策略：未绑定前后端业务/会话/终端/审计接口统一返回 `403 TWO_FA_REQUIRED` 拦截，前端顶部同步引导绑定。
3. **会话令牌与 Cookie 安全**:
   - 认证成功后签发 HS256 JWT（含 `token_version` 版本号），写入 `HttpOnly`、`SameSite=Lax` Cookie（`netops_token`）；若请求为 HTTPS 或配置 `COOKIE_SECURE=true` 则自动附加 `Secure` 标记。修改密码或开关 2FA 自动递增 `token_version`，使历史会话 Cookie 立即失效。
   - 全站响应附加 `Content-Security-Policy`、`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY` 与 `Referrer-Policy: same-origin`；内嵌静态服务显式拦截 `.` 开头敏感路径（如 `/.env`、`/.git/HEAD`）及未命中资源返回 `404`，并为 `index.html` 与 `/assets/*` 分别设置 `no-cache` 与 `immutable` 缓存头。
4. **设备凭证静态加密**:
   - 设备密码与 SSH 私钥/口令在写入 SQLite 前，使用 **AES-256-GCM**（随机 12 字节 Nonce）加密存储。
   - 主密钥来自环境变量 `APP_MASTER_KEY`；若未配置，首次启动将在 `DATA_DIR/.master.key` 自动生成并按 `0600` 权限持久化，保证容器重启后仍可解密。
   - **所有 HTTP API 响应严禁返回明文或密文密码/私钥**，仅返回布尔状态 `has_password` / `has_private_key`。
5. **WebSocket 票据机制**:
   - 禁止在 WebSocket URL Query 中传递设备密码或敏感参数。
   - 客户端先调用 `POST /api/v1/terminal/tickets` 获取一次性短时票据 `ticket`（UUID，30 秒过期，仅限当前登录用户使用一次），随后通过 `/api/v1/ws/terminal?ticket=<uuid>&cols=120&rows=36` 建立连接。
6. **审计与会话记录**:
   - 记录所有认证事件、会话增删改、终端连接/断开及耗时/流量字节数至 `audit_logs` 表。
   - 终端输出流同步写入 `DATA_DIR/transcripts/<audit_id>.log`（仅记录脱敏输出流，不记录登录密码明文提交参数），支持在审计面板查看。

---

## 4. 数据库 Schema（SQLite）

### 4.1 `users`
| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | INTEGER PK AUTOINCREMENT | 用户 ID |
| `username` | TEXT UNIQUE NOT NULL | 用户名 |
| `password_hash` | TEXT NOT NULL | bcrypt 密码哈希 |
| `totp_secret_enc` | TEXT | AES-GCM 加密后的 Base32 TOTP 密钥 |
| `pending_totp_secret_enc` | TEXT | 待激活 2FA 密钥（启用前不覆盖已生效密钥） |
| `totp_enabled` | INTEGER NOT NULL DEFAULT 0 | `0` 未启用 / `1` 已启用 |
| `last_totp_step` | INTEGER NOT NULL DEFAULT 0 | 最近已消费 TOTP 时间步（防窗口内重放） |
| `token_version` | INTEGER NOT NULL DEFAULT 1 | 会话令牌版本（改密/变更 2FA 时自增失效旧 Cookie） |
| `created_at` | DATETIME NOT NULL | 创建时间 |
| `updated_at` | DATETIME NOT NULL | 更新时间 |

### 4.1.1 `ssh_known_hosts`
| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `host_port` | TEXT PK | 目标地址与端口（如 `192.168.10.1:22`） |
| `fingerprint` | TEXT NOT NULL | SSH 主机公钥 SHA-256 指纹（TOFU 首次连接钉扎） |
| `key_type` | TEXT NOT NULL | 主机公钥类型（如 `ssh-ed25519` / `ssh-rsa`） |
| `first_seen` | DATETIME NOT NULL | 首次信任时间 |
| `last_seen` | DATETIME NOT NULL | 最近验证时间 |

### 4.2 `session_groups`
| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | INTEGER PK AUTOINCREMENT | 分组 ID |
| `name` | TEXT NOT NULL | 分组名称 |
| `parent_id` | INTEGER REFERENCES `session_groups(id)` ON DELETE CASCADE | 父分组 ID（NULL 表示顶级） |
| `sort_order` | INTEGER NOT NULL DEFAULT 0 | 排序权重 |
| `created_at` | DATETIME NOT NULL | 创建时间 |

### 4.3 `device_sessions`
| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | INTEGER PK AUTOINCREMENT | 设备会话 ID |
| `group_id` | INTEGER REFERENCES `session_groups(id)` ON DELETE SET NULL | 所属分组 ID |
| `name` | TEXT NOT NULL | 展示名称（如 `Core-SW-01`） |
| `protocol` | TEXT NOT NULL | `ssh` 或 `telnet` |
| `host` | TEXT NOT NULL | 目标 IP 或内网域名 |
| `port` | INTEGER NOT NULL | 端口（默认 SSH `22` / Telnet `23`） |
| `username` | TEXT NOT NULL DEFAULT '' | 登录用户名 |
| `auth_type` | TEXT NOT NULL DEFAULT 'password' | `password` / `private_key` / `interactive` |
| `password_enc` | TEXT NOT NULL DEFAULT '' | AES-GCM 加密密码 |
| `private_key_enc` | TEXT NOT NULL DEFAULT '' | AES-GCM 加密私钥 |
| `passphrase_enc` | TEXT NOT NULL DEFAULT '' | AES-GCM 加密私钥口令 |
| `legacy_ssh` | INTEGER NOT NULL DEFAULT 0 | `1` 启用老旧交换机 SSH 算法兼容 |
| `encoding` | TEXT NOT NULL DEFAULT 'utf-8' | `utf-8` 或 `gbk` |
| `telnet_auto_login` | INTEGER NOT NULL DEFAULT 0 | `1` 时检测到登录提示自动填充用户名密码（前端切换至 Telnet+密码认证以及批量导入 Telnet 设备未显式指定该字段时默认启用，`interactive` 交互式认证下强制关闭） |
| `notes` | TEXT NOT NULL DEFAULT '' | 备注 |
| `created_at` | DATETIME NOT NULL | 创建时间 |
| `updated_at` | DATETIME NOT NULL | 更新时间 |

### 4.4 `audit_logs`
| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | INTEGER PK AUTOINCREMENT | 审计 ID |
| `user_id` | INTEGER | 操作用户 ID |
| `username` | TEXT NOT NULL | 用户名快照 |
| `action` | TEXT NOT NULL | 事件类型：`auth_setup` / `auth_login` / `auth_login_failed` / `auth_logout` / `auth_2fa_enabled` / `auth_2fa_disabled` / `session_create` / `session_update` / `session_delete` / `terminal_connect` / `terminal_disconnect` |
| `target` | TEXT NOT NULL DEFAULT '' | 目标描述（如 `ssh://192.168.10.1:22 (Core-SW)`） |
| `client_ip` | TEXT NOT NULL DEFAULT '' | 来源 IP（优先读取反向代理 `X-Forwarded-For` / `X-Real-IP`） |
| `detail` | TEXT NOT NULL DEFAULT '' | 详情或错误信息 |
| `transcript_path` | TEXT NOT NULL DEFAULT '' | 相对转录日志文件名（仅终端会话） |
| `duration_ms` | INTEGER NOT NULL DEFAULT 0 | 会话持续毫秒数 |
| `created_at` | DATETIME NOT NULL | 记录时间 |

### 4.5 `quick_commands`
| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | INTEGER PK AUTOINCREMENT | 快捷命令 ID |
| `name` | TEXT NOT NULL | 展示名称（如 `华为关闭分页`） |
| `command` | TEXT NOT NULL | 指令正文（如 `screen-length 0 temporary`） |
| `append_newline` | INTEGER NOT NULL DEFAULT 1 | `1` 自动追加回车 `\r`，`0` 仅填入不自动执行 |
| `category` | TEXT NOT NULL DEFAULT '通用' | 分类标签（如 `华为/H3C`、`思科`、`Linux`、`通用`） |
| `sort_order` | INTEGER NOT NULL DEFAULT 0 | 排序权重 |
| `created_at` | DATETIME NOT NULL | 创建时间 |

### 4.6 `app_meta`
| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `key` | TEXT PK | 元数据键（如 `seeded_quick_commands`） |
| `value` | TEXT NOT NULL | 元数据值 |

---

## 5. REST & WebSocket API 契约

所有 REST 接口前缀为 `/api/v1`，JSON 请求/响应统一 `Content-Type: application/json`。错误响应统一格式：
```json
{ "error": "human-readable message", "code": "ERROR_CODE" }
```

### 5.1 健康检查与认证接口

| 方法 | 路径 | 鉴权 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/health` | 无 | 返回 `{ "status": "ok" }` |
| `GET` | `/api/v1/auth/status` | 无 | 返回 `{ "initialized": bool, "authenticated": bool, "require_2fa": bool, "user"?: { "id": int, "username": string, "totp_enabled": bool } }` |
| `POST` | `/api/v1/auth/setup` | 仅未初始化时 | 请求 `{ "username": string, "password": string }`；创建管理员并自动登录，返回用户信息 |
| `POST` | `/api/v1/auth/login` | 无 | 请求 `{ "username": string, "password": string }`；若未启用 2FA 返回 `{ "status": "authenticated", "user": ... }` 并置 Cookie；若已启用 2FA 返回 `{ "status": "totp_required", "challenge_token": string }` |
| `POST` | `/api/v1/auth/login/totp` | 无（需 `challenge_token`） | 请求 `{ "challenge_token": string, "code": string }`；校验通过后置 Cookie 并返回 `{ "status": "authenticated", "user": ... }` |
| `POST` | `/api/v1/auth/logout` | Cookie | 清除认证 Cookie 并记录审计日志 |
| `POST` | `/api/v1/auth/password` | Cookie | 请求 `{ "current_password": string, "new_password": string }`；修改当前用户密码 |
| `POST` | `/api/v1/auth/2fa/setup` | Cookie | 生成新的 TOTP 密钥（未立即启用），返回 `{ "secret": string, "otpauth_url": string }` |
| `POST` | `/api/v1/auth/2fa/enable` | Cookie | 请求 `{ "code": string }`；验证通过后启用 2FA |
| `POST` | `/api/v1/auth/2fa/disable` | Cookie | 请求 `{ "password": string, "code": string }`；校验密码与当前 TOTP 后关闭 2FA |

### 5.2 会话分组与设备会话管理接口（均需 Cookie 鉴权）

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/v1/groups` | 获取全部会话分组列表 `{ "groups": SessionGroup[] }` |
| `POST` | `/api/v1/groups` | 创建分组 `{ "name": string, "parent_id"?: number \| null, "sort_order"?: number }` |
| `PUT` | `/api/v1/groups/{id}` | 更新分组 `{ "name": string, "parent_id"?: number \| null, "sort_order"?: number }` |
| `PATCH` | `/api/v1/groups/{id}/move` | 移动分组层级 `{ "parent_id": number \| null }`（后端校验并拦截父移入子导致的环路） |
| `DELETE` | `/api/v1/groups/{id}` | 删除分组（组内设备的 `group_id` 置空） |
| `GET` | `/api/v1/sessions` | 获取设备会话列表 `{ "sessions": DeviceSession[] }`（不含敏感明文） |
| `POST` | `/api/v1/sessions` | 新建设备会话 |
| `PUT` | `/api/v1/sessions/{id}` | 更新设备会话（`password`/`private_key`/`passphrase` 留空或省略表示保留原密文；传 `"__CLEAR__"` 或布尔标记 `clear_password` 可清空） |
| `PATCH` | `/api/v1/sessions/{id}/move` | 移动设备所属分组 `{ "group_id": number \| null }`（不改动设备凭证与连接参数） |
| `DELETE` | `/api/v1/sessions/{id}` | 删除设备会话 |
| `GET` | `/api/v1/sessions/export` | 导出全部分组与设备清单（严格脱敏，不包含任何密码或私钥；CSV 导出自动中和公式前缀） |
| `POST` | `/api/v1/sessions/import` | 批量导入与在线同步设备会话 `{ "mode"?: "upsert" \| "append", "prune_missing"?: bool, "items": ImportSessionItem[] }`；默认 `upsert` 按 IP 智能更新（先精确匹配 `IP + 协议 + 端口`，未命中且该 IP 唯一时按 `IP` 匹配更新全部信息，导入密码留空则保留原密文）；开启 `prune_missing` 时执行前全量校验并自动删除未出现在 `items` 中的旧设备；按 `group_path`（`/` 分隔）自动创建多级分组并返回 `created`/`updated`/`deleted`/`groups_created`/`errors` |
| `POST` | `/api/v1/sessions/batch-delete` | 批量删除设备会话 `{ "ids": number[] }`（单次最多 500 台），记录 `session_batch_delete` 审计并刷新服务端镜像快照 |
| `POST` | `/api/v1/sessions/batch-move` | 批量移动设备所属分组 `{ "ids": number[], "group_id": number \| null }`（单次最多 500 台），记录 `session_batch_move` 审计并刷新服务端镜像快照 |
| `GET` | `/api/v1/ssh/known-hosts` | 查询已钉扎的 SSH TOFU 主机指纹列表 `{ "known_hosts": SSHKnownHost[] }` |
| `DELETE` | `/api/v1/ssh/known-hosts?host_port=` | 清除指定主机的 SSH 历史指纹（设备重装/更换硬件后重连用），并记录 `ssh_host_key_reset` 审计 |
| `GET` | `/api/v1/commands` | 获取常用快捷命令列表 `{ "commands": QuickCommand[] }` |
| `POST` | `/api/v1/commands` | 新建快捷命令 `{ "name": string, "command": string, "append_newline": bool, "category": string, "sort_order"?: number }` |
| `PUT` | `/api/v1/commands/{id}` | 更新快捷命令 |
| `DELETE` | `/api/v1/commands/{id}` | 删除快捷命令 |

#### `DeviceSession` 响应对象结构
```json
{
  "id": 1,
  "group_id": 1,
  "name": "Core-SW-01",
  "protocol": "ssh",
  "host": "192.168.10.1",
  "port": 22,
  "username": "admin",
  "auth_type": "password",
  "has_password": true,
  "has_private_key": false,
  "has_passphrase": false,
  "legacy_ssh": true,
  "encoding": "utf-8",
  "telnet_auto_login": false,
  "notes": "核心交换机",
  "created_at": "2026-12-08T05:00:00Z",
  "updated_at": "2026-12-08T05:00:00Z"
}
```

### 5.3 终端连接票据与 WebSocket 契约（均需 Cookie 鉴权）

1. **申请一次性连接票据**: `POST /api/v1/terminal/tickets`
   - 连接已保存设备:
     ```json
     { "session_id": 1 }
     ```
   - 快速连接（Quick Connect，不落库）:
     ```json
     {
       "quick": {
         "name": "Quick SSH",
         "protocol": "ssh",
         "host": "192.168.10.2",
         "port": 22,
         "username": "admin",
         "auth_type": "password",
         "password": "secret",
         "private_key": "",
         "passphrase": "",
         "legacy_ssh": true,
         "encoding": "utf-8",
         "telnet_auto_login": false
       }
     }
     ```
   - 响应 `201 Created`:
     ```json
     { "ticket": "uuid-v4", "expires_in": 30 }
     ```

2. **WebSocket 终端通道**: `GET /api/v1/ws/terminal?ticket=<uuid>&cols=120&rows=36`
   - **Client → Server**:
     - `BinaryMessage`: 原始终端输入字节（`UTF-8` 编码，若设备为 `gbk` 由后端转码后发送给设备）
     - `TextMessage` (JSON):
       - 调整窗口尺寸: `{"type":"resize","cols":140,"rows":40}`
       - 心跳: `{"type":"ping"}`
   - **Server → Client**:
     - `BinaryMessage`: 原始终端输出字节（若设备为 `gbk` 由后端转为 `UTF-8` 后下发给 `xterm.js`）
     - `TextMessage` (JSON):
       - 状态变更: `{"type":"status","state":"connecting"|"connected"|"closed","message":"...","legacy_ssh"?:true}`
       - 错误提示: `{"type":"error","message":"..."}`
       - 会话配置/凭据自动更新通知: `{"type":"session_updated","legacy_ssh"?:true,"notice"?:string}`
       - 心跳响应: `{"type":"pong"}`

### 5.4 审计接口（均需 Cookie 鉴权）

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/v1/audit/logs?limit=100&offset=0&action=` | 分页查询审计日志 `{ "logs": AuditLog[], "total": int }` |
| `GET` | `/api/v1/audit/logs/{id}/transcript` | 读取指定终端连接记录的文本转录内容 `{ "id": int, "content": string }` |

---

## 6. 前端交互与仿 MobaXterm UI 规范

1. **TopToolbar（顶部 MobaXterm 风格功能栏）**:
   - `Session`: 打开新建设备会话弹窗（编辑模式支持独立清除已保存密码/SSH 私钥/口令及重置已信任 SSH 主机指纹）
   - `Quick Connect`: 打开快速连接弹窗（SSH / Telnet 直连）
   - `Split`: 切换布局模式（`1x1 单屏`、`1x2 左右分屏`、`2x1 上下分屏`、`2x2 四分屏`）
   - `MultiExec`: 开启/关闭批量广播执行模式
   - `Audit`: 打开审计日志与终端转录查看器（支持事件筛选、分页翻页及异步加载防竞态）
   - `Settings`: 打开纯终端控制与交互偏好设置弹窗（界面主题切换、字号调节/重置、选中即复制、`Ctrl+V` 粘贴、右键模式、常用命令栏默认展开；支持直达 Help 查看快捷键）
   - `Theme`: 顶部工具栏及登录卡片提供一键主题切换（默认「深邃暗夜」与「明暖护眼」双主题，全界面与 `xterm.js` 终端配色联动并持久化至 `localStorage`）
   - `Help`: 打开快捷键速查与设备连接/HTTPS 使用指南弹窗（支持 `Alt+H` 或 `F1`）
   - `右上角用户胶囊 (username | 2FA ON/OFF)`: 可点击打开 **AccountSecurityModal**（TOTP 2FA 二维码绑定与密码修改；未开 2FA 时的顶部引导条亦直达此弹窗）
   - `Logout`: 退出登录
   - **UI 交互约束**: 全前端严禁调用浏览器原生 `window.alert`、`window.confirm`、`window.prompt`，且所有 `<form>` 统一使用 `novalidate` 配合应用内 `.alert-error` 提示框，所有确认与输入交互均通过应用内深色模态框组件（`DialogModal.vue`）完成。
2. **SessionSidebar（左侧可折叠且可拖拽调宽会话树）**:
   - 支持右侧边缘拖拽调宽（`200px ~ 520px`，持久化至 `localStorage`）；
   - 顶部实时过滤输入框（同时匹配名称、IP/Host、协议、用户名与备注 `notes`）+ **批量多选管理（`☑`：支持单选、分组联动全选/半选、筛选结果全选、批量移动分组与批量删除）** + 新建分组、新建会话与批量编辑/导入导出按钮（`ImportExportModal` 打开即自动根据当前左侧设备树生成可编辑 CSV / JSON 清单，支持一键互转格式、完整可滚动差异预览表（区分新增/变更/未变/将删除并支持「仅看变动」过滤）、按 IP 原地回写或可选「完全同步模式（删除文本中已移除设备）」，同时宿主机持续自动原子镜像脱敏快照至 `DATA_DIR/inventory.{json,csv}`）；
   - 基于 `parent_id` 递归渲染**多级嵌套分组折叠树**，初始进入页面默认全部折叠（快速过滤搜索时自动展开命中分组），支持在任意分组下新建子分组或直接在该分组下新建设备；配左侧垂直层级引导线、节点横连线与展开/折叠/空分组区分图标（空分组不展示误导性展开箭头），清晰呈现父子与平级关系；
   - **应用内指针拖拽调整层级**: 基于 Pointer 事件（6px 启动阈值 + 悬浮拖拽幽灵卡片 + 边缘自动滚动 + 折叠分组悬停自动展开 + `Esc` 取消）实现应用内拖拽设备至任意分组/未分组区、拖拽分组至其他非子孙分组或顶级放置区，不触发浏览器原生 `dataTransfer` 以彻底避免国产浏览器超级拖拽误开网页；设备卡片悬停操作按钮位于右上角不遮挡卡片主体，整张设备卡片任意非按钮区域均可按住拖拽；
   - 设备节点支持双击连接、编辑、**一键克隆/复制设备**与删除；悬停操作按钮浮动覆盖以免挤压 IP/端口宽度；若存在 `notes` 备注则在第三行展示摘要并提供完整 Tooltip。
3. **TerminalStage & TerminalPane & QuickCommandsBar（右侧多标签 + 分屏 + MultiExec + 快捷命令）**:
   - **一键重连与导出屏幕日志**: 终端信息条及右键菜单提供「🔄 重连」（保留当前 `xterm` 缓冲、申请新票据原位重连）与「💾 导出屏幕日志」（导出当前终端缓冲区为 `.log` 文本下载）；
   - **常用命令快捷栏（QuickCommandsBar）**: 支持按分类展示常用运维指令片段，点击一键下发至当前焦点终端（开启 MultiExec 时可选择下发至全部已勾选终端），支持在线增删改与内置常见网络设备初始片段；
   - **标签页右键菜单**: 右键终端标签支持「重连」「复制标签页」「移至下一分屏」「关闭当前」「关闭其他」「关闭全部」；
   - **终端鼠标右键模式**: 在 `Settings` 中可切换「直接粘贴（MobaXterm 默认）」或「应用内深色右键菜单（复制 / 粘贴 / 搜索 / 清屏 / 导出日志 / 重连）」；
   - **搜索条高亮与计数**: 开启 `@xterm/addon-search` 匹配高亮（`decorations`）与 `onDidChangeResults`，实时显示 `当前/总命中数`（如 `2 / 14`）；
   - **审计转录清洗**: `AuditModal` 查看会话转录时默认剥离 ANSI/VT 控制转义序列与退格符为可读纯文本，并提供「纯文本 / 原始输出流」切换；
   - **超时兜底、保活与限流提示**: 后端 HTTP/HTTPS 服务配置 `IdleTimeout`（60s）与 HTTP/2 PING 心跳保活（`SendPingTimeout: 25s` / `PingTimeout: 10s`）主动淘汰半开连接；前端 HTTP 客户端（`api/client.ts`）对普通请求启用 15 秒 `AbortController` 超时控制，分别给出「请求超时」与「网络连接中断/重置」明确提示，对只读 `GET` 及 `POST /api/v1/terminal/tickets` 瞬断自动重试 1 次并在后续请求恢复成功后自动清除顶部错误横幅；触发 `429` / `RATE_LIMITED` 时统一提示「请求过于频繁或账号已被临时限制，请稍后再试」。
   - 所有已打开的会话保留在 `openTabs` 列表中，各自持有独立的 `xterm.js` 实例与 WebSocket 连接；**切换标签页或调整分屏模式时不销毁组件（使用 `v-show` / 保持挂载），仅重新计算 `fitAddon.fit()` 并发送 `resize`**。
   - **备注与信息展示**:
     - 标签页标题 Tooltip 显示目标地址与完整 `notes`；
     - 每个分屏标签栏下方展示精简终端信息条（协议、`host:port`、编码、`Legacy` 标识、完整备注文本，以及搜索/清屏/字号状态）；
     - 建连时若设备包含 `notes`，在终端首部输出醒目的 `[Note]` 提示行；`QuickConnectModal` 亦支持填写临时别名与备注；新建会话与快速连接弹窗中的设备「用户名」字段默认留空。
     - **SSH 老旧算法自动降级兼容并记住 + 原位交互认证与重试**：当未勾选 `legacy_ssh` 的设备握手触发 `no common algorithm`（如老旧交换机仅支持 `diffie-hellman-group1-sha1` / `ssh-rsa` / `aes128-cbc`）时，后端在当前连接内自动切换 `Legacy` 兼容算法无缝重试，连上后自动将 `legacy_ssh = 1` 持久化至 `device_sessions`、刷新宿主机镜像并通过 `session_updated` / `status` 同步点亮前端 `Legacy` 标识（同时可与下述原位密码重试无缝衔接）。若 SSH 设备未保存用户名或密码（或认证方式选择 `interactive`），建连时会在终端内按 MobaXterm 风格原位提示 `login as: `（回显）与 `<user>@<host>'s password: `（隐藏回显，同时支持 SSH `keyboard-interactive` 问答及私钥口令提示）；若已保存密码认证失败，则在当前终端内提示原地重输（最多 3 次防锁死），认证通过后对于原本已存密文的非 `interactive` 会话自动加密更新新凭据至 `device_sessions` 并通过 `session_updated` 同步刷新左侧会话树；上述交互凭据绝不写入审计转录。
   - **复制粘贴与鼠标手势**（均可在 `SettingsModal` 开关并持久化至 `localStorage`）：
     - 智能 `Ctrl+C`：有选中文本时执行复制并清选区，无选中时向远端发送 `\x03` 中断；
     - `Ctrl+Shift+C` / `Ctrl+Insert` 复制；`Ctrl+V`（可开关） / `Ctrl+Shift+V` / `Shift+Insert` 粘贴；
     - **选中即复制**（`Copy on Select`，默认开启）与 **右键直接粘贴**（`Right-Click Paste`，默认开启；HTTP 非安全上下文受浏览器限制时提供友好降级提示与 `document.execCommand` 复制兜底）。
   - **终端缩放与快捷键**:
     - 鼠标悬停终端区域内拦截 `Ctrl + 滚轮`（`{ passive: false }`）调节 `term.options.fontSize`（`10px ~ 28px`）并触发 `fit()` 与后端 `resize`，持久化至 `localStorage`；工作台全局捕获 `Ctrl+=` / `Ctrl+-` / `Ctrl+0`（重置默认 `13.5px`），避免焦点不在终端内时误触发浏览器整页缩放；
     - `Alt+F`（兼容 `Ctrl+Shift+F`）开启焦点分屏的终端输出搜索条（`@xterm/addon-search`，打开后自动聚焦搜索框）；`Ctrl+Shift+K` 清空本地终端缓冲；
     - 新建或切换终端标签后自动聚焦终端输入框；
     - 全局工作台快捷键：`Alt+1`~`Alt+9` 切换焦点分屏标签、`Alt+R` 随时重连当前标签（终端断开/报错态下还支持单键 `Enter` / `R` 或 `Ctrl+R` 原位重连；在线状态下 `Ctrl+R` 阻止误刷页面并在终端聚焦时透传 Linux `\x12` 历史搜索）、`Alt+W` 关闭当前标签、`Alt+Q` 打开快速连接、`Alt+M` 切换 MultiExec、`Alt+H` / `F1` 打开帮助。
   - **Split 分屏**: 支持 `1x1`、`1x2`、`2x1`、`2x2`。每个可见分屏拥有独立的焦点高亮边框与标签选择条，用户可点击任意分屏设为当前激活分屏，新建或双击会话将打开在该分屏内，也可将标签移至其他分屏。
   - **MultiExec 批量执行**:
     - 开启后顶部出现 MultiExec 控制条，列出所有已连接标签的勾选框（支持全选/反选）。
     - 提供两种直观操作方式：
       1. **实时同步广播开关（Live Keystroke Sync）**: 开启时，在任意已勾选终端内的按键输入会同步广播发送到所有已勾选的终端。
       2. **批量指令输入框（Command Broadcast）**: 输入一条或多条命令并点击 `Send (+ Enter)`，一次性下发至全部已勾选终端，适合交换机批量巡检。

---

## 7. 环境变量配置表

| 变量名 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `LISTEN_ADDR` | `:8080` | 后端 HTTP 监听地址（内网部署建议 `127.0.0.1:8080` 供 `frpc` 转发） |
| `TLS_LISTEN_ADDR` | *(空，不启用)* | 可选第二监听端口，用于内网直连 HTTPS（如 `0.0.0.0:9443`） |
| `TLS_CERT_FILE` | *(空)* | 自定义 TLS 证书 PEM 文件路径（与 `TLS_KEY_FILE` 配对） |
| `TLS_KEY_FILE` | *(空)* | 自定义 TLS 私钥 PEM 文件路径 |
| `AUTO_SELF_SIGNED_TLS` | `false` | 启用 `TLS_LISTEN_ADDR` 且未提供自定义证书时，自动生成含本机全部内网 IP SAN 的 ECDSA P-256 自签证书并持久化于 `DATA_DIR/certs/` |
| `TLS_EXTRA_HOSTS` | *(空)* | 逗号分隔的额外 IP 或域名 SAN，加入自动生成的自签证书 |
| `DATA_DIR` | `./data` | SQLite DB、自动生成的 `.master.key`、`certs/` 与 `transcripts/` 存放目录 |
| `APP_MASTER_KEY` | *(空则自动生成)* | 32 字节 Hex/Base64 或任意长度主口令（经 SHA-256 派生为 256-bit AES 密钥） |
| `JWT_SECRET` | *(空则自动生成)* | JWT 签名密钥（持久化于 `DATA_DIR/.jwt.secret` 保证重启会话不失效） |
| `COOKIE_SECURE` | `false` | 经由 HTTPS（VPS Caddy 或内网 TLS）对外提供服务时建议设为 `true`（`r.TLS != nil` 或 `X-Forwarded-Proto: https` 亦会自动附加 `Secure` 标记） |
| `REQUIRE_2FA` | `false` | 设为 `true` 时前端会在未绑定 2FA 的情况下强制引导绑定 |
| `TRUSTED_PROXIES` | `127.0.0.1,::1` | 信任 `X-Forwarded-For` / `X-Real-IP` 的代理列表 |

---

## 8. 容器化、主机原生与 GitHub CI/CD 部署规范

- **GitHub Actions 自动发布 (`.github/workflows/release.yml`)**:
  - 推送版本标签 `v*` 或手动触发 `workflow_dispatch` 时，自动执行前端编译、Go 单元测试与 `go vet`，随后并行产出：
    1. **GHCR 多架构容器镜像** (`ghcr.io/windtobeone/pr:vX.Y.Z` / `:latest`，支持 `linux/amd64` 与 `linux/arm64`)；
    2. **GitHub Release 裸机单文件压缩包与一键脚本** (`netops-bastion-vX.Y.Z-linux-{amd64,arm64}.tar.gz`、`SHA256SUMS.txt`、`docker-compose.ghcr.yml`、`install-docker.sh`、`install-host.sh`)。
- **生产机免源码一键部署**:
  - **Docker 模式 (`deploy/scripts/install-docker.sh` + `deploy/intranet/docker-compose.ghcr.yml`)**：拉取 GHCR 镜像并管理 `/opt/netops-bastion`，通过 Compose `profiles: ["frp"]` 按需启用 `frpc`，升级或指定 `MIGRATE_DATA_DIR` 迁移旧库时保留 `.env` 与 `.master.key` 不覆盖。
  - **主机原生模式 (`deploy/scripts/install-host.sh` + `deploy/systemd/netops-bastion.service`)**：校验 `SHA256SUMS.txt` 后安装 `CGO_ENABLED=0` 静态单文件到 `/usr/local/bin/netops-bastion`，以最小权限 `netops` 系统账号及 `systemd` 沙箱运行（支持可选同机托管 `frpc` 与 `--local-tar` / `LOCAL_TAR` 离线安装）。
- **公司内网 Linux 主机 (`deploy/intranet/docker-compose.yml`)**:
  - `netops-web` 与 `frpc` 推荐使用 `network_mode: host`，确保与宿主机拥有完全一致的公司内网设备路由与 DNS 解析能力，避免 Docker 默认 `172.17.0.0/16` 网段与企业内网冲突；`netops-web` 默认仅监听 `127.0.0.1:8080`。
  - 挂载 `./data:/app/data` 持久化数据库、密钥文件与转录日志。
- **甲骨文 VPS (`deploy/vps/`)**:
  - **纯净 VPS 模式 (`docker-compose.yml`)**: `frps` 容器开启 TLS 与强 Token 校验（仅在内部 Docker 网络暴露 `18080`）；`caddy` 容器监听 `80/443`，绑定已解析域名自动签发 HTTPS 证书并反代至 `frps:18080`，原生支持 WSS 长连接。
  - **宿主机既有 Nginx 共存模式 (`docker-compose.nginx.yml`)**: 当 VPS 的 `80/443` 端口已被既有 `Nginx` / 其他服务占用，或存在多网卡策略路由时，仅启动 `frps` 容器（`network_mode: host`，配置 `bindAddr` 与 `proxyBindAddr = "127.0.0.1"`），由宿主机 `Nginx` 挂载站点证书并配置 WebSocket 长连接与真实 IP 透传反代至 `http://127.0.0.1:18080`；可选叠加 Nginx `limit_req` 登录限流（含标准化 `429` JSON 响应 `@netops_rate_limited`）、恶意路径阻断（`444`）与 `Fail2ban`（`nftables` 仅封 `80/443`）实现网关层防爆破与防扫描。

