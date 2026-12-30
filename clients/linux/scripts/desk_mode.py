"""D01 main-loop controller. Capture starts only after local setup."""
import fcntl
import json
import os
from pathlib import Path
import sys
import time

from desk_camera import Camera, CameraError, camera_key
from desk_power import Awake, Session
from desk_safety import atomic_write, checkpoint, panel_stop, state_dir


def autostart(enable):
    """Own only the launcher created by this panel."""
    config = Path(os.getenv("XDG_CONFIG_HOME") or Path.home() / ".config")
    path = config / "autostart/friday-desk.desktop"
    marker = "X-Friday-Desk=true"
    if path.exists() and marker not in path.read_text().splitlines():
        raise RuntimeError("Launcher belongs to another app")
    if enable:
        script = Path(__file__).resolve().with_name("panel_gtk4.py")
        if not script.is_file():
            script = script.with_name("friday-panel")
        def quote(arg):
            if any(ch in str(arg) for ch in '\n\r"\\$`%'):
                raise ValueError("Unsupported launcher path")
            return '"' + str(arg) + '"'
        atomic_write(path, "[Desktop Entry]\nType=Application\nName=FRIDAY Desk\n"
                     + marker + "\nExec=" + quote(sys.executable) + " " + quote(script)
                     + " --desk-login\nTerminal=false\n")
    else:
        path.unlink(missing_ok=True)


