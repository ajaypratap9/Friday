#!/usr/bin/env bash
# Clean uninstaller for FRIDAY Linux client (P16-04): preserves owner data by default unless --purge-data.
set -euo pipefail

DEST_ROOT=""
PURGE_DATA=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --destdir) DEST_ROOT="$2"; shift 2 ;;
    --purge-data) PURGE_DATA=1; shift ;;
    *) echo "Unknown option: $1" >&2; exit 2 ;;
  esac
done

PREFIX="${DEST_ROOT:-$HOME/.local}"
DATA_DIR="${DEST_ROOT:+$DEST_ROOT/share/friday-data}"
DATA_DIR="${DATA_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/friday}"
CONF_DIR="${DEST_ROOT:+$DEST_ROOT/etc/friday}"
CONF_DIR="${CONF_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/friday}"

# Only reconcile an opt-in launcher owned by this installation.
if [[ -z "$DEST_ROOT" ]]; then
  DESK_ENTRY="${XDG_CONFIG_HOME:-$HOME/.config}/autostart/friday-desk.desktop"
  if [[ -f "$DESK_ENTRY" ]] && grep -Fxq 'X-Friday-Desk=true' "$DESK_ENTRY" &&
      grep -Fq "$PREFIX/bin/friday-panel" "$DESK_ENTRY"; then
    python3 -I - "$PREFIX/bin" <<'PYTHON'
import sys
sys.path.insert(0, sys.argv[1])
from desk_mode import DeskMode
try:
    desk = DeskMode()
except BlockingIOError:
    sys.exit("Close FRIDAY Desk before uninstalling.")
try:
    if desk.recovery_pending:
        sys.exit("Check AC sleep settings before uninstalling.")
    desk.configure(False, False, False)
finally:
    desk.close()
PYTHON
  fi
fi

rm -f \
  "$PREFIX/bin/friday-linux" \
  "$PREFIX/bin/desk_probe.py" "$PREFIX/bin/desk_camera.py" "$PREFIX/bin/desk_power.py" "$PREFIX/bin/desk_mode.py" "$PREFIX/bin/desk_safety.py" \
  "$PREFIX/bin/desk_apps.py" "$PREFIX/bin/desk_input.py" "$PREFIX/bin/desk_controls.py" "$PREFIX/bin/desk_tasks.py" "$PREFIX/bin/friday-volunteer" "$PREFIX/bin/desk_dashboard.py" "$PREFIX/bin/desk_friends.html" "$PREFIX/bin/desk_dashboard.html" "$PREFIX/bin/desk_portal.py" \
  "$PREFIX/bin/desk_studio.py" "$PREFIX/bin/desk_lab.py" "$PREFIX/bin/desk_export.py" "$PREFIX/bin/desk_research.py" \
  "$PREFIX/bin/desk_board.py" "$PREFIX/bin/desk_gestures.py" "$PREFIX/bin/desk_practice.py" \
  "$PREFIX/bin/desk_hands.py" "$PREFIX/bin/friday-setup-hands" \
  "$PREFIX/bin/desk_displays.py" "$PREFIX/bin/desk_map.py" "$PREFIX/bin/desk_screens.py" \
  "$PREFIX/bin/desk_arrival.py" "$PREFIX/bin/desk_audio.py" "$PREFIX/bin/desk_presence.py" \
  "$PREFIX/bin/models/face_detection_yunet_2023mar.onnx" "$PREFIX/bin/models/LICENSE-yunet" \
  "$PREFIX/bin/friday-panel" \
  "$PREFIX/bin/friday-pc-agent" \
  "$PREFIX/bin/friday-voice-card" \
  "$PREFIX/share/applications/friday-assistant.desktop" \
  "$PREFIX/share/applications/friday-wake-toggle.desktop" \
  "$PREFIX/lib/systemd/user/friday-user.service" \
  "$PREFIX/lib/systemd/user/friday-pc-agent.service"

if [[ -z "$DEST_ROOT" ]]; then
  USER_SYSTEMD_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
  rm -f \
    "$USER_SYSTEMD_DIR/friday-user.service" \
    "$USER_SYSTEMD_DIR/friday-pc-agent.service"
fi

if [[ "$PURGE_DATA" -eq 1 ]]; then
  rm -rf "$DATA_DIR" "$CONF_DIR"
  echo "UNINSTALLED_AND_PURGED=1"
else
  echo "UNINSTALLED_RETAINED_DATA=$DATA_DIR"
fi
