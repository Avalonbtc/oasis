#!/usr/bin/env bash
set -euo pipefail

# Atomic release builder for Oasis (绿洲).
# Builds server, static Linux agents (amd64/arm64 + sha256), and frontend into dist.next,
# then swaps symlinks atomically so live traffic never hits an emptied dist/ directory.

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
RELEASE_ROOT="${OASIS_RELEASE_ROOT:-/opt/oasis}"
RELEASE_ID="${OASIS_RELEASE_ID:-$(date -u +%Y%m%d%H%M%S)}"
REL_DIR="${RELEASE_ROOT}/releases/${RELEASE_ID}"

mkdir -p "${REL_DIR}/bin" "${REL_DIR}/agents" "${REL_DIR}/web"

echo "[1/4] Building oasis-server (static Linux)..."
cd "${REPO_ROOT}"
CGO_ENABLED=0 GOOS=linux GOARCH="${TARGET_ARCH:-amd64}" go build -trimpath -ldflags="-s -w" -o "${REL_DIR}/bin/oasis-server" ./cmd/server

echo "[2/4] Building oasis-agent (linux/amd64 and linux/arm64)..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "${REL_DIR}/agents/oasis-agent-linux-amd64" ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "${REL_DIR}/agents/oasis-agent-linux-arm64" ./cmd/agent
(
  cd "${REL_DIR}/agents"
  sha256sum oasis-agent-linux-amd64 > oasis-agent-linux-amd64.sha256
  sha256sum oasis-agent-linux-arm64 > oasis-agent-linux-arm64.sha256
)

echo "[3/4] Building apps/web into dist.next..."
cd "${REPO_ROOT}/apps/web"
npm ci --no-audit --no-fund
npm run codegen
npm run build

rm -rf "${REL_DIR}/web/dist.next"
cp -a dist "${REL_DIR}/web/dist.next"
mv "${REL_DIR}/web/dist.next" "${REL_DIR}/web/dist"

echo "[4/4] Switching current release symlink atomically..."
ln -sfn "${REL_DIR}" "${RELEASE_ROOT}/current.next"
mv -Tf "${RELEASE_ROOT}/current.next" "${RELEASE_ROOT}/current"

echo "Release ${RELEASE_ID} activated at ${RELEASE_ROOT}/current"

# Prune old releases, keeping the 5 newest builds (never deleting the active REL_DIR).
if [[ -d "${RELEASE_ROOT}/releases" ]]; then
  mapfile -t old_rels < <(ls -1dt "${RELEASE_ROOT}/releases"/* 2>/dev/null | tail -n +6 || true)
  for old in "${old_rels[@]}"; do
    if [[ -n "${old}" && "${old}" != "${REL_DIR}" && -d "${old}" ]]; then
      rm -rf "${old}"
      echo "Pruned old release ${old}"
    fi
  done
fi
