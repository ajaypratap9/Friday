#!/usr/bin/env python3
"""Desktop worker. Only user-selected portal streams can be observed or controlled."""

import argparse
import base64
import glob
import http.client
import io
import json
import os
import re
import signal
import socket
import ssl
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from PIL import Image

# Support the packaged worker launched by path from the project tree.
sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from clients.linux.scripts.desk_safety import LocalStop
from clients.linux.scripts.desk_apps import catalogue, resolve_app, normal
from clients.linux.scripts.desk_input import DesktopFence, Observation, Held, owner
from clients.linux.scripts.desk_portal import Portal


# One task per worker process. Always finish releasing a held key/button.
_action_fence = None


def check_local_stop():
    if _action_fence is not None:
        _action_fence.check()


BTN_LEFT, BTN_RIGHT = 0x110, 0x111
KEYSYM_MAP = {
    "enter": 0xFF0D, "return": 0xFF0D, "tab": 0xFF09, "esc": 0xFF1B, "escape": 0xFF1B,
    "space": 0x0020, "backspace": 0xFF08, "delete": 0xFFFF,
    "ctrl": 0xFFE3, "control": 0xFFE3, "alt": 0xFFE9, "shift": 0xFFE1,
    "super": 0xFFEB, "meta": 0xFFEB, "win": 0xFFEB,
    "up": 0xFF52, "down": 0xFF54, "left": 0xFF51, "right": 0xFF53,
    "pageup": 0xFF55, "pagedown": 0xFF56, "home": 0xFF50, "end": 0xFF57,
}


def _ensure_display_env() -> dict[str, str]:
    os.environ.setdefault("DISPLAY", ":0")
    os.environ.setdefault("WAYLAND_DISPLAY", "wayland-0")
    os.environ.setdefault("XDG_RUNTIME_DIR", f"/run/user/{os.getuid()}")
    if not os.environ.get("XAUTHORITY"):
        cands = sorted(glob.glob(f"/run/user/{os.getuid()}/.mutter-Xwaylandauth.*"))
        if cands:
            os.environ["XAUTHORITY"] = cands[0]
    return dict(os.environ)


def set_clipboard(text: str) -> bool:
    check_local_stop()
    env = _ensure_display_env()
    try:
        r = subprocess.run(
            ["xclip", "-selection", "clipboard", "-in"],
            input=text.encode("utf-8"),
            env=env,
            timeout=2.5,
            stderr=subprocess.DEVNULL,
        )
        return r.returncode == 0
    except Exception:
        return False


def _encode_jpeg_resized(img: Image.Image, max_w: int = 1024, quality: int = 58) -> tuple[bytes, int, int]:
    orig_w, orig_h = img.size
    if orig_w > max_w:
        scale = max_w / float(orig_w)
        img = img.resize((max_w, max(1, int(orig_h * scale))), Image.Resampling.LANCZOS)
    buf = io.BytesIO()
    img.save(buf, format="JPEG", quality=quality)
    return buf.getvalue(), orig_w, orig_h


