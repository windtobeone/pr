#!/usr/bin/env bash
set -euo pipefail

# NetOps Bastion 一键主机原生部署/升级脚本（systemd + 单文件二进制，无需 Docker 与仓库源码）
# 用法示例：
#   curl -fsSL https://github.com/windtobeone/pr/releases/latest/download/install-host.sh | sudo bash
# 离线包部署示例：
#   sudo LOCAL_TAR=/tmp/netops-bastion-v1.0.0-linux-amd64.tar.gz bash install-host.sh

REPO="${GITHUB_REPO:-windtobeone/pr}"
NETOPS_VERSION="${NETOPS_VERSION:-latest}"
INSTALL_DIR="${INSTALL_DIR:-/opt/netops-bastion}"
CONFIG_DIR="${CONFIG_DIR:-/etc/netops-bastion}"
BIN_PATH="/usr/local/bin/netops-bastion"
SERVICE_USER="${SERVICE_USER:-netops}"
GH_PROXY="${GH_PROXY:-}"
LOCAL_TAR="${LOCAL_TAR:-}"

LISTEN_ADDR="${LISTEN_ADDR:-127.0.0.1:8080}"
TLS_LISTEN_ADDR="${TLS_LISTEN_ADDR:-0.0.0.0:9443}"
AUTO_SELF_SIGNED_TLS="${AUTO_SELF_SIGNED_TLS:-true}"
TLS_EXTRA_HOSTS="${TLS_EXTRA_HOSTS:-}"
COOKIE_SECURE="${COOKIE_SECURE:-true}"
REQUIRE_2FA="${REQUIRE_2FA:-true}"
TRUSTED_PROXIES="${TRUSTED_PROXIES:-127.0.0.1,::1,172.16.0.0/12}"

WITH_FRP="${WITH_FRP:-false}"
FRP_VERSION="${FRP_VERSION:-0.61.1}"
FRP_SERVER="${FRP_SERVER:-}"
FRP_PORT="${FRP_PORT:-7000}"
FRP_TOKEN="${FRP_TOKEN:-}"
FRP_REMOTE_PORT="${FRP_REMOTE_PORT:-18080}"

MIGRATE_DATA_DIR="${MIGRATE_DATA_DIR:-}"
FORCE_MIGRATE="${FORCE_MIGRATE:-false}"
FORCE_ENV="${FORCE_ENV:-false}"

log()  { printf '\033[1;34m[netops-host]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[netops-host]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31m[netops-host]\033[0m %s\n' "$*" >&2; exit 1; }

if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
  die "请使用 root 或 sudo 运行此脚本"
fi

for cmd in curl tar systemctl sha256sum; do
  command -v "$cmd" >/dev/null 2>&1 || die "缺少依赖命令: $cmd"
done

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) die "不支持的 CPU 架构: $(uname -m)" ;;
  esac
}

gen_secret() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 32
  else
    od -An -tx1 -N32 /dev/urandom | tr -d ' \n'
  fi
}

gh_url() {
  local raw="$1"
  if [[ -n "$GH_PROXY" ]]; then
    echo "${GH_PROXY%/}/${raw}"
  else
    echo "$raw"
  fi
}

release_asset_url() {
  local filename="$1"
  if [[ "$NETOPS_VERSION" == "latest" ]]; then
    gh_url "https://github.com/${REPO}/releases/latest/download/${filename}"
  else
    gh_url "https://github.com/${REPO}/releases/download/${NETOPS_VERSION}/${filename}"
  fi
}

harden_data_perms() {
  local data_dir="$1"
  mkdir -p "$data_dir"
  chown -R "${SERVICE_USER}:${SERVICE_USER}" "$data_dir"
  chmod 700 "$data_dir"
  for sub in certs transcripts; do
    [[ -d "${data_dir}/${sub}" ]] && chmod 700 "${data_dir}/${sub}"
  done
  for f in .master.key .jwt.secret netops.db netops.db-wal netops.db-shm certs/server.key; do
    [[ -f "${data_dir}/${f}" ]] && chmod 600 "${data_dir}/${f}"
  done
}

ARCH="$(detect_arch)"
WORK_TMP="$(mktemp -d)"
trap 'rm -rf "$WORK_TMP"' EXIT

# 1. 创建系统运行用户与目录
if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin "$SERVICE_USER"
  log "已创建系统运行用户: ${SERVICE_USER}"
fi

DATA_DIR="${INSTALL_DIR}/data"
mkdir -p "$INSTALL_DIR" "$DATA_DIR" "$CONFIG_DIR"
chown "${SERVICE_USER}:${SERVICE_USER}" "$INSTALL_DIR"
chmod 750 "$CONFIG_DIR"

