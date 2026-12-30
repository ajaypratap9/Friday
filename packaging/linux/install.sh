#!/usr/bin/env bash
# Reproducible user-scoped Linux package installer for FRIDAY (R21, P16-04).
set -euo pipefail

DEST_ROOT=""
BIN_SRC=""
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --destdir) DEST_ROOT="$2"; shift 2 ;;
    --bin-src) BIN_SRC="$2"; shift 2 ;;
    *) echo "Unknown option: $1" >&2; exit 2 ;;
  esac
done

PREFIX="${DEST_ROOT:-$HOME/.local}"
DATA_DIR="${DEST_ROOT:+$DEST_ROOT/share/friday-data}"
DATA_DIR="${DATA_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/friday}"
CONF_DIR="${DEST_ROOT:+$DEST_ROOT/etc/friday}"
CONF_DIR="${CONF_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/friday}"

mkdir -p "$PREFIX/bin" "$PREFIX/share/applications" "$PREFIX/lib/systemd/user" "$DATA_DIR" "$CONF_DIR"

if [[ -n "$BIN_SRC" && -x "$BIN_SRC" ]]; then
  install -m 0755 "$BIN_SRC" "$PREFIX/bin/friday-linux"
elif [[ -x "$REPO_ROOT/clients/linux/target/debug/friday-linux" ]]; then
  install -m 0755 "$REPO_ROOT/clients/linux/target/debug/friday-linux" "$PREFIX/bin/friday-linux"
elif [[ -z "$DEST_ROOT" ]]; then
  echo "Build friday-linux first or supply --bin-src. Existing programs preserved." >&2
  exit 1
else
  install -m 0755 <(printf '#!/usr/bin/env sh\necho "friday-linux stub installed clean"\n') "$PREFIX/bin/friday-linux"
fi

for module in desk_probe desk_camera desk_power desk_mode desk_safety desk_arrival desk_faces desk_audio desk_presence desk_displays desk_map desk_screens desk_board desk_lab desk_studio desk_export desk_research desk_practice desk_hands desk_gestures desk_apps desk_input desk_controls desk_tasks desk_dashboard desk_web_api desk_portal desk_release; do
  install -m 0644 "$REPO_ROOT/clients/linux/scripts/$module.py" "$PREFIX/bin/$module.py"
done
for asset in desk_dashboard.html desk_friends.html; do
  install -m 0644 "$REPO_ROOT/clients/linux/scripts/$asset" "$PREFIX/bin/$asset"
done
mkdir -p "$PREFIX/bin/models"
for asset in face_detection_yunet_2023mar.onnx LICENSE-yunet; do
  install -m 0644 "$REPO_ROOT/clients/linux/scripts/models/$asset" "$PREFIX/bin/models/$asset"
done
install -m 0755 "$REPO_ROOT/clients/linux/scripts/friday-volunteer" "$PREFIX/bin/friday-volunteer"
install -m 0755 "$REPO_ROOT/clients/linux/scripts/friday-setup-hands" "$PREFIX/bin/friday-setup-hands"
install -m 0755 "$REPO_ROOT/clients/linux/scripts/panel_gtk4.py" "$PREFIX/bin/friday-panel"
install -m 0755 "$REPO_ROOT/clients/linux/scripts/friday_pc_agent.py" "$PREFIX/bin/friday-pc-agent"
install -m 0755 "$REPO_ROOT/clients/linux/scripts/friday_voice_card.py" "$PREFIX/bin/friday-voice-card"
install -m 0644 "$REPO_ROOT/packaging/linux/friday-admin.desktop" "$PREFIX/share/applications/friday-admin.desktop"
install -m 0644 "$REPO_ROOT/packaging/linux/friday-assistant.desktop" "$PREFIX/share/applications/friday-assistant.desktop"
install -m 0644 "$REPO_ROOT/packaging/linux/friday-wake-toggle.desktop" "$PREFIX/share/applications/friday-wake-toggle.desktop"
install -m 0644 "$REPO_ROOT/packaging/linux/friday-user.service" "$PREFIX/lib/systemd/user/friday-user.service"
install -m 0644 "$REPO_ROOT/packaging/linux/friday-pc-agent.service" "$PREFIX/lib/systemd/user/friday-pc-agent.service"

# When installing directly into user home (no --destdir), also expose systemd units in ~/.config/systemd/user
if [[ -z "$DEST_ROOT" ]]; then
  USER_SYSTEMD_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
  mkdir -p "$USER_SYSTEMD_DIR"
  install -m 0644 "$REPO_ROOT/packaging/linux/friday-user.service" "$USER_SYSTEMD_DIR/friday-user.service"
  install -m 0644 "$REPO_ROOT/packaging/linux/friday-pc-agent.service" "$USER_SYSTEMD_DIR/friday-pc-agent.service"
fi

# Write non-secret runtime defaults (never copy .env API keys into package dirs)
if [[ ! -e "$CONF_DIR/ai-mode.env" ]]; then
cat >"$CONF_DIR/ai-mode.env" <<'EOF'
FRIDAY_AI_ENABLED=1
FRIDAY_COORD_URL=https://43.204.217.190:18443
FRIDAY_COORDINATOR_URL=https://43.204.217.190:18443
EOF
fi

echo "INSTALLED_PREFIX=$PREFIX"
echo "DATA_DIR=$DATA_DIR"
