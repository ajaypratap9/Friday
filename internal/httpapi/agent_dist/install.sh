#!/usr/bin/env bash
# Auto-detect Linux/macOS installer served by FRIDAY coordinator (GET /install or /install.sh).
# Usage:
#   curl -fsSL https://43.204.217.190:18443/install | bash -s -- --token <TOKEN>
set -euo pipefail

SERVER="__FRIDAY_SERVER_URL__"
TOKEN="${FRIDAY_DEV_TOKEN:-}"
NAME=""
DEVICE_ID=""
START_SERVICE="1"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --server) SERVER="${2%/}"; shift 2 ;;
    --token) TOKEN="$2"; shift 2 ;;
    --name) NAME="$2"; shift 2 ;;
    --device-id) DEVICE_ID="$2"; shift 2 ;;
    --no-start) START_SERVICE="0"; shift ;;
    *) echo "Unknown flag: $1" >&2; exit 2 ;;
  esac
done

OS_RAW="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH_RAW="$(uname -m)"
case "$OS_RAW" in
  linux*)  OS_KIND="linux" ;;
  darwin*) OS_KIND="macos" ;;
  *) echo "Unsupported OS for shell installer: $OS_RAW (use /install.ps1 on Windows)" >&2; exit 1 ;;
esac

echo "[FRIDAY Installer] Detected OS=${OS_KIND} ARCH=${ARCH_RAW} SERVER=${SERVER}"

if ! command -v python3 >/dev/null 2>&1; then
  echo "error: python3 is required. Install python3 and re-run." >&2
  exit 1
fi

INSTALL_DIR="${HOME}/.local/share/friday-agent"
CFG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/friday"
CERT_DIR="${HOME}/.local/share/friday/certs"
mkdir -p "$INSTALL_DIR" "$CFG_DIR" "$CERT_DIR" "${HOME}/.local/bin"

CURL_OPTS=(-fsSL)
if curl -fsS --max-time 4 "${SERVER}/healthz" >/dev/null 2>&1; then
  CURL_OPTS=(-fsSL)
else
  CURL_OPTS=(-fsSLk)
fi

curl "${CURL_OPTS[@]}" "${SERVER}/install/ca.crt" -o "${CERT_DIR}/ca.crt"
curl "${CURL_OPTS[@]}" "${SERVER}/install/agent.py" -o "${INSTALL_DIR}/friday_agent.py"
chmod 0755 "${INSTALL_DIR}/friday_agent.py"
ln -sf "${INSTALL_DIR}/friday_agent.py" "${HOME}/.local/bin/friday-agent"

if [[ -z "$TOKEN" && -t 0 ]]; then
  read -r -p "Paste your FRIDAY device/admin token: " TOKEN
fi
if [[ -z "$TOKEN" ]]; then
  echo "error: pass --token <FRIDAY_TOKEN> or set FRIDAY_DEV_TOKEN" >&2
  exit 1
fi

{
  printf 'FRIDAY_COORDINATOR_URL=%s\n' "$SERVER"
  printf 'FRIDAY_DEV_TOKEN=%s\n' "$TOKEN"
  printf 'FRIDAY_CA_FILE=%s\n' "${CERT_DIR}/ca.crt"
  [[ -n "$NAME" ]] && printf 'FRIDAY_DEVICE_NAME=%s\n' "$NAME"
  [[ -n "$DEVICE_ID" ]] && printf 'FRIDAY_DEVICE_ID=%s\n' "$DEVICE_ID"
} > "${CFG_DIR}/pc-agent.env"
chmod 0600 "${CFG_DIR}/pc-agent.env"

echo "[FRIDAY Installer] Testing connection to ${SERVER}..."
python3 "${INSTALL_DIR}/friday_agent.py" --once