class MutterDesktopController:
    """Mutter geometry with explicit XDG portal grants. Never open a private capture API."""

    def __init__(self, apps=None):
        import dbus
        from dbus.mainloop.glib import DBusGMainLoop
        import gi
        gi.require_version("Gst", "1.0")
        gi.require_version("Gdk", "3.0")
        from gi.repository import Gdk, Gst

        self._dbus = dbus
        self._Gdk = Gdk
        self._Gst = Gst

        DBusGMainLoop(set_as_default=True)
        Gst.init(None)
        self.bus = dbus.SessionBus()

        # The same read-only parser powers Desk diagnostics. Never guess a
        # screen geometry or create a stream just to enumerate the displays.
        from clients.linux.scripts.desk_probe import parse_layout
        name = "org.gnome.Mutter.DisplayConfig"
        dc = self.bus.get_object(name, "/" + name.replace(".", "/"))
        self.display_config = dbus.Interface(dc, name)
        display_state = self.display_config.GetCurrentState()
        self.display_serial = int(display_state[0])
        layout = parse_layout(display_state)
        if sum(m["primary"] for m in layout) != 1:
            raise RuntimeError("Missing or ambiguous primary screen")
        self.monitors = {}
        self.apps = catalogue() if apps is None else apps
        self.layout = layout
        self.guard = Observation()
        self.portal = Portal(self.bus,check_local_stop)
        self.held = Held(self.portal.send)
        try:
            self.guard.session()
            self.monitors = self.portal.open(layout)
            self.verify_layout()
            for info in self.monitors.values():
                self.portal.stream(Gst,info)
            primary_conn = next((key for key,info in self.monitors.items() if info["primary"]),
                                next(iter(self.monitors)))
        except Exception:
            self.close()
            raise

        self.active_monitor = primary_conn
        self.monitor_connector = primary_conn
        self.stream_path = self.monitors[primary_conn]["stream_path"]
        self.pipe = self.monitors[primary_conn]["pipe"]
        self.sink = self.monitors[primary_conn]["sink"]
        self.frame_w = self.monitors[primary_conn]["phys_w"]
        self.frame_h = self.monitors[primary_conn]["phys_h"]
        self.logical_w = self.monitors[primary_conn]["logical_w"]
        self.logical_h = self.monitors[primary_conn]["logical_h"]

    def check_target(self, point=None, after_click=False):
        self.verify_layout()
        self.portal.dispatch()
        self.guard.check(self.monitors[self.active_monitor],point,after_click=after_click)
        check_local_stop()

    def observe(self):
        self.verify_layout()
        self.portal.dispatch()
        target = self.guard.bind()
        check_window(target.app,target.title)
        app = resolve_app(self.apps,target.app)
        if app and app.local_only:
            raise PrivateDesktop()
        from clients.linux.scripts.desk_displays import containing_window
        current = containing_window(target.box,self.layout)
        if current not in self.monitors:
            raise LocalStop("No active target on selected screens")
        if current != self.active_monitor:
            self.switch_monitor(current)

    def verify_layout(self):
        # The GTK panel may be closed. Refuse stale frames even without it.
        try:
            serial = int(self.display_config.GetCurrentState(timeout=1.0)[0])
        except Exception as exc:
            raise LocalStop() from exc
        if serial != self.display_serial:
            raise LocalStop()

    def switch_monitor(self, target: str) -> str:
        self.verify_layout()
        conns = list(self.monitors.keys())
        tl = str(target or "").strip().lower()
        chosen = None
        if tl == "next":
            idx = conns.index(self.active_monitor)
            chosen = conns[(idx + 1) % len(conns)]
        else:
            for c in conns:
                if c.lower() == tl:
                    chosen = c
                    break
        if chosen is None:
            raise LocalStop()
        if chosen != self.active_monitor:
            info = self.monitors[chosen]
            self.active_monitor = chosen
            self.monitor_connector = chosen
            self.stream_path = info["stream_path"]
            self.pipe = info["pipe"]
            self.sink = info["sink"]
            self.frame_w = info["phys_w"]
            self.frame_h = info["phys_h"]
            self.logical_w = info["logical_w"]
            self.logical_h = info["logical_h"]
        return self.active_monitor

    def close(self):
        try:
            self.held.release()
        except Exception:
            pass  # Session.Close also drops the portal's virtual devices.
        for info in getattr(self, "monitors", {}).values():
            try:
                if info.get("pipe") is not None:
                    info["pipe"].set_state(self._Gst.State.NULL)
            except Exception:
                pass
            if "fd" in info:
                try:
                    os.close(info.pop("fd"))
                except OSError:
                    pass
        try:
            self.portal.close()
        except Exception:
            pass

    def _capture_from_sink(self, sink, minfo: dict | None = None) -> tuple[bytes, int, int]:
        # Drain immediately available frames without sleeping on each poll.
        latest = None
        for _ in range(4):
            s = sink.emit("try-pull-sample", 0)
            if s is None:
                break
            latest = s
        if latest is None:
            latest = sink.emit("try-pull-sample", 2 * self._Gst.SECOND)
        if latest is None:
            raise RuntimeError("No PipeWire video frame received from Mutter ScreenCast")
        buf = latest.get_buffer()
        caps = latest.get_caps().get_structure(0)
        _, w = caps.get_int("width")
        _, h = caps.get_int("height")
        if minfo is not None:
            minfo["phys_w"], minfo["phys_h"] = int(w), int(h)
        ok, mapinfo = buf.map(self._Gst.MapFlags.READ)
        if not ok:
            raise RuntimeError("Failed to map PipeWire frame buffer")
        try:
            stride = len(mapinfo.data)//int(h)
            if stride < 3*w or stride*h != len(mapinfo.data):
                raise LocalStop("Unsupported stream stride")
            img = Image.frombytes("RGB", (int(w), int(h)), bytes(mapinfo.data),"raw","RGB",stride,1)
        finally:
            buf.unmap(mapinfo)
        return _encode_jpeg_resized(img)

    def capture_monitor(self, connector: str) -> tuple[bytes, int, int]:
        check_local_stop()
        self.verify_layout()
        self.portal.dispatch()
        info = self.monitors[connector]
        shot, w, h = self._capture_from_sink(info["sink"], info)
        if connector == self.active_monitor:
            self.frame_w, self.frame_h = w, h
        self.verify_layout()
        self.portal.dispatch()
        return shot, w, h

    def capture_frame(self) -> tuple[bytes, int, int]:
        check_local_stop()
        return self.capture_monitor(self.active_monitor)

    def move_norm(self, nx: float, ny: float, steps: int = 1):
        # Absolute portal coordinates use the selected stream's logical size.
        self.check_target((nx,ny))
        self.portal.move(self.stream_path,min(self.logical_w-1,nx*self.logical_w),
                         min(self.logical_h-1,ny*self.logical_h))
        self.guard.sent()

    def click_norm(self, nx: float, ny: float, button: int = BTN_LEFT, clicks: int = 1):
        self.move_norm(nx,ny)
        for _ in range(clicks):
            self.verify_layout()
            self.held.chord("button",[button],lambda:self.check_target((nx,ny)),.025)
            self.guard.sent()
            time.sleep(.045)
            self.check_target((nx,ny),after_click=True)

    def _keysym_for_name(self, name: str) -> int | None:
        kl = name.strip().lower()
        if kl in KEYSYM_MAP:
            return KEYSYM_MAP[kl]
        if len(name) == 1:
            kv = self._Gdk.unicode_to_keyval(ord(name))
            return int(kv) if kv else None
        kv = self._Gdk.keyval_from_name(name)
        return int(kv) if kv and kv != 0xFFFFFF else None

    def press_key(self, name: str):
        self.hotkey([name])

    def hotkey(self, keys: list[str]):
        syms = [self._keysym_for_name(k) for k in keys]
        if not syms or None in syms or len(syms)>4:
            raise LocalStop("Unsupported key")
        self.held.chord("key",syms,self.check_target)
        self.guard.sent()

    def paste_text(self, text: str, press_enter: bool = False, clear_first: bool = True, terminal_mode: bool = False):
        self.check_target()
        if set_clipboard(text):
            # Never erase the existing selection when the clipboard is unavailable.
            if clear_first:
                self.hotkey(["ctrl","a"])
            time.sleep(0.04)
            self.hotkey(["ctrl", "shift", "v"] if terminal_mode else ["ctrl", "v"])
            time.sleep(0.05)
        else:
            raise LocalStop("Clipboard unavailable")
        if press_enter:
            self.press_key("enter")

    def scroll(self, nx: float, ny: float, delta: int):
        self.move_norm(nx,ny)
        self.check_target((nx,ny))
        self.portal.scroll(max(-10,min(10,-int(delta))))
        self.guard.sent()


def _coord_ssl_context() -> ssl.SSLContext:
    ctx = ssl.create_default_context()
    for ca in (
        Path.home() / ".local" / "share" / "friday" / "certs" / "ca.crt",
        Path(__file__).resolve().parents[2] / "clients" / "android" / "app" / "src" / "main" / "res" / "raw" / "friday_ca.crt",
    ):
        if ca.is_file():
            ctx.load_verify_locations(cafile=str(ca))
            break
    return ctx


_COORD_SSL_CTX = _coord_ssl_context()


def coord_request(coord_url: str, token: str, method: str, path: str, body: dict | None = None) -> dict:
    if body is not None and path.endswith(("/worker-status", "/checkpoint")):
        body = dict(body, generation=int(os.environ.get("FRIDAY_WORKER_GENERATION", "0")),
                    worker=os.environ.get("FRIDAY_WORKER_ID", ""))
    url = coord_url.rstrip("/") + path
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(
        url,
        data=data,
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
        },
        method=method,
    )
    with urllib.request.urlopen(req, timeout=15, context=_COORD_SSL_CTX if url.startswith("https://") else None) as resp:
        raw = resp.read()
        return json.loads(raw) if raw else {}


