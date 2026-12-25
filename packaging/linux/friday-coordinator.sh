#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="${FRIDAY_REPO_ROOT:-/home/ajay/Documents/FRIDAY}"
CERT_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/friday/certs"
DATA_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/friday"
mkdir -p "$DATA_DIR"

BIN_PATH="${FRIDAYD_BIN:-$HOME/.local/bin/fridayd}"
if [[ ! -x "$BIN_PATH" ]]; then
  echo "fridayd binary not found at $BIN_PATH" >&2
  exit 1
fi

export FRIDAY_EXTERNAL_PC_AGENT="${FRIDAY_EXTERNAL_PC_AGENT:-1}"
cd "$REPO_ROOT"
exec "$BIN_PATH" \
  --listen 0.0.0.0:18443 \
  --allow-non-loopback \
  --tls-cert "$CERT_DIR/server.crt" \
  --tls-key "$CERT_DIR/server.key" \
  --loopback-listen 127.0.0.1:18080 \
  --enable-local-worker \
  --db "$DATA_DIR/friday-local.db" \
  --dev-owner "${FRIDAY_ADMIN_USER:-ajay}" \
  --dev-token "${FRIDAY_DEV_TOKEN:-personal-usb-tok}" \
  --providers-config "$REPO_ROOT/config/providers.live.json" \
  --env-file "$REPO_ROOT/.env"