class DeskMode:
    def __init__(self, camera=None, power=None, session=None, clock=time.monotonic,
                 identify=camera_key):
        self.root = state_dir()
        self.root.mkdir(mode=0o700, parents=True, exist_ok=True)
        self.owner = (self.root / "owner.lock").open("a")
        try:
            fcntl.flock(self.owner, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            self.owner.close()
            raise
        self.camera = camera or Camera()
        self.power = power or Awake()
        self.session = session
        self.clock = clock
        self.identify = identify
        self.config = self.root / "options.json"
        self.approval = self.root / "led-confirmed"
        self.mode = self.awake = self.locked_ok = False
        self.trial = self.key = self.boundary = None
        self.gesture_only = False
        self.gesture_pending = False
        self.fault = self.warning = ""
        self.reason = "Desk Mode off"
        self.locked = True
        self.allowed = False
        self.paused = False
        self.next_check = 0
        self.before_sleep = None
        try:
            if self.config.exists():
                opts = json.loads(self.config.read_text())
                self.mode = opts.get("mode") is True
                self.awake = opts.get("awake") is True
                self.locked_ok = opts.get("locked") is True
            if self.mode and self.approval.exists():
                self.key = self.approval.read_text().strip() or None
        except (OSError, ValueError, AttributeError):
            self.mode = False
            self.warning = "Check local desk preferences."
        self.recovery_pending = not self._power(False)
        if not self.mode and (self.root / "boundary.json").exists():
            self._mark("Desk Mode off", False)

    def _mark(self, reason, blocked):
        if (reason, blocked) != self.boundary:
            checkpoint(reason, blocked)
            self.boundary = reason, blocked

    def _power(self, enable):
        try:
            self.power.apply(enable)
            self.warning = "AC setting changed externally. Keeping it." if self.power.changed else ""
        except Exception:
            self.warning = "Check GNOME AC sleep settings. Recovery pending."
            return False
        return True

    def configure(self, mode, awake, locked):
        if not mode:
            self.camera_off()
            self._release()
            self._mark("Desk Mode off", False)
        self.mode, self.awake, self.locked_ok = mode, awake, locked
        atomic_write(self.config, json.dumps(dict(mode=mode, awake=awake, locked=locked)))
        autostart(mode)
        self.refresh()

    def _release(self):
        self._drop()
        self.recovery_pending = not self._power(False)
        if self.session:
            self.session.close()

    def _drop(self):
        self.camera.close()
        self.trial = None
        self.gesture_only = False
        self.gesture_pending = False

    def camera_off(self):
        self.key = None
        self.paused = False
        self.fault = ""
        self._drop()
        if self.approval.exists():
            atomic_write(self.approval, "")

    def pause_call(self):
        self.paused = True
        self._drop()

    def retry(self):
        self.paused = False
        self.fault = ""
        if self.key:
            self.refresh()
        else:
            self.test_led()

    def stop(self):
        # Stop fences actions independently of the camera preference.
        panel_stop()

    def test_led(self):
        self.camera_off()
        self.refresh()
        if not self.mode or self.reason or self.locked or not self.allowed:
            return
        self.trial = self.clock() + 10
        self._start()

    def confirm(self):
        self.refresh()
        if ((self.gesture_pending or (self.trial is not None and self.clock() < self.trial)) and
                self.camera.latest is not None and not self.locked and self.allowed):
            if self.trial_key != self.identify():
                self.camera_off()
                return
            if not self.gesture_only:
                atomic_write(self.approval, self.trial_key)
                self.key = self.trial_key
            self.trial = None
            self.gesture_pending = False

    def begin_gesture(self, *, sketch=False):
        """Only explicit foreground tracking is untimed. Sketch capture stays bounded."""
        if self.paused or self.trial is not None or self.gesture_only:
            return
        self.fault = ""
        self.gesture_only = not self.key
        self.refresh()
        if self.reason or self.locked or not self.allowed:
            return
        if self.gesture_only:
            if sketch:
                self.trial = self.clock() + 10
            else:
                self.gesture_pending = True
            self._start(fast=True)
        else:
            self.gesture_rate(True)

    def end_gesture(self):
        if self.gesture_only:
            self._drop()
        elif self.camera.fast:
            self.gesture_rate(False)
        if not self.mode:
            if self.session:
                self.session.close()
            self.reason = "Desk Mode off"
            self.allowed = False
            self.locked = True

    def gesture_rate(self, enable):
        if self.camera.pipe is None or self.camera.fast == enable:
            return
        self.refresh()
        if self.camera.pipe is None or self.trial is not None or not self.key:
            return
        if enable and (not self.allowed or self.locked or self.reason or self.paused):
            return
        self.camera.close()
        if not self.locked and not self.reason and self.allowed and not self.paused:
            self._start(enable)

    def _start(self, fast=False):
        try:
            device = self.identify()
            if self.trial is not None or self.gesture_pending:
                self.trial_key = device
            elif not self.key or self.key != device:
                raise CameraError("Camera changed. Repeat LED setup.")
            if fast:
                self.camera.start(fast=True)
            else:
                self.camera.start()
            if self.identify() != device:
                raise CameraError("Camera changed. Repeat LED setup.")
        except Exception as exc:
            self._failed(exc)

    def _failed(self, exc):
        self._drop()
        self.fault = str(exc) if isinstance(exc, CameraError) else "Check GStreamer and webcam access. Retry when ready."

    def on_sleep(self, preparing):
        self._drop()
        self.reason = "Suspending" if preparing else "Checking session after wake"
        try:
            if self.mode:
                self._mark(self.reason, True)
        finally:
            self.recovery_pending = not self._power(False)
            self.next_check = 0
            if preparing and self.before_sleep:
                self.before_sleep()

    def refresh(self):
        self.next_check = self.clock() + 0.5
        if not self.mode and not self.gesture_only:
            self.reason = "Desk Mode off"
            return
        try:
            if self.session is None:
                self.session = Session(self.on_sleep)
            self.reason, self.locked, self.allowed = self.session.status()
        except Exception:
            self.reason, self.locked, self.allowed = "Check local GNOME and logind access", True, False
            if self.session:
                self.session.close()
            self.next_check = self.clock() + 5

        block = self.reason or ("Session locked" if self.locked else "")
        if self.mode:
            self._mark(block or "Session ready", bool(block))
        if self.reason or not self.allowed or (self.locked and (
                not self.locked_ok or self.trial is not None or self.gesture_only)):
            self._drop()
        if not self.mode:
            return
        if self.recovery_pending:
            self.recovery_pending = not self._power(False)
        if not self.recovery_pending:
            self.recovery_pending = not self._power(self.awake and not self.reason)
        if (self.key and not self.reason and not self.locked and self.allowed
                and not self.paused and not self.fault and self.camera.pipe is None):
            self._start()

    def tick(self):
        if self.trial is not None and self.clock() >= self.trial:
            if self.gesture_only:
                self._failed(CameraError("Webcam light check timed out. Start tracking again."))
            else:
                self.camera_off()
        if (self.mode or self.gesture_only) and self.clock() >= self.next_check:
            self.refresh()
        if self.camera.pipe is not None:
            try:
                self.camera.poll()
            except Exception as exc:
                self._failed(exc)

    def status(self):
        if self.gesture_pending:
            status = "Gesture preview · Confirm the webcam light to arm"
        elif self.trial is not None:
            status = f"Check the physical webcam LED now · {max(0, int(self.trial - self.clock()))}s"
        elif self.camera.pipe is not None:
            rate = "640×480 · up to 30 fps" if getattr(self.camera,"fast",False) else "320×240 · 3 fps"
            status = (f"{self.camera.path} · {rate} · first frame {self.camera.latency_ms} ms"
                      if self.camera.latest else "Waiting for first frame")
        elif self.reason:
            status = self.reason
        elif self.paused:
            status = "Released for a call. Retry when finished."
        elif self.fault:
            status = self.fault
        elif self.locked:
            status = "Waiting for unlock"
        elif not self.allowed:
            status = "Camera disabled in GNOME Privacy"
        else:
            status = "Run the LED test to enable"
        power = "AC awake" if self.power.active and not self.power.changed else "System sleep policy"
        return "  ·  ".join(filter(bool, (status, power, self.warning)))

    def close(self):
        if self.owner.closed:
            return
        try:
            self._release()
            if self.mode:
                self._mark("Panel closed", False)
        finally:
            self.owner.close()
