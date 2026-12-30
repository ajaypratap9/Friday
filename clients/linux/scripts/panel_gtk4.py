#!/usr/bin/env python3
"""GTK4 launcher for FRIDAY and its passive desk diagnostics.

Delegates action execution and the original capability probes to the Rust `friday-linux`
binary so all policy checks, digests, and receipts remain in Rust.
"""

import json
import os
import subprocess
import sys
import threading

import desk_probe
from desk_mode import DeskMode
from desk_arrival import Arrival
from desk_screens import Screens
from desk_practice import Gestures
from desk_controls import Apps
from desk_tasks import Tasks
from pathlib import Path
from desk_dashboard import Dashboard
from gi.repository import Gio

import gi

gi.require_version("Gtk", "4.0")
from gi.repository import Gtk, GLib, Gdk  # noqa: E402


def run_cli(args: list[str]) -> tuple[bool, str]:
    bin_path = os.environ.get("FRIDAY_BIN", "friday-linux")
    profile_dir = os.environ.get("FRIDAY_PROFILE_DIR", "")
    cmd = [bin_path, *args]
    if profile_dir and "--profile-dir" not in args:
        cmd.extend(["--profile-dir", profile_dir])
    try:
        proc = subprocess.run(cmd, capture_output=True, text=True, check=False)
        out = proc.stdout.strip() or proc.stderr.strip()
        return proc.returncode == 0, out
    except OSError as exc:
        return False, str(exc)


