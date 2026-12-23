#!/usr/bin/env bash
set -euo pipefail

# NetOps Bastion 一键 Docker 部署/升级脚本（无需克隆 Git 仓库）
# 用法示例：
#   curl -fsSL https://github.com/windtobeone/pr/releases/latest/download/install-docker.sh | sudo bash
#   curl -fsSL https://github.com/windtobeone/pr/releases/latest/download/install-docker.sh | \
#     sudo FRP_SERVER=161.153.100.87 FRP_TOKEN="xxx" bash

REPO="${GITHUB_REPO:-windtobeone/pr}"
NETOPS_VERSION="${NETOPS_VERSION:-latest}"
NETOPS_IMAGE="${NETOPS_IMAGE:-ghcr.io/windtobeone/pr}"
INSTALL_DIR="${INSTALL_DIR:-/opt/netops-bastion}"
GH_PROXY="${GH_PROXY:-}"

LISTEN_ADDR="${LISTEN_ADDR:-127.0.0.1:8080}"
TLS_LISTEN_ADDR="${TLS_LISTEN_ADDR:-0.0.0.0:9443}"
AUTO_SELF_SIGNED_TLS="${AUTO_SELF_SIGNED_TLS:-true}"
TLS_EXTRA_HOSTS="${TLS_EXTRA_HOSTS:-}"
COOKIE_SECURE="${COOKIE_SECURE:-true}"
REQUIRE_2FA="${REQUIRE_2FA:-true}"
TRUSTED_PROXIES="${TRUSTED_PROXIES:-127.0.0.1,::1,172.16.0.0/12}"

FRP_SERVER="${FRP_SERVER:-}"
FRP_PORT="${FRP_PORT:-7000}"
FRP_TOKEN="${FRP_TOKEN:-}"
FRP_REMOTE_PORT="${FRP_REMOTE_PORT:-18080}"

MIGRATE_DATA_DIR="${MIGRATE_DATA_DIR:-}"
FORCE_MIGRATE="${FORCE_MIGRATE:-false}"
FORCE_ENV="${FORCE_ENV:-false}"

log()  { printf '\033[1;34m[netops-docker]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[netops-docker]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31m[netops-docker]\033[0m %s\n' "$*" >&2; exit 1; }

if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
  die "请使用 root 或 sudo 运行此脚本"
fi

for cmd in curl docker; do
  command -v "$cmd" >/dev/null 2>&1 || die "缺少依赖命令: $cmd"
done
docker compose version >/dev/null 2>&1 || die "需要 Docker Compose v2 (docker compose)"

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
    local prefix="${GH_PROXY%/}/"
    echo "${prefix}${raw}"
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
  chmod 700 "$data_dir"
  for sub in certs transcripts; do
    [[ -d "${data_dir}/${sub}" ]] && chmod 700 "${data_dir}/${sub}"
  done
  for f in .master.key .jwt.secret netops.db netops.db-wal netops.db-shm certs/server.key; do
    [[ -f "${data_dir}/${f}" ]] && chmod 600 "${data_dir}/${f}"
  done
}

mkdir -p "$INSTALL_DIR"
DATA_DIR="${INSTALL_DIR}/data"
mkdir -p "$DATA_DIR"

# 1. 可选：从旧数据目录迁移并保留原 .master.key 与 netops.db
if [[ -n "$MIGRATE_DATA_DIR" ]]; then
  [[ -d "$MIGRATE_DATA_DIR" ]] || die "迁移源目录不存在: $MIGRATE_DATA_DIR"
  if [[ -f "${DATA_DIR}/netops.db" && "$FORCE_MIGRATE" != "true" ]]; then
    die "目标数据库 ${DATA_DIR}/netops.db 已存在；若确认覆盖请设置 FORCE_MIGRATE=true"
  fi
  log "正在从 ${MIGRATE_DATA_DIR} 迁移数据到 ${DATA_DIR} ..."
  cp -a "${MIGRATE_DATA_DIR}/." "${DATA_DIR}/"