def create_desktop_backend(apps=None):
    """Never bypass an unavailable compositor with unverified input geometry."""
    try:
        return MutterDesktopController(apps) if apps is not None else MutterDesktopController()
    except Exception as exc:
        raise LocalStop("Display configuration unavailable") from exc


def _frame_diff_pct(before_jpeg: bytes, after_jpeg: bytes) -> float:
    """Computes visual difference % between two desktop frames to catch ineffective clicks/types."""
    try:
        import numpy as np
        a = np.asarray(Image.open(io.BytesIO(before_jpeg)).resize((320, 180)), dtype=np.int16)
        b = np.asarray(Image.open(io.BytesIO(after_jpeg)).resize((320, 180)), dtype=np.int16)
        changed = (abs(a - b).sum(axis=2) > 36).sum()
        return round((float(changed) / float(320 * 180)) * 100.0, 2)
    except Exception:
        return -1.0


_VISION_COOLDOWN: dict[tuple[str, str], float] = {}


def _vision_candidates(primary_key: str, primary_model: str) -> list[tuple[str, str]]:
    models = []
    for m in (primary_model, "gemini-flash-lite-latest", "gemini-3.1-flash-lite-preview", "gemini-3-flash-preview"):
        m = (m or "").strip()
        if m and m not in models:
            models.append(m)
    keys = []
    for k in (
        os.environ.get("GEMINI_CHAT_KEY", ""),
        os.environ.get("GEMINI_PLAN_KEY", ""),
        primary_key,
        os.environ.get("GEMINI_LIVE_KEY", ""),
    ):
        k = (k or "").strip()
        if k and k not in keys:
            keys.append(k)
    now = time.monotonic()
    active: list[tuple[str, str]] = []
    cooling: list[tuple[str, str]] = []
    for m in models:
        for k in keys:
            pair = (m, k)
            if _VISION_COOLDOWN.get(pair, 0.0) > now:
                cooling.append(pair)
            else:
                active.append(pair)
    return active + cooling


_GEMINI_CONN_LOCK = threading.Lock()
_GEMINI_CONN: http.client.HTTPSConnection | None = None
_GEMINI_SSL_CTX = ssl.create_default_context()


class _IPv4HTTPSConnection(http.client.HTTPSConnection):
    """HTTPS connection preferring IPv4 to skip slow dual-stack IPv6 SYN timeouts."""

    def connect(self):
        last_err: Exception | None = None
        for af, socktype, proto, _, sa in socket.getaddrinfo(self.host, self.port, socket.AF_INET, socket.SOCK_STREAM):
            sock = None
            try:
                sock = socket.socket(af, socktype, proto)
                sock.settimeout(self.timeout)
                sock.connect(sa)
                if self._tunnel_host:
                    self.sock = sock
                    self._tunnel()
                self.sock = _GEMINI_SSL_CTX.wrap_socket(sock, server_hostname=self.host)
                return
            except Exception as exc:
                last_err = exc
                if sock is not None:
                    try:
                        sock.close()
                    except Exception:
                        pass
        if last_err is not None:
            raise last_err
        super().connect()


def _post_gemini_keepalive(model: str, api_key: str, body_bytes: bytes, timeout: int) -> tuple[int, str]:
    global _GEMINI_CONN
    path = f"/v1beta/models/{model}:generateContent"
    headers = {
        "Content-Type": "application/json",
        "x-goog-api-key": api_key,
        "Connection": "keep-alive",
    }
    with _GEMINI_CONN_LOCK:
        for attempt in range(2):
            conn = _GEMINI_CONN
            if conn is None:
                conn = _IPv4HTTPSConnection("generativelanguage.googleapis.com", 443, timeout=timeout)
                _GEMINI_CONN = conn
            else:
                if conn.sock is not None:
                    conn.sock.settimeout(timeout)
                conn.timeout = timeout
            try:
                conn.request("POST", path, body=body_bytes, headers=headers)
                resp = conn.getresponse()
                raw = resp.read().decode("utf-8", errors="ignore")
                if resp.will_close:
                    try:
                        conn.close()
                    except Exception:
                        pass
                    _GEMINI_CONN = None
                return resp.status, raw
            except (http.client.HTTPException, OSError, TimeoutError):
                try:
                    conn.close()
                except Exception:
                    pass
                _GEMINI_CONN = None
                if attempt == 0:
                    continue
                raise
    raise RuntimeError("Unreachable Gemini keep-alive state")


def _post_gemini_vision(api_key: str, model: str, payload: dict, timeout: int = 14) -> dict:
    last_err: Exception | None = None
    body_bytes = json.dumps(payload).encode()
    for m, k in _vision_candidates(api_key, model)[:3]:
        try:
            status, raw = _post_gemini_keepalive(m, k, body_bytes, timeout)
            if 200 <= status < 300:
                return json.loads(raw)
            last_err = RuntimeError(f"Vision HTTP {status} ({m}): {raw[:240]}")
            if status in (404, 429, 500, 502, 503, 504):
                _VISION_COOLDOWN[(m, k)] = time.monotonic() + 90.0
                continue
            raise last_err
        except RuntimeError:
            raise
        except Exception as e:
            last_err = e
            _VISION_COOLDOWN[(m, k)] = time.monotonic() + 20.0
            continue
    raise last_err or RuntimeError("No Gemini vision key/model succeeded")


def verify_desktop_goal(api_key: str, model: str, goal: str, jpeg_bytes: bytes, claimed_summary: str, actions_log: list[str] | None = None) -> tuple[bool, str]:
    """Independent visual self-verification gate before allowing desktop agent to report done."""
    hist_block = "\n".join(actions_log[-8:]) if actions_log else "(none)"
    prompt = (
        f"Goal: {public_goal(goal)}\nClaimed completion summary: {claimed_summary}\n"
        f"Recent actions executed in THIS session:\n{hist_block}\n"
        "Inspect BOTH the screenshot AND Recent actions strictly and objectively.\n"
        "Read EVERY visible number, text, active tab, recipient name, or UI highlight literally.\n"
        "- For math/calculator goals (e.g. '7 + 8 = 15'), confirm the final result ('15') is literally displayed — if screenshot shows '8 = 8' or wrong result, return verified=false.\n"
        "- If Goal asks to create a New Chat, paste/type a prompt, navigate, or send a message: verify BOTH that the screenshot shows the result AND Recent actions actually performed typing/pasting/navigating/clicking the input in THIS session (do NOT approve stale prior messages or old chats if the agent never typed/clicked!).\n"
        "If ANY requirement is missing, stale, or still showing another window, return verified=false.\n"
        'Return ONLY JSON: {"verified":true|false,"reason":"brief exact observation"}'
    )
    payload = {
        "contents": [{"role": "user", "parts": [{"text": prompt}, {"inline_data": {"mime_type": "image/jpeg", "data": base64.b64encode(jpeg_bytes).decode()}}]}],
        "generationConfig": {"temperature": 0.0, "responseMimeType": "application/json"},
    }
    try:
        d = _post_gemini_vision(api_key, model, payload, timeout=14)
        txt = d["candidates"][0]["content"]["parts"][0]["text"].strip()
        txt = re.sub(r"^```(?:json)?\s*|\s*```$", "", txt, flags=re.DOTALL).strip()
        parsed = json.loads(txt)
        reason = str(parsed.get("reason") or "").strip()
        return parsed.get("verified") is True and len(reason) >= 3, reason
    except Exception as exc:
        print(f"[verify_desktop_goal] {exc}", file=sys.stderr, flush=True)
        return False, f"Verification call failed: {exc}"


