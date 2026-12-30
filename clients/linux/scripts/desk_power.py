"""Local GNOME policy. No display, lock, battery, or manual sleep overrides."""
import json
import os
from pathlib import Path

from gi.repository import GLib, Gio
from desk_probe import power_state, read
from desk_safety import atomic_write, state_dir


def settings(schema):
    source = Gio.SettingsSchemaSource.get_default()
    if not source or not source.lookup(schema, True):
        raise RuntimeError("GNOME settings unavailable")
    return Gio.Settings.new(schema)


class Awake:
    key = "sleep-inactive-ac-timeout"

    def __init__(self, config=None):
        self.config = config
        self.journal = state_dir() / "original-ac.json"
        self.active = False
        self.changed = False

    def apply(self, enable):
        # An interrupted write is recovered before any new override.
        if not enable and not self.journal.exists():
            self.active = self.changed = False
            return
        if self.config is None:
            self.config = settings("org.gnome.settings-daemon.plugins.power")
        config = self.config
        value = config.get_int(self.key)
        if not enable:
            old = json.loads(self.journal.read_text())
            if value == 0:
                if old["explicit"]:
                    if not config.set_int(self.key, old["seconds"]):
                        raise RuntimeError("AC restore denied")
                else:
                    config.reset(self.key)
                Gio.Settings.sync()
                if config.get_int(self.key) != old["seconds"] and old["explicit"]:
                    raise RuntimeError("Check AC sleep settings")
                if not old["explicit"] and config.get_user_value(self.key) is not None:
                    raise RuntimeError("Check AC sleep settings")
            self.journal.unlink()
            self.active = self.changed = False
            return
        if self.active:
            if value != 0:
                # The user changed this setting while active. Respect that change.
                self.journal.unlink(missing_ok=True)
                self.changed = True
            return
        if value != 0:
            if not config.is_writable(self.key):
                raise RuntimeError("AC settings are managed")
            atomic_write(self.journal, json.dumps(dict(seconds=value,
                         explicit=config.get_user_value(self.key) is not None)))
            if not config.set_int(self.key, 0):
                raise RuntimeError("Cannot change AC sleep timeout")
            Gio.Settings.sync()
            if config.get_int(self.key) != 0:
                raise RuntimeError("AC override not applied")
        self.active = True


def power_issue(root=Path("/sys/class"), lids=Path("/proc/acpi/button/lid")):
    data = power_state(root)
    if data["ac"] is not True:
        return "AC disconnected or unknown"
    for b in data["batteries"]:
        if b["percent"] is not None and b["percent"] <= 5:
            return "Critical battery"
    for level in (root / "power_supply").glob("*/capacity_level"):
        if read(level) == "Critical":
            return "Critical battery"
    states = list(lids.glob("*/state"))
    if not states or any((read(s) or "").split()[-1:] != ["open"] for s in states):
        return "Lid closed or unknown"
    return ""


class Session:
    name = "org.freedesktop.login1"
    path = "/org/freedesktop/login1"
    manager = name + ".Manager"
    interface = name + ".Session"

    def __init__(self, on_sleep):
        self.on_sleep = on_sleep
        self.delay = None
        self.subscription = None
        self.bus = None
        self.sleeping = False
        self.privacy = settings("org.gnome.desktop.privacy")

    def _call(self, path, interface, method, params):
        return self.bus.call_sync(self.name, path, interface, method, params, None,
                                  Gio.DBusCallFlags.NO_AUTO_START, 500, None).unpack()[0]

    def _delay(self):
        # logind delay lock only. Release immediately after the local checkpoint.
        reply, fds = self.bus.call_with_unix_fd_list_sync(
            self.name, self.path, self.manager, "Inhibit",
            GLib.Variant("(ssss)", ("sleep", "FRIDAY Desk", "Release camera", "delay")),
            None, Gio.DBusCallFlags.NO_AUTO_START, 500, None, None)
        self.delay = fds.get(reply.unpack()[0])

    def connect(self):
        self.bus = Gio.bus_get_sync(Gio.BusType.SYSTEM, None)
        session_id = os.getenv("XDG_SESSION_ID")
        self.session = (self._call(self.path, self.manager, "GetSession",
                                   GLib.Variant("(s)", (session_id,)))
                        if session_id else self.path + "/session/auto")
        self.subscription = self.bus.signal_subscribe(
            self.name, self.manager, "PrepareForSleep", self.path, None,
            Gio.DBusSignalFlags.NONE, self._prepare)
        try:
            self._delay()
            self.sleeping = self._call(self.path, "org.freedesktop.DBus.Properties", "Get",
                                       GLib.Variant("(ss)", (self.manager, "PreparingForSleep")))
            if self.sleeping:
                self._release()
        except Exception:
            self.close()
            raise

    def _release(self):
        if self.delay is not None:
            os.close(self.delay)
            self.delay = None

    def _prepare(self, connection, sender, path, iface, name, params):
        self.sleeping = params.unpack()[0]
        if self.sleeping:
            try:
                self.on_sleep(True)
            finally:
                self._release()
        else:
            # Re-resolve the session and re-arm the delay on the next refresh.
            self.close()
            self.on_sleep(False)

    def status(self):
        if self.subscription is None:
            self.connect()
        if self.sleeping:
            return "Suspending", True, False
        props = self._call(self.session, "org.freedesktop.DBus.Properties", "GetAll",
                           GLib.Variant("(s)", (self.interface,)))
        if (props.get("Active") is not True or props.get("Remote") is not False
                or props.get("Type") not in ("wayland", "x11")
                or props.get("User", [-1])[0] != os.getuid() or "LockedHint" not in props):
            return "Waiting for local graphical session", True, False
        return power_issue(), props["LockedHint"], not self.privacy.get_boolean("disable-camera")

    def close(self):
        self._release()
        if self.subscription is not None:
            self.bus.signal_unsubscribe(self.subscription)
            self.subscription = None