class FridayPanelWindow(Gtk.ApplicationWindow):
    def __init__(self, app: Gtk.Application):
        super().__init__(application=app, title="FRIDAY • Desk")
        self.set_default_size(885, 730)

        root = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=12)
        root.set_margin_top(16)
        root.set_margin_bottom(16)
        root.set_margin_start(16)
        root.set_margin_end(16)
        # The full desk can be scrolled even when a smaller display replaces HDMI.
        frame = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=10)
        self.set_child(frame)
        self.pages = Gtk.Stack(vexpand=True, hexpand=True)
        self.pages.set_transition_type(Gtk.StackTransitionType.NONE)
        switch = Gtk.StackSwitcher(stack=self.pages)
        header = Gtk.HeaderBar()
        header.set_title_widget(switch)
        self.set_titlebar(header)
        frame.append(self.pages)
        def add_page(view, key, title):
            page = Gtk.ScrolledWindow()
            page.set_child(view)
            self.pages.add_titled(page, key, title)
        add_page(root, "desk", "Desk")
        self.tasks = self.screens = self.gestures = self.apps = None

        self.dashboard = Dashboard()
        self.controller = None
        self.timer = None
        self.last_note = ""
        self.control_error = False
        try:
            self.controller = DeskMode()
        except OSError:
            root.append(Gtk.Label(label="Desk controls unavailable. Check storage or another active panel."))
        if self.controller:
            self.build_controls(root, app)
            self.screens = Screens(self)
            for edge in ("top","bottom","start","end"):
                getattr(self.screens.page, "set_margin_"+edge)(16)
            add_page(self.screens.page, "screens", "Screens")
            self.gestures = Gestures(self)
            add_page(self.gestures.page, "gestures", "Gestures")
            self.apps = Apps(self)
            add_page(self.apps.page, "apps", "Apps")
            self.tasks = Tasks(self)
            add_page(self.tasks.page, "tasks", "Tasks")
            move = Gio.SimpleAction.new("window-guide", GLib.VariantType.new("s"))
            move.connect("activate",self.window_guide)
            app.add_action(move)
            self.pages.connect("notify::visible-child", lambda *_: self.hide_private())
            self.controller.before_sleep = self.before_sleep
            action = Gio.SimpleAction.new("desk-views", GLib.VariantType.new("(ss)"))
            action.connect("activate", self.voice_views)
            app.add_action(action)
            self.connect("close-request", self.shutdown)

        self.status_label = Gtk.Label(
            label="Desk inventory"
        )
        self.status_label.set_xalign(0.0)
        self.status_label.set_wrap(True)
        root.append(self.status_label)

        buttons = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=8)
        root.append(buttons)

        self.desk_button = Gtk.Button(label="Refresh desk")
        self.desk_button.add_css_class("suggested-action")
        self.desk_button.connect("clicked", self.on_desk)
        buttons.append(self.desk_button)

        btn_open = Gtk.Button(label="Open sample")
        btn_open.connect("clicked", self.on_open_sample)
        buttons.append(btn_open)

        btn_probe = Gtk.Button(label="Run Diagnostics")
        btn_probe.connect("clicked", self.on_probe)
        buttons.append(btn_probe)

        btn_sim = Gtk.Button(label="Simulated Fixtures")
        btn_sim.connect("clicked", self.on_fixtures)
        buttons.append(btn_sim)

        btn_stop = Gtk.Button(label="STOP FRIDAY (Emergency)")
        btn_stop.add_css_class("destructive-action")
        btn_stop.connect("clicked", self.on_stop_friday)
        buttons.append(btn_stop)

        hw_row = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=8)
        root.append(hw_row)

        btn_wake = Gtk.Button(label="Wake & Shortcut Status")
        btn_wake.connect("clicked", self.on_wake_status)
        hw_row.append(btn_wake)

        btn_mic = Gtk.Button(label="Explicit Mic Probe (Visible Indicator)")
        btn_mic.connect("clicked", self.on_explicit_mic)
        hw_row.append(btn_mic)

        btn_scr = Gtk.Button(label="Explicit Screen Probe")
        btn_scr.connect("clicked", self.on_explicit_screen)
        hw_row.append(btn_scr)

        scrolled = Gtk.ScrolledWindow()
        scrolled.set_vexpand(True)
        root.append(scrolled)

        self.output_view = Gtk.TextView()
        self.output_view.set_editable(False)
        self.output_view.set_monospace(True)
        self.output_view.set_wrap_mode(Gtk.WrapMode.WORD_CHAR)
        scrolled.set_child(self.output_view)
        self.view_revision = 0
        self.on_desk(self.desk_button)

    def build_controls(self, root, app):
        c = self.controller
        options = Gtk.Box(spacing=12)
        root.append(options)
        self.enabled = Gtk.CheckButton(label="Desk Mode · start at login")
        self.power = Gtk.CheckButton(label="Stay awake on AC")
        self.locked = Gtk.CheckButton(label="Keep active camera while locked")
        for widget, active in [(self.enabled, c.mode), (self.power, c.awake), (self.locked, c.locked_ok)]:
            options.append(widget)
            widget.set_active(active)
            widget.connect("toggled", self.configure)
        controls = Gtk.Box(spacing=8)
        root.append(controls)
        self.camera_label = Gtk.Label(xalign=0, wrap=True)
        root.append(self.camera_label)
        def button(label, callback):
            widget = Gtk.Button(label=label)
            widget.connect("clicked", lambda *_: self.control(callback))
            controls.append(widget)
            return widget
        self.test = button("Test camera · 10s", c.test_led)
        self.test.set_tooltip_text("Local frames only. Approve only if the webcam light is visible.")
        self.approve = button("LED is on · Enable", c.confirm)
        self.approve.add_css_class("suggested-action")
        self.off = button("Camera Off", c.camera_off)
        self.off.add_css_class("destructive-action")
        self.pause = button("Pause for call", c.pause_call)
        self.retry = button("Retry / Resume", c.retry)
        for name, keys, callback in [
            ("camera-off", ["<Control><Shift>k"], lambda: self.control(c.camera_off)),
            ("stop", ["<Control><Shift>Escape"], lambda: self.on_stop_friday(None)),
        ]:
            action = Gio.SimpleAction.new(name, None)
            action.connect("activate", lambda *_, cb=callback: cb())
            self.add_action(action)
            app.set_accels_for_action("win." + name, keys)
        self.off.set_tooltip_text("Ctrl+Shift+K while this panel is focused")
        self.build_arrival(root)
        friends = Gtk.Box(spacing=8)
        root.append(friends)
        for label, callback in (("Admin web", self.open_dashboard), ("Friends · local play", self.open_friends)):
            item = Gtk.Button(label=label)
            item.connect("clicked", callback)
            friends.append(item)
        self.web_note = Gtk.Label(xalign=0, wrap=True)
        root.append(self.web_note)
        self.control(c.tick)
        self.timer = GLib.timeout_add(100, self.pulse)

    def build_arrival(self, root):
        self.arrival = a = Arrival(self.controller)
        row = Gtk.Box(spacing=10)
        root.append(row)
        self.greeting = Gtk.CheckButton(label="Arrival greetings")
        self.greeting.set_active(a.enabled)
        self.greeting.connect("toggled", lambda b: self.arrival_action(lambda: a.enable(b.get_active())))
        row.append(self.greeting)
        self.presenting = Gtk.CheckButton(label="Presentation · silent")
        self.presenting.connect("toggled", self.presentation)
        row.append(self.presenting)

        def button(label, action):
            b = Gtk.Button(label=label)
            b.connect("clicked", lambda *_: self.arrival_action(action))
            row.append(b)
            return b
        self.enroll = button("Save my face hint", a.enroll)
        self.enroll.set_tooltip_text("Stand alone. Saves an encrypted local reference for the name Ajay only.")
        button("Forget face hint", a.forget)
        row = Gtk.Box(spacing=8)
        root.append(row)
        self.request = button("Last conversation", a.request_brief)
        self.listen = button("Read aloud", a.speak_brief)
        self.resume = button("Continue by voice · mic", a.resume)
        self.visit = Gtk.Label(xalign=0, wrap=True)
        row.append(self.visit)
        self.card = Gtk.Label(xalign=0, wrap=True)
        root.append(self.card)

    def open_dashboard(self, *_):
        url = self.dashboard.issue(self)
        if url:
            Gio.AppInfo.launch_default_for_uri(url, None)
        self.web_note.set_text("" if url else "Use Desk Mode on the private built-in screen. Turn off presentation and mirroring.")

    def open_friends(self, *_):
        self.presenting.set_active(True)
        self.hide_private()
        self.dashboard.secret = ""
        path = Path(__file__).resolve().with_name("desk_friends.html")
        Gio.AppInfo.launch_default_for_uri(path.as_uri(), None)

    def presentation(self, button):
        self.arrival.presentation = button.get_active()
        if self.arrival.presentation:
            self.dashboard.secret = ""
            self.arrival.stop()
        self.update_arrival()

    def hide_private(self):
        if self.tasks:
            self.tasks.clear()
        self.card.set_text("")
        a = self.arrival
        a.private = False
        if a.brief or a.fetch or a.enroll_until:
            a.stop()

    def before_sleep(self):
        self.arrival.stop()
        self.screens.invalidate()

    def personal_screen(self):
        return self.pages.get_visible_child_name() == "desk" and self.screens.personal()

    def window_guide(self,action,params):
        if self.screens.closed or not self.controller.mode or self.presenting.get_active():
            return
        self.controller.refresh()
        if not self.controller.reason and not self.controller.locked:
            self.apps.guide(params.unpack(),voice=True)

    def voice_views(self, action, params):
        desk = self.controller
        if self.screens.closed or not desk.mode or self.presenting.get_active():
            return
        desk.refresh()
        if desk.reason or desk.locked:
            return
        self.screens.voice(*params.unpack())

    def arrival_action(self, callback):
        try:
            self.controller.refresh()
            self.update_arrival()
            callback()
            self.update_arrival()
        except Exception:
            self.arrival.stop()
            self.card.set_text("Check local session and arrival settings.")

    def update_arrival(self):
        a = self.arrival
        try:
            d = self.controller
            display = bool(a.enabled and d.key and not d.locked and self.personal_screen())
            a.tick(display)
            self.enroll.set_sensitive(a.private and not a.enroll_until)
            self.request.set_sensitive(a.private and not a.fetch and not a.voice)
            self.listen.set_sensitive(a.private and bool(a.brief) and not a.voice)
            self.resume.set_sensitive(a.private and bool(a.brief) and not a.voice)
            state = a.visits.state if a.count is not None else "Waiting for clear view"
            self.visit.set_text(state if a.enabled else "Greetings off")
            text = a.message
            if a.private and a.brief:
                text = ("Voice requested · " if a.voice else "Last desk message · ") + a.brief[2] + " · " + a.brief[1]
            elif a.enabled and a.count == 1 and not display and self.is_active() and not d.locked:
                text = "For private results, assign Controls to the unmirrored primary laptop screen and move this panel there."
            self.card.set_text(text)
        except Exception:
            a.stop()
            a.private = False
            self.card.set_text("Arrival paused. Check session and camera access.")

    def configure(self, *_):
        self.control(lambda: self.controller.configure(
            self.enabled.get_active(), self.power.get_active(), self.locked.get_active()))

    def control(self, operation):
        c = self.controller
        try:
            operation()
            self.control_error = False
        except Exception:
            self.control_error = True
            c.mode = False
            c._release()
            self.set_title("FRIDAY • Desk paused")
            self.camera_label.set_text("Desk paused. Check local storage and settings before restarting.")
            self.last_note = ""
            return
        live = c.camera.pipe is not None
        self.power.set_sensitive(c.mode)
        self.locked.set_sensitive(c.mode)
        self.test.set_sensitive(c.mode and not live and not c.locked and c.allowed and not c.reason)
        self.approve.set_sensitive(c.trial is not None and c.camera.latest is not None)
        self.pause.set_sensitive(live)
        self.retry.set_sensitive(c.mode and not c.locked and not c.reason and c.allowed
                                 and bool(c.fault or c.paused))
        note = ("🔴 Camera active  ·  " if live else "Camera off  ·  ") + c.status()
        if note != self.last_note:
            self.camera_label.set_text(note)
            self.last_note = note
            self.set_title("FRIDAY • Camera active" if live else "FRIDAY • Desk")

    def pulse(self):
        if self.tasks:
            self.tasks.tick()
        if not self.control_error:
            self.control(self.controller.tick)
        self.dashboard.update(self)
        self.update_arrival()
        return True

    def shutdown(self, *_):
        self.dashboard.close()
        if self.tasks:
            self.tasks.clear()
        if self.timer:
            GLib.source_remove(self.timer)
            self.timer = None
        if self.apps:
            self.apps.close()
        if self.gestures:
            self.gestures.close()
        if self.screens:
            self.screens.close()
        self.arrival.close()
        self.controller.close()
        return False

    def on_desk(self, button: Gtk.Button) -> None:
        # The local Stop button stays usable even if D-Bus times out.
        button.set_sensitive(False)
        self.set_output("Checking this desk…", "")
        revision = self.view_revision

        def apply(status: str, text: str) -> bool:
            button.set_sensitive(True)
            if self.view_revision == revision:
                self.set_output(status, text)
            return False

        def refresh() -> None:
            try:
                data = desk_probe.probe()
                text = desk_probe.describe(data)
                GLib.idle_add(apply, "Local inventory  ·  Read-only check", text)
            except Exception:
                GLib.idle_add(apply, "Desk check unavailable", "Retry in the signed-in desktop session.")

        threading.Thread(target=refresh, daemon=True).start()

    def set_output(self, status: str, body: str) -> None:
        self.view_revision += 1
        self.status_label.set_text(status)
        buf = self.output_view.get_buffer()
        buf.set_text(body)

    def on_open_sample(self, _btn: Gtk.Button) -> None:
        ok, raw = run_cli(["open-sample", "--json"])
        if not ok:
            self.set_output("Status: Action failed", raw)
            return
        try:
            data = json.loads(raw)
            self.set_output(
                f"Status: {data.get('status_message', 'ok')}",
                json.dumps(data, indent=2),
            )
        except json.JSONDecodeError:
            self.set_output("Status: Completed", raw)

    def on_probe(self, _btn: Gtk.Button) -> None:
        ok, raw = run_cli(["probe", "--json"])
        if not ok:
            self.set_output("Status: Probe failed", raw)
            return
        try:
            data = json.loads(raw)
            caps = data.get("capabilities", [])
            lines = [
                f"Session: {data['session']['desktop']} ({data['session']['session_type']})",
                f"Prompts triggered: {data['interactive_prompts_triggered']} | Manual controls usable: {data['manual_controls_available']}",
                "",
            ]
            for c in caps:
                lines.append(f"- {c['name']}: {c['state']} ({c.get('version') or '-'})")
                if c.get("disabled_explanation"):
                    lines.append(f"  note: {c['disabled_explanation']}")
            self.set_output("Status: Capability probe refreshed", "\n".join(lines))
        except (json.JSONDecodeError, KeyError):
            self.set_output("Status: Probe output", raw)

    def on_fixtures(self, _btn: Gtk.Button) -> None:
        ok, raw = run_cli(["fixtures", "--json"])
        if not ok:
            self.set_output("Status: Fixture load failed", raw)
            return
        self.set_output("Status: [SIMULATED] Fake devices & browser fixture", raw)

    def on_stop_friday(self, _btn: Gtk.Button) -> None:
        if self.controller:
            self.arrival.stop()
            self.gestures.stop()
            self.apps.cancel()
            self.screens.dismiss()
            self.control(self.controller.stop)
        ok, raw = run_cli(["stop", "--json"])
        if ok or (self.controller and not self.control_error):
            self.set_output("Local Stop sent", "Pending desktop actions cancelled. Use Camera Off to release the webcam.")
        else:
            self.set_output("Stop error", raw)

    def on_wake_status(self, _btn: Gtk.Button) -> None:
        ok, raw = run_cli(["wake-status", "--json"])
        self.set_output(
            "Status: Phase 5 wake & shortcut status" if ok else "Status: Wake status error",
            raw,
        )

    def on_explicit_mic(self, _btn: Gtk.Button) -> None:
        ok, raw = run_cli(["probe-mic", "--confirm-visible-indicator"])
        self.set_output(
            "Status: Explicit mic check" if ok else "Status: Mic check failed", raw
        )

    def on_explicit_screen(self, _btn: Gtk.Button) -> None:
        ok, raw = run_cli(["probe-screen", "--confirm-visible-indicator"])
        self.set_output(
            "Status: Explicit screen check" if ok else "Status: Screen check failed", raw
        )


def main() -> int:
    if Gdk.Display.get_default() is None:
        print("FRIDAY needs a signed-in graphical desktop. Start the panel in your GNOME session.", file=sys.stderr)
        return 1
    app = Gtk.Application(application_id="io.github.ajay.friday.phase1")
    def activate(application):
        window = application.get_active_window() or FridayPanelWindow(application)
        if {"--gestures", "--studio"}.intersection(sys.argv) and getattr(window, "gestures", None):
            window.pages.set_visible_child_name("gestures")
            if "--studio" in sys.argv:
                window.gestures.viewer.set_active(True)
        window.present()
    app.connect("activate", activate)
    def shutdown(application):
        for window in application.get_windows():
            if getattr(window, "controller", None):
                window.shutdown()
    app.connect("shutdown", shutdown)
    import signal
    for sig in (signal.SIGTERM, signal.SIGINT):
        GLib.unix_signal_add(GLib.PRIORITY_HIGH, sig, lambda: app.quit() or False)
    return app.run(sys.argv[:1])


if __name__ == "__main__":
    raise SystemExit(main())
