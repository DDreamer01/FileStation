#!/usr/bin/env bash
set -euo pipefail

# FileStation v2 hardened Linux installer (non-root systemd service)

if [[ "${EUID}" -ne 0 ]]; then
  echo "Please run as root: sudo bash deploy/install.sh"
  exit 1
fi

echo "=== FileStation v2 Installer ==="
read -rp "Service name [filestation]: " SVC_NAME
SVC_NAME="${SVC_NAME:-filestation}"

read -rp "Directory to serve [/srv/${SVC_NAME}/files]: " DATA_DIR
DATA_DIR="${DATA_DIR:-/srv/${SVC_NAME}/files}"

read -rp "State dir (SQLite DB, thumbs, staging) [/var/lib/${SVC_NAME}]: " STATE_DIR
STATE_DIR="${STATE_DIR:-/var/lib/${SVC_NAME}}"

read -rp "Listen address [127.0.0.1:8080]: " LISTEN_ADDR
LISTEN_ADDR="${LISTEN_ADDR:-127.0.0.1:8080}"

read -rp "Public read-only browsing? (y/n) [n]: " PUB_READ
PUB_VAL="false"
[[ "${PUB_READ}" =~ ^[Yy]$ ]] && PUB_VAL="true"

read -rp "Public domain for built-in HTTPS autocert (leave blank if behind Caddy/Nginx or HTTP): " DOMAIN
read -rp "Public base URL for share links (optional, e.g. https://files.example.com): " BASE_URL

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
BIN_PATH="/usr/local/bin/filestation"

if [[ -f "${REPO_DIR}/dist/filestation" ]]; then
  install -m 0755 "${REPO_DIR}/dist/filestation" "${BIN_PATH}"
elif [[ -f "${REPO_DIR}/filestation" ]]; then
  install -m 0755 "${REPO_DIR}/filestation" "${BIN_PATH}"
elif command -v go >/dev/null 2>&1 && [[ -f "${REPO_DIR}/go.mod" ]]; then
  echo "Building binary from source..."
  (cd "${REPO_DIR}" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${BIN_PATH}" ./cmd/filestation)
else
  echo "Error: compiled binary not found. Place 'filestation' in ./dist/ or install Go."
  exit 1
fi

if ! id -u filestation >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin filestation
fi

mkdir -p "${DATA_DIR}" "${STATE_DIR}" "/etc/${SVC_NAME}"
chown -R filestation:filestation "${DATA_DIR}" "${STATE_DIR}"
chmod 0700 "${STATE_DIR}"

# Optional ffmpeg for video thumbnails (best effort)
if command -v apt-get >/dev/null 2>&1 && ! command -v ffmpeg >/dev/null 2>&1; then
  apt-get update -qq && apt-get install -y -qq ffmpeg || true
fi

ENV_FILE="/etc/${SVC_NAME}/${SVC_NAME}.env"
cat > "${ENV_FILE}" <<EOF
FS_LISTEN=${LISTEN_ADDR}
FS_DIR=${DATA_DIR}
FS_STATE_DIR=${STATE_DIR}
FS_PUBLIC=${PUB_VAL}
FS_TRUST_PROXY=$( [[ -z "${DOMAIN}" ]] && echo "true" || echo "false" )
FS_BASE_URL=${BASE_URL}
FS_AUTOCERT_HOST=${DOMAIN}
# Leave admin password unset to create your account via the first-run web wizard.
# Or set FS_ADMIN_USER and FS_ADMIN_PASS_HASH (from: filestation hash-password).
EOF
chmod 0600 "${ENV_FILE}"
chown root:filestation "${ENV_FILE}"

UNIT_FILE="/etc/systemd/system/${SVC_NAME}.service"
cat > "${UNIT_FILE}" <<EOF
[Unit]
Description=FileStation v2 (${SVC_NAME})
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=filestation
Group=filestation
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH} serve
Restart=always
RestartSec=3

NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=${DATA_DIR} ${STATE_DIR}
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
AmbientCapabilities=CAP_NET_BIND_SERVICE

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now "${SVC_NAME}.service"

echo ""
echo "=== Installed! ==="
echo "Service:  systemctl status ${SVC_NAME}"
echo "Logs:     journalctl -u ${SVC_NAME} -f"
echo "Config:   ${ENV_FILE}"
echo "Files:    ${DATA_DIR}"
echo "Open the URL in your browser to finish the first-run admin setup wizard."