def _window_monitor(ext, monitors: dict[str, dict]) -> str:
    from clients.linux.scripts.desk_displays import containing_window
    if not ext or not monitors:
        return ""
    return containing_window((ext.x, ext.y, ext.width, ext.height), monitors.values())


class PrivateDesktop(RuntimeError):
    def __init__(self):
        super().__init__("Cannot share this window safely. Complete sign-in privately or use the masked browser worker.")


def public_goal(goal: str) -> str:
    clean = re.sub(r"https?://[^\s<>\"']+", "[link]", goal, flags=re.I)
    if re.search(r"\b(?:password|passcode|otp|pin|cvv|cvc|api[ _-]?key|secret|access[ _-]?token)\s*(?:[=:]|is\b|hai\b|\s+\d)\s*\S+", clean, re.I):
        raise PrivateDesktop()
    return clean


def check_window(app: str, title: str) -> None:
    # Full-screen pixels cannot provide the DOM-based masking of the browser worker.
    if (not app.strip() or title.casefold().startswith("friday •") or
            re.search(r"terminal|konsole|xterm|firefox|brave|chrom(e|ium)|microsoft edge|vivaldi|opera browser|epiphany", app, re.I) or
            re.search(r"sign[ _-]?in|log[ _-]?in|password|passcode|authentication|verification code|one.time.code|\botp\b", title, re.I)):
        raise PrivateDesktop()


def field_label(role: str, name: str, editable: bool) -> str:
    if "password" in role or ((editable or role in {"entry", "text", "combo box"}) and
                              re.search(r"password|passcode|verification.code|one.time.code|\botp\b|\bpin\b|card.number|secret|api.key", name, re.I)):
        raise PrivateDesktop()
    return "field" if editable or role in {"entry", "text", "combo box"} else name


def collect_atspi_context(frame_w: int, frame_h: int, vdev=None) -> tuple[str, list[dict]]:
    """Fast AT-SPI accessibility snapshot: open windows, active app, monitor tags & scaled GTK nodes."""
    deadline = time.monotonic() + 0.42
    windows: list[str] = []
    active_desc = ""
    elements: list[dict] = []
    monitors = getattr(vdev, "monitors", {}) if vdev is not None else {}
    cur_mon = getattr(vdev, "active_monitor", "") if vdev is not None else ""
    fw = max(1, int(getattr(vdev, "logical_w", frame_w) if vdev is not None else frame_w))
    fh = max(1, int(getattr(vdev, "logical_h", frame_h) if vdev is not None else frame_h))
    try:
        import gi
        gi.require_version("Atspi", "2.0")
        from gi.repository import Atspi
        if hasattr(Atspi, "set_timeout"):
            Atspi.set_timeout(120, 120)
        desktop = Atspi.get_desktop(0)
        interactive_roles = {
            "push button", "toggle button", "switch", "check box", "radio button",
            "text", "entry", "password text", "combo box", "page tab", "menu item", "list item", "link",
        }
        skip_subtree_apps = {"brave browser", "brave", "google chrome", "chromium", "antigravity", "code", "electron"}
        active_wins = []
        for i in range(desktop.get_child_count()):
            if time.monotonic() > deadline:
                break
            app = desktop.get_child_at_index(i)
            if not app:
                continue
            aname = (app.get_name() or "").strip()
            for j in range(min(4, app.get_child_count())):
                win = app.get_child_at_index(j)
                if not win:
                    continue
                wname = (win.get_name() or "").strip()
                if wname and wname not in ("Main stage", "Desktop Icons 1", "Desktop Icons 2"):
                    st = win.get_state_set()
                    is_active = bool(st and st.contains(Atspi.StateType.ACTIVE))
                    try:
                        wcomp = win.get_component_iface()
                        wext = wcomp.get_extents(Atspi.CoordType.SCREEN) if wcomp else None
                    except Exception:
                        wext = None
                    wmon = _window_monitor(wext, monitors)
                    mon_tag = f" @{wmon}" if wmon else ""
                    tag = "*ACTIVE*" if is_active else ""
                    windows.append(f"{tag}[{aname}{mon_tag}]")
                    if is_active:
                        check_window(aname, wname)
                        active_desc = f"{aname}{mon_tag}"
                        active_wins.insert(0, (aname, win, wmon))
                    else:
                        active_wins.append((aname, win, wmon))
        if active_desc and active_wins and active_wins[0][0].lower() not in skip_subtree_apps and (not cur_mon or not active_wins[0][2] or active_wins[0][2] == cur_mon):
            _, root_win, _ = active_wins[0]
            stack = [(root_win, 0)]
            while stack and len(elements) < 42 and time.monotonic() < deadline:
                node, depth = stack.pop()
                if depth > 12:
                    continue
                try:
                    role = (node.get_role_name() or "").strip()
                    name = (node.get_name() or "").strip().replace("\n", " ")[:60]
                    st = node.get_state_set()
                    visible = st.contains(Atspi.StateType.VISIBLE) and st.contains(Atspi.StateType.SHOWING)
                    if visible:
                        name = field_label(role, name, st.contains(Atspi.StateType.EDITABLE))
                    if visible and role in interactive_roles:
                        comp = node.get_component_iface()
                        ext = comp.get_extents(Atspi.CoordType.SCREEN) if comp else None
                        origin = monitors.get(cur_mon, {})
                        px = ext.x + ext.width / 2 - origin.get("lx", 0) if ext else -1
                        py = ext.y + ext.height / 2 - origin.get("ly", 0) if ext else -1
                        if ext and ext.width >= 6 and ext.height >= 6 and 0 <= px < fw and 0 <= py < fh:
                            cx = max(1, min(999, int(px / fw * 1000)))
                            cy = max(1, min(999, int(py / fh * 1000)))
                            flags = []
                            if st.contains(Atspi.StateType.CHECKED): flags.append("checked")
                            if st.contains(Atspi.StateType.EDITABLE): flags.append("editable")
                            if st.contains(Atspi.StateType.FOCUSED): flags.append("focused")
                            elements.append({
                                "id": len(elements) + 1,
                                "role": role,
                                "name": name or role,
                                "flags": ",".join(flags),
                                "cx": cx,
                                "cy": cy,
                            })
                    cc = min(35, node.get_child_count())
                    for k in range(cc - 1, -1, -1):
                        ch = node.get_child_at_index(k)
                        if ch:
                            stack.append((ch, depth + 1))
                except PrivateDesktop:
                    raise
                except Exception:
                    continue
    except PrivateDesktop:
        raise
    except Exception as exc:
        raise PrivateDesktop() from exc
    if not active_desc:
        raise PrivateDesktop()
    mons_str = ", ".join(monitors.keys()) if monitors else (cur_mon or "default")
    summary = (
        f"Viewing Monitor: {cur_mon or 'default'} ({fw}x{fh} logical) | Available Monitors: {mons_str}\n"
        f"Active Window: {active_desc or 'Unknown'}\n"
        f"Open Windows: {' | '.join(windows[:12]) or 'None detected'}\n"
        "Interactive UI Tree Elements:\n" +
        ("\n".join(f"[{e['id']}] <{e['role']}{' ' + e['flags'] if e['flags'] else ''}> \"{e['name']}\" @({e['cx']},{e['cy']})" for e in elements) or "(visual screen only — use exact coordinates or shortcuts)")
    )
    return summary, elements


