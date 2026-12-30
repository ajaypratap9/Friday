"""Local Apps tab and verified GNOME shortcut guidance."""
from concurrent.futures import ThreadPoolExecutor
import time
import gi
gi.require_version("Gtk","4.0")
from gi.repository import Gio, GLib, Gtk

from desk_apps import catalogue, matches, normal, move_binding
from desk_displays import containing_window
from desk_input import owner, paused, set_paused, surface, check_session
from desk_safety import ActionFence, LocalStop


def destination(screens, window, direction):
    current = containing_window(window.box,screens)
    if not current or direction not in ("left","right"):
        return
    base = next(s for s in screens if s["connector"] == current)
    candidates = []
    for screen in screens:
        if screen is base or len(screen["outputs"]) != 1:
            continue
        delta = screen["lx"]-base["lx"]
        if ((direction == "left" and delta < 0) or (direction == "right" and delta > 0)):
            if max(base["ly"],screen["ly"]) < min(base["ly"]+base["logical_h"],screen["ly"]+screen["logical_h"]):
                candidates.append((abs(delta),screen["connector"]))
    candidates.sort()
    if candidates and (len(candidates)==1 or candidates[0][0]!=candidates[1][0]):
        return candidates[0][1]


def verified(original, current, screens, expected):
    if (original.pid,original.path,original.app,original.title) != (current.pid,current.path,current.app,current.title):
        raise LocalStop("Focus changed")
    return containing_window(current.box,screens) == expected


def inspect():
    check_session()
    return surface()


