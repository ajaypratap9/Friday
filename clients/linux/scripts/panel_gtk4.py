#!/usr/bin/env python3
"""Optional GTK4 panel launcher for FRIDAY Phase 1.

Delegates every capability probe and action execution to the Rust `friday-linux`
binary so all policy checks, digests, and receipts remain in Rust.
"""

import json
import os
import subprocess
import sys
from pathlib import Path

import gi

gi.require_version("Gtk", "4.0")
from gi.repository import Gtk  # noqa: E402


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
        super().__init__(application=app, title="FRIDAY • Phase 1 Panel")
        self.set_default_size(560, 440)

        root = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=12)
        root.set_margin_top(16)
        root.set_margin_bottom(16)
        root.set_margin_start(16)
        root.set_margin_end(16)
        self.set_child(root)

        header = Gtk.Label(
            label="FRIDAY • Personal Phase 1 Control (Manual Activation Only)"
        )
        header.set_xalign(0.0)
        root.append(header)

        self.status_label = Gtk.Label(
            label="Status: Idle (wake listener off in Phase 1)"
        )
        self.status_label.set_xalign(0.0)
        self.status_label.set_wrap(True)
        root.append(self.status_label)

        buttons = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=8)
        root.append(buttons)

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

    def set_output(self, status: str, body: str) -> None:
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
        ok, raw = run_cli(["stop", "--json"])
        self.set_output(
            "Status: STOPPED locally (independent of network/models)" if ok else "Status: Stop error",
            raw,
        )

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
    app = Gtk.Application(application_id="io.github.ajay.friday.phase1")
    app.connect("activate", lambda a: FridayPanelWindow(a).present())
    return app.run(sys.argv[:1])


if __name__ == "__main__":
    raise SystemExit(main())