def ask_gemini_vision(api_key: str, model: str, goal: str, jpeg_bytes: bytes, history: list[str], step: int, orig_w: int, orig_h: int, ui_context: str = "") -> dict:
    sys_prompt = (
        "You are FRIDAY Desktop Computer-Use Vision Agent controlling Ajay's Linux GNOME desktop like Muse AI / Skydive.\n"
        f"Screen: {orig_w}x{orig_h} (normalized x=0..1000 left->right, y=0..1000 top->bottom).\n"
        "Allowed actions (return ONLY 1 raw JSON object, no markdown):\n"
        '1) {"thought":"...","action":"open_app","app":"exact installed application name or desktop ID","url":"optional https://...","status":"..."} (Use open_app ONLY if window is not already open!)\n'
        '2) {"thought":"...","action":"goto_url","url":"https://...","status":"..."} (Focuses address bar via Ctrl+L, clears old URL completely, pastes exact URL via clipboard + Enter. NEVER type URLs manually into middle of existing URL!)\n'
        '3) {"thought":"...","action":"click_element","id":1,"button":"left|double|right","status":"..."} (Preferred when element appears in Interactive UI Tree!)\n'
        '4) {"thought":"...","action":"type_element","id":1,"text":"...","clear_first":true,"press_enter":true,"status":"..."} (Clears field then pastes/types cleanly into AT-SPI element [id]!)\n'
        '5) {"thought":"...","action":"click","x":500,"y":500,"button":"left|right|double","status":"..."}\n'
        '6) {"thought":"...","action":"type","x":500,"y":500,"text":"...","clear_first":true,"press_enter":false,"status":"..."} (Clears existing text with Ctrl+A+Backspace if clear_first=true, then fast clipboard paste! Set clear_first=false only when appending.)\n'
        '7) {"thought":"...","action":"copy","x":500,"y":500,"select_all":false,"status":"..."} (Copies selection via Ctrl+C into clipboard without sharing clipboard contents.)\n'
        '8) {"thought":"...","action":"paste","x":500,"y":500,"text":"optional text to put in clipboard before Ctrl+V","clear_first":false,"press_enter":false,"status":"..."}\n'
        '9) {"thought":"...","action":"hotkey","keys":["ctrl","l"],"status":"..."} (Useful: ["ctrl","shift","o"] new chat, ["ctrl","l"] URL bar, ["ctrl","t"] new tab, ["ctrl","a"] select all, ["ctrl","c"] copy, ["ctrl","v"] paste, ["alt","tab"] switch window)\n'
        '10) {"thought":"...","action":"key","key":"enter|escape|tab|super|backspace|space|up|down","status":"..."}\n'
        '11) {"thought":"...","action":"scroll","x":500,"y":500,"delta":-5,"status":"..."}\n'
        '12) {"thought":"...","action":"wait","seconds":1.2,"status":"..."}\n'
        '13) {"thought":"...","action":"done","summary":"Exact verified observation on screen","status":"Completed"}\n'
        '14) {"thought":"...","action":"error","summary":"Honest reason if blocked (e.g. login/QR required or contact not found)"}\n'
        '15) {"thought":"...","action":"switch_monitor","monitor":"exact listed connector | next","status":"..."} (Use only connectors in Available Monitors.)\n'
        "Critical Rules:\n"
        "- CRITICAL FOCUS CHECK: Always check `Active Window:` AND `Viewing Monitor:`! If TARGET app itself is tagged `@other_monitor`, call `switch_monitor` ONCE to that monitor! Do NOT ping-pong `switch_monitor` back and forth!\n"
        "- NEVER insert a URL inside another URL: ALWAYS use goto_url OR clear_first=true!\n"
        "- For long text/prompts/URLs/Hindi, clear_first=true uses clipboard Ctrl+V automatically for speed & accuracy.\n"
        "- Inspect Open Windows first: if Brave/ChatGPT/Settings/Calculator is already open and visible, do NOT call open_app again — interact directly via click_element/type_element or x,y.\n"
        "- For Calculator: confirm the requested expression & final result (e.g. 15 for 7+8) are clearly shown on the calculator display before calling done.\n"
        "- For GNOME Settings Style (Default vs Dark), carefully distinguish the Dark tile from Default before clicking, and confirm visual highlight changed.\n"
        "- For WhatsApp Web: ONLY send to the EXACT requested contact name; if QR login is shown or exact contact is missing, return action=\"error\" immediately instead of messaging someone else.\n"
        "- NEVER claim done until screenshot clearly proves every requested outcome."
    )
    hist_text = "\n".join(history[-8:]) if history else "None yet."
    user_text = f"Goal: {public_goal(goal)}\nStep: {step}\n{ui_context}\nRecent actions:\n{hist_text}\nLook at the current screenshot and return JSON:"

    payload = {
        "systemInstruction": {"parts": [{"text": sys_prompt}]},
        "contents": [
            {
                "role": "user",
                "parts": [
                    {"text": user_text},
                    {
                        "inline_data": {
                            "mime_type": "image/jpeg",
                            "data": base64.b64encode(jpeg_bytes).decode(),
                        }
                    },
                ],
            }
        ],
        "generationConfig": {"temperature": 0.1, "responseMimeType": "application/json"},
    }

    d = _post_gemini_vision(api_key, model, payload, timeout=14)
    txt = d["candidates"][0]["content"]["parts"][0]["text"].strip()
    txt = re.sub(r"^```(?:json)?\s*|\s*```$", "", txt, flags=re.DOTALL).strip()
    return json.loads(txt)


