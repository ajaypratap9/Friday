"""Local controller ownership and live desktop observation, independent of the model."""
from contextlib import contextmanager
from dataclasses import dataclass, field
import fcntl
import math
import os
import re
import time

if __package__:
    from .desk_safety import ActionFence, LocalStop, state_dir, atomic_write
else:
    from desk_safety import ActionFence, LocalStop, state_dir, atomic_write


def paused():
    return (state_dir()/"desktop-paused").exists()


def set_paused(value):
    root = state_dir()
    if value:
        atomic_write(root/"desktop-paused","1")
    atomic_write(root/"input-generation",str(time.time_ns()))
    if not value:
        (root/"desktop-paused").unlink(missing_ok=True)


@contextmanager
def owner():
    """Nonblocking, per user. Process exit automatically drops the lease."""
    root = state_dir()
    root.mkdir(mode=0o700,parents=True,exist_ok=True)
    with (root/"input.lock").open("a") as lock:
        try:
            fcntl.flock(lock,fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as exc:
            raise LocalStop("Another controller is active") from exc
        yield


class DesktopFence(ActionFence):
    def __init__(self):
        super().__init__(watch_layout=True)

    def snapshot(self):
        if paused():
            raise LocalStop("Local takeover")
        try:
            gen = (state_dir()/"input-generation").read_bytes()
        except FileNotFoundError:
            gen = b""
        except OSError as exc:
            raise LocalStop() from exc
        return super().snapshot(),gen


class Held:
    """Always send releases, even if revocation interrupts a press or chord."""
    def __init__(self, send):
        self.send = send
        self.down = []

    def release(self):
        failed = []
        while self.down:
            item = self.down.pop()
            try:
                self.send(*item,False)
            except Exception:
                failed.append(item)
        if failed:
            self.down = failed[::-1]
            raise LocalStop("Could not confirm release")

    def chord(self, kind, codes, guard, delay=.02):
        try:
            for code in codes:
                guard()
                self.down.append((kind,code))
                self.send(kind,code,True)
                time.sleep(delay)
        finally:
            self.release()


@dataclass(frozen=True)
class Surface:
    pid: int
    path: str
    app: str
    title: str = field(repr=False)
    box: tuple
    focus: tuple
    capabilities: frozenset = field(compare=False,default_factory=frozenset)
    controls: tuple = field(default=(),repr=False)

    def contains(self, x, y):
        a,b,w,h = self.box
        return a <= x < a+w and b <= y < b+h


def surface():
    """Return only a unique visible, non-modal window. No text values or pixels."""
    import gi
    gi.require_version("Atspi","2.0")
    from gi.repository import Atspi
    S = Atspi.StateType
    Atspi.set_timeout(100,100)
    desktop = Atspi.get_desktop(0)
    active = []
    deadline = time.monotonic()+.45
    for i in range(desktop.get_child_count()):
        app = desktop.get_child_at_index(i)
        if not app:
            continue
        for j in range(app.get_child_count()):
            if time.monotonic() > deadline:
                raise LocalStop("Focus timeout")
            win = app.get_child_at_index(j)
            if win and win.get_state_set().contains(S.ACTIVE):
                active.append((app,win))
    if len(active) != 1:
        raise LocalStop("Ambiguous active window")
    app,win = active[0]
    st = win.get_state_set()
    if (not st.contains(S.SHOWING) or not st.contains(S.VISIBLE) or st.contains(S.MODAL)
            or win.get_role() not in {Atspi.Role.FRAME, Atspi.Role.WINDOW}):
        raise LocalStop("Dialog or hidden window")
    name = app.get_name() or ""
    title = win.get_name() or ""
    ext = win.get_component_iface().get_extents(Atspi.CoordType.SCREEN)
    pid = int(app.get_process_id())
    if (not name or not title or not win.path or pid <= 0 or min(ext.width,ext.height) <= 0
            or min(ext.x,ext.y) <= -100000 or re.search(r'password|passcode|sign.in|log.in|authentication|unlock',title,re.I)):
        raise LocalStop("Uncertain surface")
    stack = [win]
    focus = []
    controls = []
    capabilities = set()
    seen = 0
    while stack:
        seen += 1
        if time.monotonic() > deadline or seen > 700:
            raise LocalStop("Incomplete focus check")
        node = stack.pop()
        st = node.get_state_set()
        if not st.contains(S.SHOWING) or not st.contains(S.VISIBLE):
            continue
        role = node.get_role()
        if role in {Atspi.Role.PASSWORD_TEXT,Atspi.Role.DIALOG,Atspi.Role.ALERT}:
            raise LocalStop("Private control")
        if st.contains(S.FOCUSED) or st.contains(S.EDITABLE):
            if re.search(r'password|passcode|secret|verification.code|\bpin\b|\botp\b|api.key',node.get_name() or "",re.I):
                raise LocalStop("Private field")
        if st.contains(S.FOCUSED):
            focus.append((node.path,int(role)))
        if role in {Atspi.Role.PUSH_BUTTON, Atspi.Role.LINK, Atspi.Role.CHECK_BOX,
                    Atspi.Role.RADIO_BUTTON, Atspi.Role.TOGGLE_BUTTON, Atspi.Role.ENTRY,
                    Atspi.Role.MENU_ITEM, Atspi.Role.COMBO_BOX}:
            comp = node.get_component_iface()
            if comp:
                r = comp.get_extents(Atspi.CoordType.SCREEN)
                # No editable values. Compare position, identity and enabled state locally.
                controls.append((node.path,int(role),r.x,r.y,r.width,r.height,st.contains(S.ENABLED)))
        if role in {Atspi.Role.SCROLL_BAR, Atspi.Role.SCROLL_PANE}:
            capabilities.add("scroll")
        if role == Atspi.Role.PUSH_BUTTON and st.contains(S.ENABLED) and (node.get_name() or "").casefold() == "save":
            capabilities.add("save")
        count = node.get_child_count()
        if count < 0 or count > 700:
            raise LocalStop("Incomplete focus check")
        for i in range(count):
            child = node.get_child_at_index(i)
            if child:
                stack.append(child)
    return Surface(pid,win.path,name,title,(ext.x,ext.y,ext.width,ext.height),
                   tuple(focus),frozenset(capabilities),tuple(controls))


def check_session():
    from gi.repository import Gio, GLib
    bus = Gio.bus_get_sync(Gio.BusType.SYSTEM,None)
    props = bus.call_sync("org.freedesktop.login1","/org/freedesktop/login1/session/auto",
        "org.freedesktop.DBus.Properties","GetAll",
        GLib.Variant("(s)",("org.freedesktop.login1.Session",)),None,
        Gio.DBusCallFlags.NO_AUTO_START,500,None).unpack()[0]
    if (props.get("Active") is not True or props.get("LockedHint") is not False
            or props.get("Remote") is not False or props.get("Type") != "wayland"
            or props.get("User",[-1])[0] != os.getuid()):
        raise LocalStop("Session unavailable")


def idle_ms():
    from gi.repository import Gio
    bus = Gio.bus_get_sync(Gio.BusType.SESSION,None)
    return bus.call_sync("org.gnome.Mutter.IdleMonitor","/org/gnome/Mutter/IdleMonitor/Core",
        "org.gnome.Mutter.IdleMonitor","GetIdletime",None,None,
        Gio.DBusCallFlags.NO_AUTO_START,300,None).unpack()[0]


class Observation:
    """Bind one foreground observation to the next action. Never reuse a delayed answer."""
    def __init__(self, inspect=surface, idle=idle_ms, session=check_session, clock=time.monotonic):
        self.inspect, self.idle, self.session, self.clock = inspect,idle,session,clock
        self.target = None

    def bind(self):
        self.session()
        self.target = self.inspect()
        self.stamp = self.clock()
        self.idle_at = self.stamp-self.idle()/1000
        return self.target

    def check(self, screen, point=None, *, after_click=False):
        self.session()
        if not self.target or self.clock()-self.stamp > 12:
            raise LocalStop("Expired observation")
        current = self.inspect()
        prior = self.target
        if after_click:
            # A deliberate click may focus a field within the same window.
            from dataclasses import replace
            prior = replace(prior,focus=current.focus)
        if current != prior:
            raise LocalStop("Focus changed")
        if self.clock()-self.idle()/1000 > self.idle_at+.035:
            raise LocalStop("Local input")
        if point is not None:
            if any(not math.isfinite(v) or not 0 <= v <= 1 for v in point):
                raise LocalStop("Bad coordinates")
            x,y = [origin + min(length-1,int(v*length)) for origin,length,v in
                   zip((screen["lx"],screen["ly"]),(screen["logical_w"],screen["logical_h"]),point)]
            if not current.contains(x,y):
                raise LocalStop("Point outside target")
        if after_click:
            self.target = current

    def sent(self):
        # The compositor also counts synthetic activity. Reset only after our own event.
        self.idle_at = self.clock()-self.idle()/1000


def rust_surface():
    """Private stdout pipe to OsAtspiInspector. Exclude field text and control names."""
    import hashlib
    check_session()
    view = surface()
    revision = int.from_bytes(hashlib.blake2s(repr((view.pid, view.path, view.box,view.focus,view.controls)).encode(),
                                              digest_size=8).digest(),"big")
    if any(ch in view.app+view.title for ch in "\t\r\n"):
        raise LocalStop()
    print(view.app,view.title,"frame",revision,sep="\t")


if __name__ == "__main__":
    try:
        rust_surface()
    except Exception:
        raise SystemExit(1)
