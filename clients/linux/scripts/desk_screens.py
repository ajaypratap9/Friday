"""GTK4 presentation layer. Placement requests are limited to FRIDAY's own windows."""
from concurrent.futures import ThreadPoolExecutor
import time
import gi

gi.require_version("Gtk", "4.0")
from gi.repository import Gtk, Gio, GLib
from desk_probe import display_state
from desk_displays import Layout, reconcile
from desk_map import paint, role_label
from desk_safety import state_dir, atomic_write


class Screens:
    def __init__(self, panel):
        self.panel = panel
        self.layout = Layout(state_dir() / "display-roles.json", atomic_write)
        self.pool = ThreadPoolExecutor(max_workers=1)
        self.monitors = panel.get_display().get_monitors()
        self.model_signal = self.monitors.connect("items-changed", self.on_monitors)
        self.listeners = []
        self.windows = []
        self.main_canvas = None
        self.practice = None
        self.compact = None
        self.sources = set()
        self.entered = set()
        self.closed = False
        self.future = None
        self.poll_at = 0
        self.generation = 0
        self.subscriptions = []
        self.rebuild()
        self.build_page()
        panel.connect("realize", self.track_panel)
        self.timer = GLib.timeout_add(100, self.poll)
        try:
            self.bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
            for sender, iface, event, path in [
                ("org.gnome.Mutter.DisplayConfig", "org.gnome.Mutter.DisplayConfig",
                 "MonitorsChanged", "/org/gnome/Mutter/DisplayConfig"),
                ("org.freedesktop.DBus", "org.freedesktop.DBus", "NameOwnerChanged",
                 "/org/freedesktop/DBus")]:
                token = self.bus.signal_subscribe(sender, iface, event, path,
                            "org.gnome.Mutter.DisplayConfig" if event == "NameOwnerChanged" else None,
                            Gio.DBusSignalFlags.NONE, self.invalidate)
                self.subscriptions.append(token)
        except GLib.Error:
            pass
        self.poll()

    def build_page(self):
        self.page = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=12)
        self.heading = Gtk.Label(xalign=0, label="Checking monitors…", wrap=True)
        self.heading.add_css_class("title-3")
        self.page.append(self.heading)
        self.map = Gtk.DrawingArea(content_height=245, vexpand=True)
        self.map.set_draw_func(lambda a,ctx,w,h: paint(ctx,w,h,self.layout))
        self.page.append(self.map)
        self.details = Gtk.Label(xalign=0, wrap=True)
        self.page.append(self.details)
        self.choices = Gtk.Box(spacing=10)
        self.page.append(self.choices)
        self.selectors = {}
        for role in ("preview","controls"):
            self.choices.append(Gtk.Label(label=role.title()))
            self.selectors[role] = Gtk.DropDown()
            self.choices.append(self.selectors[role])
        self.button(self.choices,"Swap roles",self.swap)
        self.button(self.choices,"Save roles",self.save).add_css_class("suggested-action")
        self.buttons = Gtk.Box(spacing=10)
        self.page.append(self.buttons)
        self.button(self.buttons, "Identify screens", self.identify)
        self.button(self.buttons, "Open main canvas", self.preview)
        self.button(self.buttons, "Compact controls", self.sidecar)
        self.button(self.buttons, "Close views", self.dismiss)
        self.hint = Gtk.Label(xalign=0,wrap=True)
        self.page.append(self.hint)
        self.render()

    def button(self, box, name, fn):
        button = Gtk.Button(label=name)
        button.connect("clicked", lambda *_: fn())
        box.append(button)
        return button

    def track_panel(self, panel):
        surface = panel.get_surface()
        surface.connect("enter-monitor", self.enter)
        surface.connect("leave-monitor", self.leave)

    def enter(self, surface, monitor):
        if getattr(self.panel, "gestures", None):
            self.panel.gestures.clear_image()
        self.entered.add(monitor)
        if len(self.entered) > 1:
            self.panel.hide_private()

    def leave(self, surface, monitor):
        if getattr(self.panel, "gestures", None):
            self.panel.gestures.clear_image()
        self.entered.discard(monitor)
        self.panel.hide_private()

    def personal(self):
        if not self.panel.is_active() or not self.panel.get_surface() or len(self.entered) != 1:
            return False
        monitor = next(iter(self.entered))
        return monitor.is_valid() and self.layout.personal(monitor.get_connector())

    def rebuild(self):
        for monitor, callback in self.listeners:
            monitor.disconnect(callback)
        self.listeners.clear()
        self.devices = {}
        for i in range(self.monitors.get_n_items()):
            monitor = self.monitors.get_item(i)
            for prop in ("geometry","scale-factor","scale","connector","valid"):
                if monitor.find_property(prop):
                    self.listeners.append((monitor,monitor.connect("notify::"+prop,self.invalidate)))
            if monitor.is_valid() and monitor.get_connector():
                self.devices[monitor.get_connector()] = monitor

    def on_monitors(self, *_):
        self.rebuild()
        self.entered.intersection_update(self.devices.values())
        self.invalidate()

    def geometry(self):
        # Connector names can appear after items-changed on Wayland.
        devices, boxes = {}, {}
        for i in range(self.monitors.get_n_items()):
            monitor = self.monitors.get_item(i)
            key = monitor.get_connector()
            if not key or not monitor.is_valid() or key in devices:
                return {}
            r = monitor.get_geometry()
            boxes[key] = (r.x, r.y, r.width, r.height)
            devices[key] = monitor
        self.devices = devices
        return boxes

    def invalidate(self, *_):
        if self.closed:
            return
        self.generation += 1
        self.poll_at = time.monotonic()+.12
        self.layout.invalidate()
        self.revoked()
        self.render()

    def revoked(self):
        self.panel.hide_private()
        if getattr(self.panel, "gestures", None):
            self.panel.gestures.layout_changed()
        self.dismiss()
        try:
            atomic_write(state_dir() / "layout-revision", str(time.time_ns()))
        except OSError:
            self.hint.set_text("Cannot save the display revision. Check local storage.")

    def poll(self):
        if self.closed:
            return False
        now = time.monotonic()
        if self.future and self.future.done():
            job, self.future = self.future, None
            if self.submitted == self.generation:
                try:
                    state = job.result()
                    serial, screens = state if state else (None, None)
                    verified = reconcile(screens, self.geometry())
                except Exception:
                    serial, verified = None, []
                if self.layout.sample(serial, verified, now):
                    self.revoked()
                    self.render()
                self.poll_at = now + (.25 if self.layout.pending else 2)
        if self.future is None and now >= self.poll_at:
            self.submitted = self.generation
            self.future = self.pool.submit(display_state)
        return True

    def render(self):
        model = self.layout
        screens = model.screens
        if getattr(self.panel,"apps",None):
            self.panel.apps.describe()
        self.map.queue_draw()
        self.choices.set_sensitive(bool(screens))
        self.buttons.set_sensitive(bool(screens))
        if not screens:
            self.heading.set_text("Checking the display layout…")
            self.details.set_text("Screen roles and personal results are paused.")
            self.hint.set_text("Use a local GNOME session. If the layout stays unavailable, check Displays in Settings.")
            return
        count = len(screens)
        outputs = sum(len(s["outputs"]) for s in screens)
        self.heading.set_text(f"{count} logical screen{'s' if count != 1 else ''}   ·   "
                              f"{outputs} active output{'s' if outputs != 1 else ''}")
        self.details.set_text("\n".join(
            f'{i:02}   {" + ".join(s["outputs"])}    {s["phys_w"]} × {s["phys_h"]}    '
            f'({s["lx"]}, {s["ly"]})    {s["scale"]:.0%}    {(s["transform"]%4)*90}°'
            + ("  flipped" if s["transform"] >= 4 else "")
            + ("  ·  primary" if s["primary"] else "")
            + ("  ·  mirrored" if len(s["outputs"])>1 else "")
            for i,s in enumerate(screens,1)))
        self.form_revision = model.revision
        for key, drop in self.selectors.items():
            drop.set_model(Gtk.StringList.new([f"{i:02}  {s['connector']}" for i,s in enumerate(screens,1)]))
            drop.set_selected(next(i for i,s in enumerate(screens) if s["connector"] == model.roles[key]))
        self.hint.set_text("Roles apply to FRIDAY only. Drag the controls to " + model.roles["controls"]
                           + ". The main canvas shows a public screen map. Escape closes it.")

    def assign(self, preview, controls, persist=True):
        try:
            self.layout.assign(preview, controls, self.form_revision, persist)
        except (ValueError,OSError) as e:
            self.hint.set_text(str(e))
            return False
        reopen = bool(self.main_canvas and self.main_canvas.get_visible())
        self.revoked()
        self.render()
        if reopen:
            self.preview()
        return True

    def voice(self, preview, controls):
        # Only non-private FRIDAY roles. No shell, window IDs or system settings.
        choices = {"left", "right", "primary", "laptop", "external", "keep"}
        if (not self.layout.screens or preview not in choices or controls not in choices
                or preview == controls == "keep"):
            return
        roles = self.layout.roles
        if self.assign(roles["preview"] if preview == "keep" else preview,
                       roles["controls"] if controls == "keep" else controls, persist=False):
            self.hint.set_text("Temporary voice layout. Save roles to keep it. Drag the controls to "
                               + self.layout.roles["controls"] + ".")
        self.panel.pages.set_visible_child_name("screens")

    def swap(self):
        roles = self.layout.roles
        if roles:
            self.assign(roles["controls"], roles["preview"])

    def save(self):
        indices = [d.get_selected() for d in self.selectors.values()]
        if all(0 <= i < len(self.layout.screens) for i in indices):
            self.assign(*(self.layout.screens[i]["connector"] for i in indices))

    def dismiss(self):
        if getattr(self,"practice",None):
            practice, self.practice = self.practice, None
            practice.exit_fullscreen()
        for token in self.sources:
            GLib.source_remove(token)
        self.sources.clear()
        self.main_canvas = self.compact = None
        windows, self.windows = self.windows, []
        for w in windows:
            w.destroy()

    def after(self, interval, callback):
        def run():
            self.sources.discard(token)
            callback()
            return False
        token = GLib.timeout_add(interval, run)
        self.sources.add(token)

    def window(self,title):
        window = Gtk.Window(title=title)
        window.set_transient_for(self.panel)
        window.set_destroy_with_parent(True)
        shortcut = Gtk.EventControllerKey()
        def key(_, keyval, *_args):
            if keyval == 0xff1b:
                self.dismiss()
                return True
            return False
        shortcut.connect("key-pressed",key)
        window.add_controller(shortcut)
        self.windows.append(window)
        def closing(view):
            if view in self.windows:
                self.windows.remove(view)
            if self.practice:
                self.dismiss()
            if view is self.main_canvas:
                self.main_canvas = None
            if view is self.compact:
                self.compact = None
            return False
        window.connect("close-request", closing)
        return window

    def show_canvas(self, idx, identify=False, practice=None):
        screen = self.layout.screens[idx]
        monitor = next((self.devices[k] for k in screen["outputs"] if k in self.devices), None)
        if not monitor or not monitor.is_valid():
            self.invalidate()
            return False
        title = "FRIDAY · " + (role_label(self.layout,screen) if identify else "Main canvas")
        w = self.window(title)
        if not identify and not practice:
            self.main_canvas = w
        canvas = Gtk.DrawingArea()
        w.set_child(canvas)
        start = time.monotonic()
        def draw(area, ctx, width, height):
            if w in self.windows:
                paint(ctx,width,height,self.layout,idx if identify else None,
                      max(0,1-(time.monotonic()-start)/3))
        if practice:
            self.practice = practice
            practice.attach_canvas(w, canvas, idx)
        else:
            canvas.set_draw_func(draw)
        if identify:
            def animate(area, clock):
                if w not in self.windows:
                    return False
                area.queue_draw()
                return True
            canvas.add_tick_callback(animate)
        w.set_default_size(620,390)
        try:
            w.fullscreen_on_monitor(monitor)
            w.present()
        except (AttributeError, GLib.Error, TypeError):
            self.dismiss()
            self.hint.set_text("Precise placement unavailable. Use the map and drag compact controls manually.")
            return False
        def verify():
            if w not in self.windows:
                return
            surface = w.get_surface()
            actual = w.get_display().get_monitor_at_surface(surface) if surface else None
            if not w.is_fullscreen() or not actual or actual.get_connector() not in screen["outputs"]:
                self.dismiss()
                self.hint.set_text("GNOME did not confirm placement. Use the map here or drag a compact view manually.")
        self.after(650,verify)
        return True

    def identify(self):
        self.dismiss()
        for i in range(len(self.layout.screens)):
            if not self.show_canvas(i,True):
                return
        self.after(3000,self.dismiss)

    def preview(self):
        self.dismiss()
        for i,s in enumerate(self.layout.screens):
            if s["connector"] == self.layout.roles["preview"]:
                self.show_canvas(i)
                break

    def sidecar(self):
        if not self.layout.screens:
            return
        if self.compact:
            self.compact.present()
            return
        self.compact = w = self.window("FRIDAY · Controls")
        box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=10)
        for name in ("top","bottom","start","end"):
            getattr(box,"set_margin_"+name)(16)
        box.append(Gtk.Label(label="Drag this view to " + self.layout.roles["controls"]))
        self.button(box,"Camera Off",lambda: self.panel.control(self.panel.controller.camera_off))
        self.button(box,"Stop",lambda: self.panel.on_stop_friday(None)).add_css_class("destructive-action")
        self.button(box,"Close views",self.dismiss)
        w.set_child(box)
        w.present()

    def close(self):
        if self.closed:
            return
        self.closed = True
        self.dismiss()
        GLib.source_remove(self.timer)
        self.monitors.disconnect(self.model_signal)
        for monitor, callback in self.listeners:
            monitor.disconnect(callback)
        for token in self.subscriptions:
            self.bus.signal_unsubscribe(token)
        self.pool.shutdown(wait=False,cancel_futures=True)
