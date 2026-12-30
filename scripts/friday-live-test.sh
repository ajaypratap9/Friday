#!/usr/bin/env bash
# Run in the user's graphical session. Do not start any background service.
set -eu
cd "$(dirname "$0")/.."
if [[ $(id -u) == 0 ]]; then
  echo 'Use your regular GNOME login, without sudo.' >&2
  exit 1
fi
setup=0
cloud=0
for option in "$@"; do
  case "$option" in
    --setup-hands) setup=1 ;;
    --cloud) cloud=1 ;;
    *) echo 'Usage: bash scripts/friday-live-test.sh [--setup-hands] [--cloud]' >&2; exit 2 ;;
  esac
done
export PYTHONPATH="$PWD/clients/linux/scripts:$PWD"
python3 clients/linux/scripts/desk_probe.py
if ((cloud)); then
  echo "Checking the configured coordinator. This read-only test requests the public BeUnwrapd homepage."
  python3 scripts/friday-cloud-test.py || echo 'Cloud test unavailable. Continuing local tests.'
fi
python3 - <<'PY'
import gi, sys
gi.require_version("Gtk","4.0")
from gi.repository import Gtk, Gdk
Gtk.init_check()
if Gdk.Display.get_default() is None:
    sys.exit("No accessible graphical display. Use a terminal in the signed-in desktop session.")
PY
echo "Starting the local Chromium benchmark. Leave the test window in focus."
node --experimental-strip-types workers/jobs/speed_probe.ts || echo 'Chromium test failed. Continuing to the gesture panel.'
hands="${XDG_DATA_HOME:-$HOME/.local/share}/friday/hands"
if [[ ! -s "$hands/hand_landmarker.task" || ! -x "$hands/venv/bin/python" ]]; then
  if ((setup)); then
    echo 'Installing the hand model in your user data directory. No camera capture during setup.'
    bash clients/linux/scripts/friday-setup-hands || echo 'Hand setup failed. Keyboard practice is still available.'
  else
    echo 'Hand model missing. Add --setup-hands for the local MediaPipe installation.'
  fi
fi
echo "Connect the charger and open the lid. In Gestures, choose your hand and press Start tracking."
echo "If prompted, click LED is on only when the webcam light is visible. C calibrates and G arms the board."
echo "Pinch and release to select. Ctrl+Shift+K switches the camera off."
exec python3 clients/linux/scripts/panel_gtk4.py --gestures
