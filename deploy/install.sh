#!/usr/bin/env bash
set -euo pipefail

# Idempotent native Linux installer for Oasis control plane.
# Never overwrites existing /etc/oasis/server.env or custom /etc/caddy/Caddyfile.

if [[ "${EUID}" -ne 0 ]]; then
  echo "Please run as root (sudo bash deploy/install.sh)." >&2
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OASIS_USER="${OASIS_USER:-oasis}"
INSTALL_ROOT="/opt/oasis"
ETC_DIR="/etc/oasis"
ENV_FILE="${ETC_DIR}/server.env"

if ! id -u "${OASIS_USER}" >/dev/null 2>&1; then
  useradd --system --home-dir "${INSTALL_ROOT}" --shell /usr/sbin/nologin "${OASIS_USER}"
fi

mkdir -p "${INSTALL_ROOT}/releases" "${ETC_DIR}" /var/lib/oasis
chmod 0750 "${ETC_DIR}"
chown root:"${OASIS_USER}" "${ETC_DIR}"
chown "${OASIS_USER}:${OASIS_USER}" /var/lib/oasis

if [[ ! -f "${ENV_FILE}" ]]; then
  MASTER_KEY="$(openssl rand -hex 32)"
  cat > "${ENV_FILE}" <<EOF
OASIS_LISTEN_ADDR=127.0.0.1:8080
OASIS_DATABASE_URL=postgres://oasis:CHANGE_ME@127.0.0.1:5432/oasis?sslmode=disable
OASIS_MASTER_KEY=${MASTER_KEY}
OASIS_AGENT_BIN_DIR=${INSTALL_ROOT}/current/agents
OASIS_INSECURE_COOKIE=false
OASIS_TRUST_PROXY=true
# Optional APNs / FCM push settings (by default self-hosted servers forward via the
# official stateless Cloudflare Worker Push Relay so the official App works with zero key setup):
# OASIS_PUSH_RELAY_URL=https://oasis-push-relay.oasis-relay.workers.dev/api/v1/push-relay/send
# OASIS_PUSH_RELAY_TOKEN=
# Set OASIS_PUSH_RELAY_URL=disabled to opt out of Push Relay.
# To host your own Push Relay endpoint with direct Apple/Google credentials:
# OASIS_PUSH_RELAY_SERVER=false
# APNS_KEY_ID=
# APNS_TEAM_ID=
# APNS_BUNDLE_ID=
# APNS_PRIVATE_KEY_PATH=/etc/oasis/AuthKey.p8
# FCM_PROJECT_ID=
# FCM_CREDENTIALS_FILE=/etc/oasis/fcm-sa.json
# OASIS_PUSH_PROXY=socks5://127.0.0.1:1080
EOF
  chmod 0640 "${ENV_FILE}"
  chown root:"${OASIS_USER}" "${ENV_FILE}"
  echo "Created ${ENV_FILE} — please update OASIS_DATABASE_URL before starting."
else
  echo "Preserving existing ${ENV_FILE}"
fi

install -m 0644 "${REPO_ROOT}/deploy/oasis-server.service" /etc/systemd/system/oasis-server.service
systemctl daemon-reload

if [[ -x "${INSTALL_ROOT}/current/bin/oasis-server" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "${ENV_FILE}"
  set +a
  "${INSTALL_ROOT}/current/bin/oasis-server" migrate
  systemctl enable oasis-server.service
  systemctl restart oasis-server.service
  echo "oasis-server migrated and restarted."
else
  echo "No release found at ${INSTALL_ROOT}/current yet. Run deploy/build-release.sh first."
fi