# 2. 可选：从旧部署（Docker ./data 或旧测试目录）迁移数据库与密钥
if [[ -n "$MIGRATE_DATA_DIR" ]]; then
  [[ -d "$MIGRATE_DATA_DIR" ]] || die "迁移源目录不存在: $MIGRATE_DATA_DIR"
  if [[ -f "${DATA_DIR}/netops.db" && "$FORCE_MIGRATE" != "true" ]]; then
    die "目标数据库 ${DATA_DIR}/netops.db 已存在；若确认覆盖请设置 FORCE_MIGRATE=true"
  fi
  log "正在从 ${MIGRATE_DATA_DIR} 迁移数据到 ${DATA_DIR} ..."
  cp -a "${MIGRATE_DATA_DIR}/." "${DATA_DIR}/"
fi
harden_data_perms "$DATA_DIR"

# 3. 获取并校验 Release 包（直接通过 Release 下载 SHA256SUMS.txt，避免触发 GitHub API 匿名限流）
PKG_PATH="${WORK_TMP}/netops.tar.gz"
if [[ -n "$LOCAL_TAR" ]]; then
  [[ -f "$LOCAL_TAR" ]] || die "指定的离线包不存在: $LOCAL_TAR"
  log "使用本地离线包: ${LOCAL_TAR}"
  cp "$LOCAL_TAR" "$PKG_PATH"
else
  SUMS_URL="$(release_asset_url SHA256SUMS.txt)"
  log "获取校验清单: ${SUMS_URL}"
  curl -fsSL "$SUMS_URL" -o "${WORK_TMP}/SHA256SUMS.txt"
  TAR_NAME="$(awk -v arch="$ARCH" '$2 ~ "^netops-bastion-.*-linux-" arch "\\.tar\\.gz$" { print $2; exit }' "${WORK_TMP}/SHA256SUMS.txt")"
  [[ -n "$TAR_NAME" ]] || die "在 SHA256SUMS.txt 中未找到适用于 ${ARCH} 的发布包"

  PKG_URL="$(release_asset_url "$TAR_NAME")"
  log "下载发布包: ${PKG_URL}"
  curl -fsSL "$PKG_URL" -o "${WORK_TMP}/${TAR_NAME}"
  (
    cd "$WORK_TMP"
    grep "  ${TAR_NAME}\$" SHA256SUMS.txt | sha256sum -c -
  )
  mv "${WORK_TMP}/${TAR_NAME}" "$PKG_PATH"
fi

EXTRACT_DIR="${WORK_TMP}/extract"
mkdir -p "$EXTRACT_DIR"
tar -xzf "$PKG_PATH" -C "$EXTRACT_DIR"

[[ -f "${EXTRACT_DIR}/netops-bastion" ]] || die "压缩包内未找到 netops-bastion 二进制文件"
install -m 0755 "${EXTRACT_DIR}/netops-bastion" "${BIN_PATH}.new"
mv -f "${BIN_PATH}.new" "$BIN_PATH"
log "已安装二进制至 ${BIN_PATH}"

# 4. 写入运行环境配置（保留既有密钥不覆盖）
ENV_FILE="${CONFIG_DIR}/netops.env"
if [[ ! -f "$ENV_FILE" || "$FORCE_ENV" == "true" ]]; then
  if [[ -f "${DATA_DIR}/.master.key" ]]; then
    MASTER_KEY_LINE="APP_MASTER_KEY="
    JWT_LINE="JWT_SECRET="
    warn "检测到已有 .master.key，将保持 APP_MASTER_KEY 留空以继续解密历史设备凭证"
  else
    MASTER_KEY_LINE="APP_MASTER_KEY=$(gen_secret)"
    JWT_LINE="JWT_SECRET=$(gen_secret)"
  fi

  cat > "$ENV_FILE" <<EOF
LISTEN_ADDR=${LISTEN_ADDR}
TLS_LISTEN_ADDR=${TLS_LISTEN_ADDR}
AUTO_SELF_SIGNED_TLS=${AUTO_SELF_SIGNED_TLS}
TLS_EXTRA_HOSTS=${TLS_EXTRA_HOSTS}
DATA_DIR=${DATA_DIR}
${MASTER_KEY_LINE}
${JWT_LINE}
COOKIE_SECURE=${COOKIE_SECURE}
REQUIRE_2FA=${REQUIRE_2FA}
TRUSTED_PROXIES=${TRUSTED_PROXIES}
EOF
  chown root:"$SERVICE_USER" "$ENV_FILE"
  chmod 640 "$ENV_FILE"
  log "已写入服务配置: ${ENV_FILE}"
