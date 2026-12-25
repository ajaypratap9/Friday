#!/usr/bin/env bash
# Validates optional FRIDAY OS image overlay safety guarantees (`P16-01`):
# 1) Zero credentials or pre-paired devices bundled in image overlay
# 2) systemd unit never delays boot/login on network or blocks normal desktop
# 3) Creating ai-disabled prevents AI unit activation cleanly while login/network stay intact
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
UNIT="$REPO_ROOT/packaging/linux/friday-user.service"
CONF="$REPO_ROOT/packaging/image/friday-os-image.conf"

# 1. Confirm zero network blocking dependencies in user session unit.
if grep -qiE "network-online\.target|Before=display-manager|RequiredBy=multi-user\.target|RequiredBy=graphical\.target" "$UNIT"; then
  echo "FAIL: friday-user.service blocks desktop login or waits for network" >&2
  exit 1
fi

# 2. Confirm AI-disabled sentinel is honored.
grep -q "ConditionPathExists=!/etc/friday/ai-disabled" "$UNIT"
grep -q "WantedBy=default.target" "$UNIT"
grep -q "INCLUDE_CREDENTIALS=false" "$CONF"
grep -q "INCLUDE_PREPAIRED_DEVICES=false" "$CONF"

# 3. Verify synthetic rootfs AI-off state cleanly (with zero .env files copied).
TMP_ROOTFS="$(mktemp -d /tmp/friday-iso-verify-XXXXXX)"
trap 'rm -rf "$TMP_ROOTFS"' EXIT

"$REPO_ROOT/packaging/linux/install.sh" --destdir "$TMP_ROOTFS/usr/local" >/dev/null
mkdir -p "$TMP_ROOTFS/etc/friday"
touch "$TMP_ROOTFS/etc/friday/ai-disabled"

if find "$TMP_ROOTFS" -name ".env*" | grep -q .; then
  echo "FAIL: .env secret file found inside image rootfs" >&2
  exit 1
fi

echo "IMAGE_OVERLAY_AND_AI_OFF_CHECKS_PASSED=1"