class Apps:
    def __init__(self,panel):
        self.panel = panel
        self.layout = panel.screens.layout
        self.pool = ThreadPoolExecutor(max_workers=1)
        self.timer = None
        self.confirmed = {}
        self.page = Gtk.Box(orientation=Gtk.Orientation.VERTICAL,spacing=14)
        for side in ("top","bottom","start","end"):
            getattr(self.page,"set_margin_"+side)(20)
        button = panel.screens.button
        header = Gtk.Box(spacing=8)
        self.page.append(header)
        self.heading = Gtk.Label(xalign=0,hexpand=True)
        self.heading.add_css_class("title-3")
        header.append(self.heading)
        self.takeover = button(header,"",self.toggle)
        self.set_button()
        button(header,"Stop",lambda:panel.on_stop_friday(None)).add_css_class("destructive-action")
        self.search = Gtk.SearchEntry(placeholder_text="Find an installed application")
        self.page.append(self.search)
        self.pick = Gtk.DropDown()
        self.page.append(self.pick)
        self.cap = Gtk.Label(wrap=True,xalign=0,selectable=True)
        self.page.append(self.cap)
        row = Gtk.Box(spacing=8)
        self.page.append(row)
        self.launch = button(row,"Open locally",self.open)
        self.launch.add_css_class("suggested-action")
        button(row,"Refresh apps",self.refresh)
        button(row,"Check left move",lambda:self.guide("left"))
        button(row,"Check right move",lambda:self.guide("right"))
        self.message = Gtk.Label(wrap=True,xalign=0,selectable=True)
        self.page.append(self.message)
        self.page.append(Gtk.Label(xalign=0,wrap=True,label=(
            "Choose a move check, then focus the selected app. Wait for the shortcut hint before moving it. "
            "FRIDAY checks the same window on the destination monitor. Take over cancels desktop work "
            "and blocks new claims until you select Allow new tasks.")))
        self.pick.connect("notify::selected",lambda *_:self.describe())
        self.search.connect("search-changed",lambda *_:self.filter())
        self.monitor = Gio.AppInfoMonitor.get()
        self.changed = self.monitor.connect("changed",lambda *_:self.refresh())
        self.refresh()

    def set_button(self):
        self.takeover.set_label("Allow new tasks" if paused() else "Take over")

    def toggle(self):
        try:
            set_paused(not paused())
            self.cancel()
            self.set_button()
            self.message.set_text("Desktop work cancelled. You have control." if paused()
                                  else "Ready for new tasks. Cancelled tasks stay cancelled.")
        except OSError:
            self.message.set_text("Could not change takeover state. Check local storage.")

    def refresh(self):
        self.apps = catalogue()
        self.confirmed.clear()
        self.filter()

    def filter(self):
        self.entries = matches(self.apps,self.search.get_text())
        self.heading.set_text(f"{len(self.entries)} of {len(self.apps)} installed apps")
        self.pick.set_model(Gtk.StringList.new([a.name+"   ·   "+a.id for a in self.entries]))
        self.describe()

    def selected(self):
        idx = self.pick.get_selected()
        if idx < len(self.entries):
            return self.entries[idx]

    def describe(self):
        entry = self.selected()
        self.launch.set_sensitive(bool(entry))
        if not entry:
            self.cap.set_text("No matching launcher. Try the installed name.")
            return
        caps = self.confirmed.get(entry.id)
        flags = ["Launch · "+("local only" if entry.local_only else "available"),
                 "Focus · "+("observed" if caps is not None else "unverified")]
        for key in ("scroll","save"):
            flags.append(key.title()+" · "+("control detected" if caps and key in caps else "unverified"))
        flags.append("Move · "+("verified" if caps and "move" in caps else
                                "shortcut check" if len(self.layout.screens)>1 else "needs two displays"))
        self.cap.set_text("     ".join(flags))

    def open(self):
        app = self.selected()
        if not app or not self.panel.is_active():
            return
        try:
            check_session()
            self.launch_started = time.monotonic()
            with owner():
                ctx = self.panel.get_display().get_app_launch_context()
                if not app.launch(local=True,context=ctx):
                    raise LocalStop()
            self.watch(app,None)
        except Exception:
            self.message.set_text("Launch unavailable. Check the local session or take over first.")

    def guide(self,direction,voice=False):
        if direction not in ("left","right"):
            return
        app = None if voice else self.selected()
        if len(self.layout.screens)<2 or (not voice and not app):
            self.note("Select an app and connect two extended displays.",voice)
            return
        self.watch(app,direction,voice)

    def note(self,text,notify=False):
        self.message.set_text(text)
        if notify:
            notice = Gio.Notification.new("FRIDAY · Window check")
            notice.set_body(text)
            self.panel.get_application().send_notification("window-check",notice)

    def cancel(self):
        if self.timer:
            GLib.source_remove(self.timer)
            self.timer = None
        self.job = None

    def watch(self,app,direction,voice=False):
        self.cancel()
        self.request = app,direction,voice
        self.original = None
        self.expiry = time.monotonic()+8
        self.revision = self.layout.revision
        try:
            self.fence = ActionFence(watch_layout=True)
        except LocalStop:
            self.note("Unlock the local session and try again.",voice)
            return
        self.note("Focus the selected window now." if direction else "Launch requested. Checking focus…")
        self.timer = GLib.timeout_add(100,self.poll)

    def poll(self):
        app,direction,voice = self.request
        try:
            self.fence.check()
            if self.layout.revision != self.revision:
                raise LocalStop()
            if time.monotonic() >= self.expiry:
                self.note("Window move unverified." if direction else "Launch requested. Focus unverified.",voice)
            elif self.job is None:
                self.job = self.pool.submit(inspect)
                return True
            elif not self.job.done():
                return True
            else:
                job,self.job = self.job,None
                win = job.result()
                if self.original:
                    if not verified(self.original,win,self.layout.screens,self.expected):
                        return True
                    if app:
                        self.confirmed[app.id] = win.capabilities | {"move"}
                        self.describe()
                    self.note("Window verified on "+self.expected+".",voice)
                elif app and normal(win.app) not in app.names:
                    return True
                else:
                    if app:
                        self.confirmed[app.id] = win.capabilities
                        self.describe()
                    if not direction:
                        self.note(f"Selected app in focus · {round((time.monotonic()-self.launch_started)*1000)} ms to verify")
                    else:
                        self.expected = destination(self.layout.screens,win,direction)
                        if not self.expected:
                            self.note("No unique display in that direction.",True)
                        else:
                            self.original = win
                            self.expiry = time.monotonic()+12
                            accel = move_binding(direction)
                            message = ("Use "+accel if accel else "Drag the window manually")
                            self.note(message+" to move to "+self.expected+". Checking for 12 seconds.",True)
                            return True
        except Exception:
            self.note("Check stopped. Window, permissions or session changed.",voice)
        self.timer = None
        return False

    def close(self):
        self.cancel()
        self.monitor.disconnect(self.changed)
        self.pool.shutdown(wait=False,cancel_futures=True)