def safe_launch_app(app_name: str, opt_url: str = ""):
    app = resolve_app(catalogue(),app_name)
    check_local_stop()
    return bool(app and app.launch(opt_url))


def _push_frame_async(coord_url: str, token: str, task_id: str, url: str, status_text: str, jpeg_bytes: bytes):
    b64 = base64.b64encode(jpeg_bytes).decode() if jpeg_bytes else ""
    fence = _action_fence
    def _send():
        try:
            if fence:
                fence.check()
            coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/takeover/frame", {
                "current_url": url,
                "status_text": status_text[:140],
                "frame_jpeg_base64": b64,
            })
        except Exception:
            pass
    threading.Thread(target=_send, daemon=True).start()


def direct_app(goal, apps=None):
    """Only a complete, single launch request matching an installed desktop identity."""
    raw = goal.strip().rstrip(".!")
    match = re.fullmatch(
        r"(?:friday[, ]+)?(?:please )?(?:mere (?:pc|laptop) (?:par|pe) |on my (?:pc|laptop) )?"
        r"(?:(?:open|launch|start) (.+?)|(.+?) (?:kholo|open karo|chalao))", raw, re.I)
    if not match:
        return None
    query = match[1] or match[2]
    if (len(query) > 80 or not re.fullmatch(r"[\w .+()-]+", query)
            or re.search(r"\b(?:mat|nahi|never|and|aur|then|dont|without|not)\b", query, re.I)):
        return None
    app = resolve_app(catalogue() if apps is None else apps, query)
    if app and not app.local_only and (normal(query) in app.names or query.casefold() == app.id.casefold()):
        return app
    return None


def launch_and_verify(app, vdev, checkpoint, saved):
    """Retain the local portal grant, focus and stop checks. Never resend on restart."""
    action = "open_app"
    start = time.monotonic()
    committed = saved.get("cursor", 0)
    if committed and not any(". open_app " in h for h in saved.get("history", [])):
        checkpoint("pause", action="NEEDS_INPUT")
        return
    if not committed:
        vdev.observe()
        vdev.check_target()
        if normal(vdev.guard.target.app) not in app.names:
            checkpoint("begin", action=action, index=1)
            vdev.check_target()
            if not app.launch():
                checkpoint("pause", action="NEEDS_INPUT")
                return
            checkpoint("commit", action=action, index=1, evidence=app.id[:160])
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        check_local_stop()
        vdev.portal.dispatch()
        vdev.verify_layout()
        vdev.guard.session()
        try:
            focused = vdev.guard.inspect()
        except LocalStop:
            # A compositor can transiently have no focused surface during launch.
            focused = None
        if focused and normal(focused.app) in app.names:
            elapsed = round((time.monotonic() - start) * 1000)
            checkpoint("succeeded", receipt=f"{app.name} is in focus. Verified in {elapsed} ms.", evidence=f"Foreground app {app.id}")
            return
        time.sleep(.08)
    checkpoint("pause", action="NEEDS_INPUT")


class WorkerPaused(Exception):
    """No local effects after a coordinator pause."""


def run_agent(coord_url: str, token: str, task_id: str, goal: str):
    global _action_fence
    try:
        _action_fence = DesktopFence()
        with owner():
            _run_active(coord_url, token, task_id, goal)
    except WorkerPaused:
        return
    except LocalStop:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status",
                      {"state": "cancelled", "receipt": "Desktop control cancelled. Check local takeover, portal permission, focus and screen layout before retrying."})
    finally:
        _action_fence = None


