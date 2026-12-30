"""Owner-only task history. No model, screen capture or PC input in this tab."""
import json
import threading
import uuid

from desk_arrival import agent_config
from gi.repository import GLib, Gtk


class Tasks:
    def __init__(self, panel):
        self.panel = panel
        self.items = []
        self.serial = 0
        self.revision = None
        self.scope = {}
        self.token = ""
        self.page = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=14)
        for edge in ("top", "bottom", "start", "end"):
            getattr(self.page, "set_margin_" + edge)(18)
        self.page.append(Gtk.Label(label="Task history", xalign=0, css_classes=["title-2"]))
        self.note = Gtk.Label(label="Refresh on your personal display to see recent tasks.", xalign=0, wrap=True)
        self.page.append(self.note)
        row = Gtk.Box(spacing=8)
        self.page.append(row)
        self.choice = Gtk.DropDown.new_from_strings([])
        self.choice.set_hexpand(True)
        self.choice.connect("notify::selected", self.changed)
        row.append(self.choice)
        self.button(row, "Refresh", self.refresh)
        self.button(row, "Select result", self.select)
        self.details = Gtk.Label(label="", xalign=0, wrap=True, selectable=True)
        self.page.append(self.details)
        actions = Gtk.Box(spacing=8)
        self.page.append(actions)
        self.width = Gtk.SpinButton.new_with_range(240, 3840, 1)
        self.width.set_value(390)
        actions.append(self.width)
        self.button(actions, "Repeat width", self.repeat)
        self.button(actions, "Show second version", self.second)
        self.button(actions, "Resume paused task", self.resume)
        self.page.append(Gtk.Label(xalign=0, wrap=True,
            label="A selection lasts 30 seconds. Resume grants another 15 minutes, 128 actions and 64 model calls. Uncertain actions need separate review."))

    def button(self, row, label, operation):
        button = Gtk.Button(label=label)
        button.connect("clicked", lambda *_: operation())
        row.append(button)

    def ready(self):
        return (self.panel.pages.get_visible_child_name() == "tasks"
                and self.panel.screens.personal() and not self.panel.presenting.get_active()
                and not self.panel.controller.locked
                and bool(self.panel.screens.layout.screens))

    @staticmethod
    def revoke(scope, token):
        if not token:
            return

        def work():
            try:
                ns, url, auth = agent_config()
                ns["api_json"](url, auth, "POST", "/v1/desk/reference",
                               dict(scope, op="forget", token=token), timeout=3)
            except Exception:
                pass  # Coordinator also expires selections after 30 seconds.

        threading.Thread(target=work, daemon=True).start()

    def request(self, path, body, done):
        if not self.ready():
            self.clear()
            return
        self.serial += 1
        serial = self.serial
        self.revision = self.panel.screens.layout.revision
        self.note.set_text("Checking coordinator…")

        def apply(status, data):
            if serial != self.serial or not self.ready() or self.revision != self.panel.screens.layout.revision:
                if path == "/v1/desk/reference":
                    self.revoke({k: body[k] for k in ("thread_id", "project")}, data.get("token"))
                if serial == self.serial:
                    self.clear()
            elif status == 200:
                done(data)
            else:
                self.note.set_text("Request unavailable. Refresh and check your PC agent connection.")
            return False

        def work():
            try:
                ns, url, token = agent_config()
                status, data = ns["api_json"](url, token, "GET" if body is None else "POST", path, body, timeout=6)
            except Exception:
                status, data = 0, {}
            GLib.idle_add(apply, status, data)

        threading.Thread(target=work, daemon=True).start()

    def clear(self):
        self.revoke(self.scope, self.token)
        self.serial += 1
        self.revision = None
        self.token = ""
        self.scope = {}
        self.items = []
        self.choice.set_model(Gtk.StringList.new([]))
        self.details.set_text("")
        self.note.set_text("Refresh on your personal display to see recent tasks.")

    def tick(self):
        if self.revision is not None and (not self.ready() or self.revision != self.panel.screens.layout.revision):
            self.clear()

    def refresh(self):
        def show(data):
            self.items = data.get("tasks", [])
            labels = [f"{i['task_id']}   ·   {i['project']}   ·   {i['state']}" for i in self.items]
            self.choice.set_model(Gtk.StringList.new(labels))
            self.changed()
            if not labels:
                self.note.set_text("No recent tasks on this account.")
        self.request("/v1/desk/tasks", None, show)

    def current(self):
        n = self.choice.get_selected()
        return self.items[n] if n < len(self.items) else None

    def changed(self, *_):
        self.revoke(self.scope, self.token)
        self.serial += 1
        self.token = ""
        item = self.current()
        if not item:
            self.details.set_text("")
            return
        self.scope = {key: item[key] for key in ("thread_id", "project")}
        self.note.set_text(f"{item['cursor']} saved steps   {item['reason']}")
        lines = []
        for row in item.get("history") or []:
            prefix, sep, body = row.partition(". viewport ")
            if sep:
                sample = json.loads(body)
                row = f"{prefix}.  {sample['widthPx']} px   ·   overflow {sample['overflowPx']} px"
            lines.append(row)
        if item.get("pending"):
            lines.append("Awaiting confirmation of " + item["pending"])
        if item.get("receipt"):
            lines.append(item["receipt"])
        self.details.set_text("\n".join(lines[-12:]))

    def select(self):
        if not self.current():
            return
        def selected(data):
            self.token = data["token"]
            self.note.set_text("Selected for 30 seconds. Ask FRIDAY about this result.")
        self.request("/v1/desk/reference", dict(self.scope, op="select", window="desk-panel",
            display_revision=str(self.revision), selected=self.current()["task_id"]), selected)

    def dispatch(self, prompt):
        if not self.current():
            return
        self.request("/v1/chat/dispatch", dict(self.scope, prompt=prompt, request_id=str(uuid.uuid4()),
            selection_token=self.token), lambda data: self.note.set_text(data["reply_text"]))

    def second(self):
        if not self.token:
            self.note.set_text("Select a result first.")
            return
        self.dispatch("Iska second version dikhao")

    def repeat(self):
        if not self.current():
            return
        if not self.token:
            self.note.set_text("Select a result first.")
            return
        self.dispatch(f"{self.width.get_value_as_int()} wala dobara karo, phir continue.")

    def resume(self):
        item = self.current()
        if not item or item["state"] != "waiting_approval" or item.get("pending"):
            self.note.set_text("Only paused tasks without an uncertain action can resume here.")
            return
        self.request("/v1/tasks/" + item["task_id"] + "/resume",
            dict(op="resume", index=item["cursor"], generation=item["generation"]), lambda _: self.refresh())