fi
harden_data_perms "$DATA_DIR"

# 2. 下载或更新 docker-compose.yml（使用 GHCR 预构建镜像）
COMPOSE_URL="$(release_asset_url docker-compose.ghcr.yml)"
log "下载生产编排文件: ${COMPOSE_URL}"
curl -fsSL "$COMPOSE_URL" -o "${INSTALL_DIR}/docker-compose.yml"
chmod 644 "${INSTALL_DIR}/docker-compose.yml"

# 3. 初始化 .env（已存在则保留，且若存在 .master.key 则保持 APP_MASTER_KEY 留空以兼容旧库解密）
ENV_FILE="${INSTALL_DIR}/.env"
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
NETOPS_IMAGE=${NETOPS_IMAGE}
NETOPS_VERSION=${NETOPS_VERSION}
LISTEN_ADDR=${LISTEN_ADDR}
TLS_LISTEN_ADDR=${TLS_LISTEN_ADDR}
AUTO_SELF_SIGNED_TLS=${AUTO_SELF_SIGNED_TLS}
TLS_EXTRA_HOSTS=${TLS_EXTRA_HOSTS}
${MASTER_KEY_LINE}
${JWT_LINE}
COOKIE_SECURE=${COOKIE_SECURE}
REQUIRE_2FA=${REQUIRE_2FA}
TRUSTED_PROXIES=${TRUSTED_PROXIES}
EOF
  chmod 600 "$ENV_FILE"
  log "已写入环境配置: ${ENV_FILE}"
else
  log "检测到已有 ${ENV_FILE}，保留原配置与密钥不覆盖"
fi

# 4. 可选：配置 frpc 公网隧道
COMPOSE_PROFILES=()
if [[ -n "$FRP_SERVER" ]]; then
  [[ -n "$FRP_TOKEN" ]] || die "启用 frpc 时必须提供 FRP_TOKEN"
  FRPC_FILE="${INSTALL_DIR}/frpc.toml"
  if [[ ! -f "$FRPC_FILE" || "$FORCE_ENV" == "true" ]]; then
    cat > "$FRPC_FILE" <<EOF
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
    chmod 600 "$FRPC_FILE"
    log "已写入隧道配置: ${FRPC_FILE}"
  else
    log "检测到已有 ${FRPC_FILE}，保留不覆盖"
  fi
  COMPOSE_PROFILES+=(--profile frp)
elif [[ -f "${INSTALL_DIR}/frpc.toml" ]]; then
  COMPOSE_PROFILES+=(--profile frp)
fi

# 5. 拉取镜像并启动
cd "$INSTALL_DIR"
log "拉取镜像 ${NETOPS_IMAGE}:${NETOPS_VERSION} 并启动容器..."
docker compose "${COMPOSE_PROFILES[@]}" pull
docker compose "${COMPOSE_PROFILES[@]}" up -d --remove-orphans

# 6. 健康检查
HEALTH_PORT="${LISTEN_ADDR##*:}"
for i in $(seq 1 20); do
  if curl -fsS "http://127.0.0.1:${HEALTH_PORT}/api/v1/health" >/dev/null 2>&1; then
    log "部署成功！健康检查通过。"
    break
  fi
  if [[ "$i" -eq 20 ]]; then
    warn "健康检查超时，请运行 'cd ${INSTALL_DIR} && docker compose logs --tail 50' 排查"
  fi
  sleep 1
done

PRIMARY_IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
TLS_PORT="${TLS_LISTEN_ADDR##*:}"
log "安装目录: ${INSTALL_DIR}"
log "内网 HTTPS 访问: https://${PRIMARY_IP:-127.0.0.1}:${TLS_PORT}/"
log "日常运维命令: cd ${INSTALL_DIR} && docker compose ps | logs -f"