def _run_active(coord_url: str, token: str, task_id: str, goal: str):
    _ensure_display_env()
    api_key = (os.environ.get("GEMINI_CHAT_KEY") or os.environ.get("GEMINI_PLAN_KEY") or os.environ.get("GEMINI_LIVE_KEY") or "").strip()
    model = os.environ.get("FRIDAY_VISION_MODEL", "gemini-flash-lite-latest").strip()
    def checkpoint(op, **fields):
        result = coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/checkpoint",
                               dict(op=op, **fields))
        if result.get("state") not in ("running", op):
            raise WorkerPaused()
        return result

    # Take one XDG catalogue snapshot per job, including the launch shortcut.
    saved = checkpoint("read")
    check_local_stop()
    apps = catalogue()
    app = direct_app(goal, apps)
    if not api_key and not app:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/checkpoint",
                      {"op": "pause", "action": "NO_MODEL"})
        return
    step = saved.get("cursor", 0) + 1
    check_local_stop()
    vdev = create_desktop_backend(apps)
    history = list(saved.get("history", []))
    last_url = "desktop://linux"
    atspi_nodes: list[dict] = []

    try:
        if app:
            launch_and_verify(app, vdev, checkpoint, saved)
            return
        while True:
            check_local_stop()
            takeover_since = None
            # 1. Poll takeover pause/stop & relay human inputs
            while True:
                check_local_stop()
                try:
                    st = coord_request(coord_url, token, "GET", f"/v1/tasks/{task_id}/takeover?initial=1")
                except urllib.error.HTTPError as exc:
                    raise LocalStop() from exc
                t_state = st.get("state", "automated")
                if t_state == "stopped":
                    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "cancelled", "receipt": "Stopped by Admin"})
                    return
                if t_state != "takeover_paused":
                    break
                if st.get("snapshot_suspended"):
                    vdev.portal.dispatch()
                    vdev.guard.session()
                    time.sleep(.28)
                    continue
                if takeover_since is None:
                    takeover_since = int(time.time()*1000)
                vdev.observe()
                try:
                    ins = coord_request(coord_url, token, "GET", f"/v1/tasks/{task_id}/takeover/inputs")
                    for ev in ins.get("inputs", []):
                        created = int(ev.get("created_utc",0))
                        if created < takeover_since or not 0 <= time.time()*1000-created < 2000:
                            continue
                        vdev.check_target()
                        check_local_stop()
                        if hasattr(vdev, "verify_layout"):
                            vdev.verify_layout()
                        k = ev.get("kind")
                        if k == "tap":
                            vdev.click_norm(float(ev.get("x_norm", 0.5)), float(ev.get("y_norm", 0.5)))
                        elif k == "type":
                            txt = ev.get("text_value", "")
                            vdev.paste_text(txt.rstrip("\n"), press_enter=txt.endswith("\n"), clear_first=False)
                        elif k == "scroll":
                            vdev.scroll(0.5, 0.5, -int(round(float(ev.get("y_norm", 0.4)) * 6)))
                        elif k == "scroll_up":
                            vdev.scroll(0.5, 0.5, int(round(float(ev.get("y_norm", 0.4)) * 6)))
                        elif k == "key" and ev.get("text_value"):
                            kv = str(ev["text_value"])
                            if kv.lower() in ("f5", "refresh"):
                                vdev.hotkey(["ctrl", "r"])
                            else:
                                vdev.press_key(kv)
                        elif k == "navigate" and ev.get("url_value"):
                            from gi.repository import Gio
                            browser = Gio.AppInfo.get_default_for_uri_scheme("https")
                            if browser:
                                safe_launch_app(browser.get_id(), ev["url_value"])
                        elif k == "back":
                            vdev.hotkey(["alt", "left"])
                except LocalStop:
                    raise
                except Exception as exc:
                    raise LocalStop() from exc
                try:
                    shot, width, height = vdev.capture_frame()
                    collect_atspi_context(width, height, vdev=vdev)
                    vdev.check_target()
                    _push_frame_async(coord_url, token, task_id, last_url, "Takeover active (your control)", shot)
                except (PrivateDesktop, LocalStop):
                    raise
                except Exception:
                    pass
                time.sleep(0.28)

            # Never inherit a target from the previous plan or takeover.
            vdev.observe()
            jpeg_bytes, orig_w, orig_h = vdev.capture_frame()
            ui_context, atspi_nodes = collect_atspi_context(orig_w, orig_h, vdev=vdev)
            vdev.check_target()
            _push_frame_async(coord_url, token, task_id, last_url, f"Step {step}: Observing screen...", jpeg_bytes)

            checkpoint("think")
            model_started = time.monotonic()
            # 3. Ask Gemini Vision for next atomic action
            try:
                plan = ask_gemini_vision(api_key, model, goal, jpeg_bytes, history, step, orig_w, orig_h, ui_context)
            except PrivateDesktop:
                raise
            except Exception:
                checkpoint("pause", action="NO_MODEL")
                return

            model_ms = round((time.monotonic()-model_started)*1000)
            check_local_stop()
            if hasattr(vdev, "verify_layout"):
                vdev.verify_layout()
            # A local or coordinator-side override can arrive during model inference.
            live = coord_request(coord_url,token,"GET",f"/v1/tasks/{task_id}/takeover?initial=1")
            if (live.get("state") not in ("automated","resumed")
                    or live.get("generation") != st.get("generation")):
                continue
            vdev.check_target()
            act = str(plan.get("action", "")).lower().strip()
            status_txt = str(plan.get("status") or plan.get("thought") or act)[:140]
            _push_frame_async(coord_url, token, task_id, str(plan.get("url") or last_url), status_txt, b"")

            if act == "done":
                summary = str(plan.get("summary") or "Completed desktop goal.")
                final_shot, width, height = vdev.capture_frame()
                collect_atspi_context(width, height, vdev=vdev)
                vdev.check_target()
                checkpoint("think")
                verified, reason = verify_desktop_goal(api_key, model, goal, final_shot, summary, history)
                if not verified:
                    history.append(f"Step {step} VERIFICATION REJECTED 'done': {reason or 'Goal not visually confirmed yet'}. Keep working cleanly.")
                    _push_frame_async(coord_url, token, task_id, last_url, f"Verify rejected: {reason}"[:140], final_shot)
                    time.sleep(0.25)
                    continue
                vdev.check_target()
                try:
                    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/takeover/frame", {
                        "current_url": last_url,
                        "status_text": summary[:140],
                        "frame_jpeg_base64": base64.b64encode(final_shot).decode(),
                    })
                except Exception:
                    pass
                coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "succeeded", "receipt": summary[:220], "evidence": (reason or "Verified final frame")[:220]})
                return

            if act == "error":
                coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": str(plan.get("summary", "Blocked"))[:220]})
                return

            if act not in {"open_app", "switch_monitor", "goto_url", "click_element", "type_element",
                            "move", "click", "type", "copy", "paste", "hotkey", "key", "scroll", "wait"}:
                history.append("Unknown action. Plan a supported action.")
                continue
            checkpoint("begin", action=act, index=step)
            input_started = time.monotonic()
            check_local_stop()
            vdev.check_target()
            if act == "open_app":
                app = str(plan.get("app") or "")
                opt_url = str(plan.get("url") or "")
                if opt_url:
                    last_url = opt_url
                vdev.check_target()
                launched = safe_launch_app(app,opt_url)
                if launched:
                    history.append(f"Step {step}: launch requested. Verify the foreground application.")
                    time.sleep(.35)
                else:
                    # No PATH, shell, fuzzy execution, or typing into the shell overview.
                    coord_request(coord_url,token,"POST",f"/v1/tasks/{task_id}/worker-status",
                                  {"state":"failed","receipt":"App unavailable, ambiguous or local only. Select the installed entry in Apps."})
                    return
            elif act == "switch_monitor":
                mon_req = str(plan.get("monitor") or "next")
                if hasattr(vdev, "switch_monitor"):
                    prev_m = getattr(vdev, "active_monitor", "")
                    active_m = vdev.switch_monitor(mon_req)
                    warn = ""
                    if active_m == prev_m or (history and "switched monitor view" in history[-1]):
                        warn = " - WARNING: do NOT ping-pong switch_monitor; if target app is not on top, call open_app or request local focus!"
                    history.append(f"Step {step}: switched monitor view to {active_m}{warn}")
                else:
                    history.append(f"Step {step}: single-monitor backend active")
            elif act == "goto_url":
                url_val = str(plan.get("url") or "").strip()
                if url_val:
                    last_url = url_val
                    vdev.hotkey(["ctrl", "l"])
                    time.sleep(0.08)
                    vdev.paste_text(url_val, press_enter=True, clear_first=True)
                    time.sleep(.12)
                    after_shot, _, _ = vdev.capture_frame()
                    diff = _frame_diff_pct(jpeg_bytes, after_shot)
                    history.append(f"Step {step}: goto_url [hidden] (screen changed {diff}%)")
            elif act in ("click_element", "type_element") and plan.get("id") is not None:
                eid = int(plan["id"])
                match = next((e for e in atspi_nodes if e["id"] == eid), None)
                if not match:
                    history.append(f"Step {step}: UI element [{eid}] not in current AT-SPI snapshot; use visual x,y coordinates.")
                else:
                    nx, ny = match["cx"] / 1000.0, match["cy"] / 1000.0
                    btn_str = str(plan.get("button", "left")).lower()
                    btn = BTN_RIGHT if btn_str == "right" else BTN_LEFT
                    clicks = 2 if btn_str == "double" else 1
                    vdev.click_norm(nx, ny, button=btn, clicks=clicks)
                    if act == "type_element":
                        clear = bool(plan.get("clear_first", True))
                        txt = str(plan.get("text", ""))
                        vdev.paste_text(txt, press_enter=bool(plan.get("press_enter", False)), clear_first=clear)
                    time.sleep(.055)
                    after_shot, _, _ = vdev.capture_frame()
                    diff = _frame_diff_pct(jpeg_bytes, after_shot)
                    history.append(f"Step {step}: {act} [{eid} '{match['name']}'] (screen changed {diff}%)")
            elif act == "move":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                vdev.move_norm(nx, ny, steps=9)
                history.append(f"Step {step}: moved pointer to ({plan.get('x')},{plan.get('y')}) - {status_txt}")
                time.sleep(.025)
            elif act == "click":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                btn_str = str(plan.get("button", "left")).lower()
                btn = BTN_RIGHT if btn_str == "right" else BTN_LEFT
                clicks = 2 if btn_str == "double" else 1
                vdev.click_norm(nx, ny, button=btn, clicks=clicks)
                time.sleep(.055)
                after_shot, _, _ = vdev.capture_frame()
                diff = _frame_diff_pct(jpeg_bytes, after_shot)
                note = " - WARNING minimal screen change" if 0 <= diff < 0.1 else f" (changed {diff}%)"
                history.append(f"Step {step}: {btn_str} click at ({plan.get('x')},{plan.get('y')}){note}")
            elif act == "type":
                if "x" in plan and "y" in plan and plan["x"] is not None:
                    vdev.click_norm(float(plan["x"]) / 1000.0, float(plan["y"]) / 1000.0)
                    time.sleep(0.08)
                text = str(plan.get("text", ""))
                clear = bool(plan.get("clear_first", True))
                vdev.paste_text(text, press_enter=bool(plan.get("press_enter", False)), clear_first=clear)
                time.sleep(.055)
                after_shot, _, _ = vdev.capture_frame()
                diff = _frame_diff_pct(jpeg_bytes, after_shot)
                note = " - WARNING minimal change" if 0 <= diff < 0.1 else f" (changed {diff}%)"
                history.append(f"Step {step}: pasted/typed [hidden]{note}")
            elif act == "copy":
                if "x" in plan and "y" in plan and plan["x"] is not None:
                    vdev.click_norm(float(plan["x"]) / 1000.0, float(plan["y"]) / 1000.0)
                    time.sleep(0.06)
                if plan.get("select_all"):
                    vdev.hotkey(["ctrl", "a"])
                    time.sleep(0.05)
                vdev.hotkey(["ctrl", "c"])
                time.sleep(0.12)
                history.append(f"Step {step}: copied [hidden]")
            elif act == "paste":
                if "x" in plan and "y" in plan and plan["x"] is not None:
                    vdev.click_norm(float(plan["x"]) / 1000.0, float(plan["y"]) / 1000.0)
                    time.sleep(0.06)
                text_opt = plan.get("text")
                clear = bool(plan.get("clear_first", False))
                if text_opt is not None:
                    vdev.paste_text(str(text_opt), press_enter=bool(plan.get("press_enter", False)), clear_first=clear)
                else:
                    if clear:
                        vdev.hotkey(["ctrl", "a"])
                        vdev.press_key("backspace")
                    vdev.hotkey(["ctrl", "v"])
                    if plan.get("press_enter"):
                        vdev.press_key("enter")
                time.sleep(.055)
                history.append(f"Step {step}: pasted clipboard")
            elif act == "hotkey":
                keys = [str(k) for k in plan.get("keys", [])]
                vdev.hotkey(keys)
                history.append(f"Step {step}: hotkey {keys}")
                time.sleep(.055)
            elif act == "key":
                key_name = str(plan.get("key", ""))
                vdev.press_key(key_name)
                history.append(f"Step {step}: key {key_name}")
                time.sleep(.055)
            elif act == "scroll":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                delta = int(plan.get("delta", -5))
                vdev.scroll(nx, ny, delta)
                history.append(f"Step {step}: scroll {delta}")
                time.sleep(.055)
            else:
                time.sleep(min(2.5, float(plan.get("seconds", 0.8))))
                history.append(f"Step {step}: wait")

            action_ms = round((time.monotonic()-input_started)*1000)
            note = " · UI target missing" if history and "not in current AT-SPI" in history[-1] else ""
            checkpoint("commit", action=act, index=step,
                       evidence=f"model {model_ms} ms · action {action_ms} ms{note}")
            step += 1
    except (WorkerPaused, LocalStop):
        raise
    except PrivateDesktop:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/checkpoint",
                      {"op": "pause", "action": "PRIVATE_LOGIN"})
    except Exception:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/checkpoint",
                      {"op": "pause", "action": "NO_PERMISSION"})
    finally:
        vdev.close()


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--coord-url", default=os.environ.get("FRIDAY_COORDINATOR_URL", "https://43.204.217.190:18443"))
    p.add_argument("--task-id", required=True)
    p.add_argument("--prompt", required=True)
    args = p.parse_args()
    tok = os.environ.get("FRIDAY_WORKER_TOKEN", "").strip()
    if not tok:
        print("FRIDAY_WORKER_TOKEN required", file=sys.stderr)
        sys.exit(2)
    def cancel(*_):
        raise LocalStop("Worker interrupted")
    signal.signal(signal.SIGTERM,cancel)
    run_agent(args.coord_url, tok, args.task_id, args.prompt)
