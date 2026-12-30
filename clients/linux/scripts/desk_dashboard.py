"""Loopback-only status. The browser never receives the coordinator credential."""
import json
import secrets
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def coordinator():
    from desk_arrival import agent_config
    ns, url, token = agent_config()
    code, data = ns["api_json"](url, token, "GET", "/v1/desk/overview", timeout=4)
    return data if code == 200 else None


def local_status(panel):
    desk, layout = panel.controller, panel.screens.layout
    if (panel.control_error or panel.presenting.get_active() or not desk.mode or desk.locked
            or desk.reason or not layout.screens or not layout.personal(layout.roles.get("controls"))
            or any(len(s["outputs"]) != 1 for s in layout.screens)):
        return None
    return {"screens": [f'{s["connector"]} · {s["logical_w"]} × {s["logical_h"]}' for s in layout.screens],
            "camera": ("Off" if desk.camera.pipe is None else "LED test" if desk.trial is not None
                       else "Gesture tracking" if desk.camera.fast else "Presence")}


class Dashboard:
    def __init__(self, fetch=coordinator):
        self.fetch = fetch
        self.server = self.state = None
        self.heartbeat = self.retry = 0
        self.secret = ""
        self.busy = threading.Lock()

    def update(self, panel):
        state = local_status(panel)
        now = time.monotonic()
        if not state or (self.state and state["screens"] != self.state["screens"]):
            self.secret = ""
        self.heartbeat, self.state = now, state
        if not panel.controller.mode and self.server:
            self.close()
        if self.server or not panel.controller.mode or now < self.retry:
            return
        try:
            self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        except OSError:
            self.retry = now + 30
            return
        self.server.desk = self
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def issue(self, panel):
        self.update(panel)
        if self.server and self.state and panel.screens.personal():
            self.secret = secrets.token_urlsafe(32)
            return f"http://127.0.0.1:{self.server.server_port}/#{self.secret}"

    def valid(self, key):
        return bool(key and self.secret and secrets.compare_digest(key, self.secret)
                    and self.state and 0 <= time.monotonic() - self.heartbeat < 2)

    def read(self, key):
        if not self.valid(key) or not self.busy.acquire(blocking=False):
            return None
        try:
            try:
                remote = self.fetch()
            except Exception:
                remote = None
            if self.valid(key):
                return {"desk": self.state, "remote": remote}
        finally:
            self.busy.release()

    def close(self):
        self.secret = ""
        self.state = None
        server, self.server = self.server, None
        if server:
            def stop():
                server.shutdown()
                server.server_close()
            threading.Thread(target=stop, daemon=True).start()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_GET(self):
        if self.headers.get("Host") != f"127.0.0.1:{self.server.server_port}":
            return self.send_error(403)
        if self.path == "/":
            body = Path(__file__).with_name("desk_dashboard.html").read_bytes()
            mime = "text/html"
        elif self.path == "/status":
            data = self.server.desk.read(self.headers.get("X-Desk", ""))
            if not data:
                return self.send_error(403)
            body, mime = json.dumps(data).encode(), "application/json"
        else:
            return self.send_error(404)
        self.send_response(200)
        self.send_header("Content-Type", mime + "; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