BUNDLE_DIR="${INSTALL_DIR}/bundle"
FULL_LINUX_PC="0"
if [[ "$OS_KIND" == "linux" ]]; then
  mkdir -p "$BUNDLE_DIR"
  if curl "${CURL_OPTS[@]}" "${SERVER}/install/linux-bundle.tar.gz" -o "${INSTALL_DIR}/linux-bundle.tar.gz" 2>/dev/null; then
    tar -xzf "${INSTALL_DIR}/linux-bundle.tar.gz" -C "$BUNDLE_DIR"
    rm -f "${INSTALL_DIR}/linux-bundle.tar.gz"
    mkdir -p "${HOME}/.local/share/applications" "${HOME}/.local/bin/models"
    if [[ -d "${BUNDLE_DIR}/clients/linux/scripts" ]]; then
      cp -f "${BUNDLE_DIR}"/clients/linux/scripts/desk_*.py "${HOME}/.local/bin/" 2>/dev/null || true
      cp -f "${BUNDLE_DIR}"/clients/linux/scripts/desk_*.html "${HOME}/.local/bin/" 2>/dev/null || true
      cp -f "${BUNDLE_DIR}/clients/linux/scripts/panel_gtk4.py" "${HOME}/.local/bin/friday-panel" 2>/dev/null || true
      cp -f "${BUNDLE_DIR}/clients/linux/scripts/friday_pc_agent.py" "${HOME}/.local/bin/friday-pc-agent" 2>/dev/null || true
      cp -f "${BUNDLE_DIR}/clients/linux/scripts/friday_voice_card.py" "${HOME}/.local/bin/friday-voice-card" 2>/dev/null || true
      cp -f "${BUNDLE_DIR}/clients/linux/scripts/friday-setup-hands" "${HOME}/.local/bin/friday-setup-hands" 2>/dev/null || true
      cp -f "${BUNDLE_DIR}/clients/linux/scripts/friday-volunteer" "${HOME}/.local/bin/friday-volunteer" 2>/dev/null || true
      cp -rf "${BUNDLE_DIR}/clients/linux/scripts/models/"* "${HOME}/.local/bin/models/" 2>/dev/null || true
      chmod 0755 "${HOME}/.local/bin"/friday-* 2>/dev/null || true
    fi
    if [[ -f "${BUNDLE_DIR}/workers/jobs/vision_desktop_agent.py" ]]; then
      cp -f "${BUNDLE_DIR}/workers/jobs/vision_desktop_agent.py" "${INSTALL_DIR}/vision_desktop_agent.py"
    fi
    if ! grep -q '^FRIDAY_REPO_ROOT=' "${CFG_DIR}/pc-agent.env"; then
      printf 'FRIDAY_REPO_ROOT=%s\n' "$BUNDLE_DIR" >> "${CFG_DIR}/pc-agent.env"
    fi
    if [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]] && python3 -c "import gi, numpy" >/dev/null 2>&1; then
      FULL_LINUX_PC="1"
    fi
  fi
fi

if [[ "$START_SERVICE" == "1" ]]; then
  if [[ "$OS_KIND" == "linux" ]] && command -v systemctl >/dev/null 2>&1; then
    UNIT_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
    mkdir -p "$UNIT_DIR"
    if [[ "$FULL_LINUX_PC" == "1" && -x "${HOME}/.local/bin/friday-pc-agent" ]]; then
      systemctl --user disable --now friday-agent.service >/dev/null 2>&1 || true
      cat > "${UNIT_DIR}/friday-pc-agent.service" <<EOF
[Unit]
Description=FRIDAY Linux PC Agent (Desktop Control, Claims & Wake Word)
After=graphical-session.target network-online.target
Wants=network-online.target

[Service]
Type=simple
Environment=DISPLAY=${DISPLAY:-:0}
Environment=WAYLAND_DISPLAY=${WAYLAND_DISPLAY:-wayland-0}
Environment=PYTHONUNBUFFERED=1
ExecStart=${HOME}/.local/bin/friday-pc-agent
Restart=on-failure
RestartSec=3s
TimeoutStopSec=8s

[Install]
WantedBy=default.target
EOF
      systemctl --user daemon-reload
      systemctl --user enable --now friday-pc-agent.service
      echo "[FRIDAY Installer] Full desktop service active: friday-pc-agent.service"
    else
      systemctl --user disable --now friday-pc-agent.service >/dev/null 2>&1 || true
      cat > "${UNIT_DIR}/friday-agent.service" <<EOF
[Unit]
Description=FRIDAY Cross-OS Companion Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/bin/env python3 ${INSTALL_DIR}/friday_agent.py
Restart=on-failure
RestartSec=4s

[Install]
WantedBy=default.target
EOF
      systemctl --user daemon-reload
      systemctl --user enable --now friday-agent.service
      echo "[FRIDAY Installer] systemd user service started: friday-agent.service"
    fi
  elif [[ "$OS_KIND" == "macos" ]]; then
    PLIST_DIR="${HOME}/Library/LaunchAgents"
    mkdir -p "$PLIST_DIR"
    cat > "${PLIST_DIR}/com.ajay.friday.agent.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.ajay.friday.agent</string>
  <key>ProgramArguments</key><array>
    <string>/usr/bin/env</string><string>python3</string><string>${INSTALL_DIR}/friday_agent.py</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
</dict></plist>
EOF
    launchctl unload "${PLIST_DIR}/com.ajay.friday.agent.plist" 2>/dev/null || true
    launchctl load "${PLIST_DIR}/com.ajay.friday.agent.plist"
    echo "[FRIDAY Installer] macOS LaunchAgent started: com.ajay.friday.agent"
  fi
fi

echo "[FRIDAY Installer] Done! Device is now enrolled in FRIDAY Admin Console."