else
  log "检测到已有 ${ENV_FILE}，保留原配置与密钥不覆盖"
fi

# 5. 安装 systemd 单元
SERVICE_DEST="/etc/systemd/system/netops-bastion.service"
if [[ -f "${EXTRACT_DIR}/deploy/systemd/netops-bastion.service" ]]; then
  install -m 0644 "${EXTRACT_DIR}/deploy/systemd/netops-bastion.service" "$SERVICE_DEST"
else
  cat > "$SERVICE_DEST" <<EOF
[Unit]
Description=NetOps Bastion (WebSSH / WebTelnet)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
WorkingDirectory=${INSTALL_DIR}
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH}
Restart=always
RestartSec=3
LimitNOFILE=65536
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=${DATA_DIR}

[Install]
WantedBy=multi-user.target
EOF
fi
sed -i "s|^User=.*|User=${SERVICE_USER}|; s|^Group=.*|Group=${SERVICE_USER}|; s|^WorkingDirectory=.*|WorkingDirectory=${INSTALL_DIR}|; s|^EnvironmentFile=.*|EnvironmentFile=${ENV_FILE}|; s|^ReadWritePaths=.*|ReadWritePaths=${DATA_DIR}|" "$SERVICE_DEST"

systemctl daemon-reload
systemctl enable netops-bastion
systemctl restart netops-bastion

# 6. 可选：同机原生部署 frpc 服务
if [[ "$WITH_FRP" == "true" || -n "$FRP_SERVER" ]]; then
  [[ -n "$FRP_SERVER" && -n "$FRP_TOKEN" ]] || die "启用主机版 frpc 必须提供 FRP_SERVER 与 FRP_TOKEN"
  if ! command -v /usr/local/bin/frpc >/dev/null 2>&1; then
    FRP_TAR="frp_${FRP_VERSION}_linux_${ARCH}.tar.gz"
    log "下载 frpc v${FRP_VERSION} (${ARCH})..."
    curl -fsSL "$(gh_url "https://github.com/fatedier/frp/releases/download/v${FRP_VERSION}/${FRP_TAR}")" -o "${WORK_TMP}/${FRP_TAR}"
    tar -xzf "${WORK_TMP}/${FRP_TAR}" -C "$WORK_TMP"
    install -m 0755 "${WORK_TMP}/frp_${FRP_VERSION}_linux_${ARCH}/frpc" /usr/local/bin/frpc
  fi
  FRPC_CONF="${CONFIG_DIR}/frpc.toml"
  if [[ ! -f "$FRPC_CONF" || "$FORCE_ENV" == "true" ]]; then
    cat > "$FRPC_CONF" <<EOF
serverAddr = "${FRP_SERVER}"
serverPort = ${FRP_PORT}

auth.method = "token"
auth.token = "${FRP_TOKEN}"

transport.tls.enable = true
transport.heartbeatInterval = 15
transport.heartbeatTimeout = 45
loginFailExit = false

[[proxies]]
name = "netops-bastion-web"
type = "tcp"
localIP = "127.0.0.1"
localPort = ${LISTEN_ADDR##*:}
remotePort = ${FRP_REMOTE_PORT}
EOF
    chown root:"$SERVICE_USER" "$FRPC_CONF"
    chmod 640 "$FRPC_CONF"
  fi
  cat > /etc/systemd/system/netops-frpc.service <<EOF
[Unit]
Description=NetOps Bastion FRP Client
After=network-online.target netops-bastion.service
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
ExecStart=/usr/local/bin/frpc -c ${FRPC_CONF}
Restart=always
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable netops-frpc
  systemctl restart netops-frpc
fi

# 7. 健康检查
HEALTH_PORT="${LISTEN_ADDR##*:}"
for i in $(seq 1 20); do
  if curl -fsS "http://127.0.0.1:${HEALTH_PORT}/api/v1/health" >/dev/null 2>&1; then
    log "主机部署成功！健康检查通过。"
    break
  fi
  if [[ "$i" -eq 20 ]]; then
    warn "健康检查超时，请运行 'journalctl -u netops-bastion -n 50 --no-pager' 排查"
  fi
  sleep 1
done

PRIMARY_IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
TLS_PORT="${TLS_LISTEN_ADDR##*:}"
log "数据目录: ${DATA_DIR}"
log "配置文件: ${ENV_FILE}"
log "内网 HTTPS 访问: https://${PRIMARY_IP:-127.0.0.1}:${TLS_PORT}/"
log "服务状态查看: systemctl status netops-bastion"
