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

rm -f \
  "$PREFIX/bin/friday-linux" \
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
