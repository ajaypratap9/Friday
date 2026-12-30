#!/usr/bin/env bash
# Safe repeatable VPS deployment script for fridayd + embedded /admin console + FCM refresh timer.
set -euo pipefail

REPO_DIR="${FRIDAY_VPS_REPO:-/opt/friday}"
DB_PATH="${FRIDAY_DB_PATH:-/var/lib/friday/friday.db}"
BIN_PATH="${FRIDAY_BIN_PATH:-/usr/local/bin/fridayd}"
BACKUP_PATH="${DB_PATH}.bak-$(date +%Y%m%d-%H%M%S)"

echo "[1/5] Backing up database to ${BACKUP_PATH}"
if [ -f "$DB_PATH" ]; then
  sudo cp "$DB_PATH" "$BACKUP_PATH"
fi

echo "[2/5] Pulling latest main and building fridayd"
cd "$REPO_DIR"
sudo git pull origin main
sudo go build -o "${BIN_PATH}.new" ./cmd/fridayd
sudo mv -f "${BIN_PATH}.new" "$BIN_PATH"

echo "[3/5] Installing FCM refresh timer if service account exists"
if [ -f /etc/friday/fcm-sa.json ]; then
  sudo cp "$REPO_DIR/packaging/vps/friday-fcm-refresh.service" /etc/systemd/system/
  sudo cp "$REPO_DIR/packaging/vps/friday-fcm-refresh.timer" /etc/systemd/system/
  sudo chown friday:friday /etc/friday/fcm-sa.json
  sudo chmod 600 /etc/friday/fcm-sa.json
  sudo systemctl daemon-reload
  sudo systemctl enable --now friday-fcm-refresh.timer
  sudo systemctl start friday-fcm-refresh.service
else
  echo "Notice: /etc/friday/fcm-sa.json not found; skipping FCM timer activation."
fi

echo "[4/5] Restarting fridayd"
sudo systemctl restart fridayd
sleep 2

echo "[5/5] Verifying endpoints"
curl -fsSk https://127.0.0.1:18443/healthz && echo ""
curl -fsSk https://127.0.0.1:18443/readyz && echo ""
HTTP_ADMIN="$(curl -sSk -o /dev/null -w '%{http_code}' https://127.0.0.1:18443/admin)"
echo "GET /admin -> HTTP ${HTTP_ADMIN}"
test "$HTTP_ADMIN" = "200"
echo "VPS deploy complete."
