#!/usr/bin/env python3
"""
FRIDAY True Vision-Guided Computer-Use Agent ("Screen Dekh Ke Kaam Kare").
- Silent live PipeWire capture + Wayland cursor/input via GNOME Mutter
  ScreenCast + RemoteDesktop (zero shutter sound, zero white flash, pixel-accurate cursor)
- Falls back cleanly to XDG Desktop Portal + calibrated `/dev/uinput` on non-Mutter compositors
- Decides next concrete action using Gemini Vision (`GEMINI_CHAT_KEY` / `GEMINI_PLAN_KEY`)
- Streams live desktop frames and executes Admin Takeover remote inputs via coordinator API
"""

import argparse
import base64
import fcntl
import glob
import http.client
import io
import json
import os
import re
import shutil
import socket
import ssl
import struct
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from PIL import Image

# Linux input-event-codes constants
EV_SYN, EV_KEY, EV_REL, EV_ABS = 0x00, 0x01, 0x02, 0x03
SYN_REPORT = 0
ABS_X, ABS_Y = 0x00, 0x01
REL_WHEEL = 0x08
BTN_LEFT, BTN_RIGHT, BTN_MIDDLE = 0x110, 0x111, 0x112
INPUT_PROP_DIRECT = 0x01

UI_SET_EVBIT = 0x40045564
UI_SET_KEYBIT = 0x40045565
UI_SET_RELBIT = 0x40045566
UI_SET_ABSBIT = 0x40045567
UI_SET_PROPBIT = 0x4004556E
UI_DEV_CREATE = 0x5501
UI_DEV_DESTROY = 0x5502
UI_DEV_SETUP = 0x405C5503
UI_ABS_SETUP = 0x401C5504

KEY_ESC = 1
KEY_1, KEY_2, KEY_3, KEY_4, KEY_5, KEY_6, KEY_7, KEY_8, KEY_9, KEY_0 = range(2, 12)
KEY_MINUS, KEY_EQUAL, KEY_BACKSPACE, KEY_TAB = 12, 13, 14, 15
KEY_Q, KEY_W, KEY_E, KEY_R, KEY_T, KEY_Y, KEY_U, KEY_I, KEY_O, KEY_P = range(16, 26)
KEY_LEFTBRACE, KEY_RIGHTBRACE, KEY_ENTER, KEY_LEFTCTRL = 26, 27, 28, 29
KEY_A, KEY_S, KEY_D, KEY_F, KEY_G, KEY_H, KEY_J, KEY_K, KEY_L = range(30, 39)
KEY_SEMICOLON, KEY_APOSTROPHE, KEY_GRAVE, KEY_LEFTSHIFT, KEY_BACKSLASH = 39, 40, 41, 42, 43
KEY_Z, KEY_X, KEY_C, KEY_V, KEY_B, KEY_N, KEY_M = range(44, 51)
KEY_COMMA, KEY_DOT, KEY_SLASH, KEY_LEFTALT, KEY_SPACE = 51, 52, 53, 56, 57
KEY_UP, KEY_PAGEUP, KEY_LEFT, KEY_RIGHT, KEY_END, KEY_DOWN, KEY_PAGEDOWN = 103, 104, 105, 106, 107, 108, 109
KEY_DELETE, KEY_LEFTMETA = 111, 125

CHAR_MAP = {
    "a": (KEY_A, False), "b": (KEY_B, False), "c": (KEY_C, False), "d": (KEY_D, False),
    "e": (KEY_E, False), "f": (KEY_F, False), "g": (KEY_G, False), "h": (KEY_H, False),
    "i": (KEY_I, False), "j": (KEY_J, False), "k": (KEY_K, False), "l": (KEY_L, False),
    "m": (KEY_M, False), "n": (KEY_N, False), "o": (KEY_O, False), "p": (KEY_P, False),
    "q": (KEY_Q, False), "r": (KEY_R, False), "s": (KEY_S, False), "t": (KEY_T, False),
    "u": (KEY_U, False), "v": (KEY_V, False), "w": (KEY_W, False), "x": (KEY_X, False),
    "y": (KEY_Y, False), "z": (KEY_Z, False),
    "0": (KEY_0, False), "1": (KEY_1, False), "2": (KEY_2, False), "3": (KEY_3, False),
    "4": (KEY_4, False), "5": (KEY_5, False), "6": (KEY_6, False), "7": (KEY_7, False),
    "8": (KEY_8, False), "9": (KEY_9, False),
    " ": (KEY_SPACE, False), "\n": (KEY_ENTER, False), "\t": (KEY_TAB, False),
    "-": (KEY_MINUS, False), "_": (KEY_MINUS, True),
    "=": (KEY_EQUAL, False), "+": (KEY_EQUAL, True),
    "[": (KEY_LEFTBRACE, False), "{": (KEY_LEFTBRACE, True),
    "]": (KEY_RIGHTBRACE, False), "}": (KEY_RIGHTBRACE, True),
    ";": (KEY_SEMICOLON, False), ":": (KEY_SEMICOLON, True),
    "'": (KEY_APOSTROPHE, False), '"': (KEY_APOSTROPHE, True),
    "`": (KEY_GRAVE, False), "~": (KEY_GRAVE, True),
    "\\": (KEY_BACKSLASH, False), "|": (KEY_BACKSLASH, True),
    ",": (KEY_COMMA, False), "<": (KEY_COMMA, True),
    ".": (KEY_DOT, False), ">": (KEY_DOT, True),
    "/": (KEY_SLASH, False), "?": (KEY_SLASH, True),
    "!": (KEY_1, True), "@": (KEY_2, True), "#": (KEY_3, True), "$": (KEY_4, True),
    "%": (KEY_5, True), "^": (KEY_6, True), "&": (KEY_7, True), "*": (KEY_8, True),
    "(": (KEY_9, True), ")": (KEY_0, True),
}
for ch in "abcdefghijklmnopqrstuvwxyz":
    CHAR_MAP[ch.upper()] = (CHAR_MAP[ch][0], True)

SPECIAL_KEYS = {
    "enter": KEY_ENTER, "return": KEY_ENTER, "tab": KEY_TAB, "esc": KEY_ESC, "escape": KEY_ESC,
    "space": KEY_SPACE, "backspace": KEY_BACKSPACE, "delete": KEY_DELETE,
    "ctrl": KEY_LEFTCTRL, "control": KEY_LEFTCTRL, "alt": KEY_LEFTALT,
    "shift": KEY_LEFTSHIFT, "super": KEY_LEFTMETA, "meta": KEY_LEFTMETA, "win": KEY_LEFTMETA,
    "up": KEY_UP, "down": KEY_DOWN, "left": KEY_LEFT, "right": KEY_RIGHT,
    "pageup": KEY_PAGEUP, "pagedown": KEY_PAGEDOWN, "end": KEY_END,
}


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


def get_clipboard() -> str:
    env = _ensure_display_env()
    try:
        r = subprocess.run(
            ["xclip", "-selection", "clipboard", "-out"],
            capture_output=True,
            env=env,
            timeout=2.0,
        )
        return r.stdout.decode("utf-8", errors="replace") if r.returncode == 0 else ""
    except Exception:
        return ""


def _ease_out_cubic(t: float) -> float:
    return 1.0 - (1.0 - t) ** 3


def _encode_jpeg_resized(img: Image.Image, max_w: int = 1024, quality: int = 58) -> tuple[bytes, int, int]:
    orig_w, orig_h = img.size
    if orig_w > max_w:
        scale = max_w / float(orig_w)
        img = img.resize((max_w, max(1, int(orig_h * scale))), Image.Resampling.LANCZOS)
    buf = io.BytesIO()
    img.save(buf, format="JPEG", quality=quality)
    return buf.getvalue(), orig_w, orig_h


class MutterDesktopController:
    """Silent PipeWire ScreenCast + pixel-exact RemoteDesktop cursor/keyboard controller on GNOME Wayland."""

    def __init__(self):
        import dbus
        from dbus.mainloop.glib import DBusGMainLoop
        import gi
        gi.require_version("Gst", "1.0")
        gi.require_version("Gdk", "3.0")
        from gi.repository import Gdk, GLib, Gst

        self._dbus = dbus
        self._Gdk = Gdk
        self._GLib = GLib
        self._Gst = Gst

        DBusGMainLoop(set_as_default=True)
        Gst.init(None)
        self.bus = dbus.SessionBus()

        # Enumerate all logical monitors from Mutter DisplayConfig
        self.monitors: dict[str, dict] = {}
        primary_conn = "eDP-1"
        try:
            dc = self.bus.get_object("org.gnome.Mutter.DisplayConfig", "/org/gnome/Mutter/DisplayConfig")
            _, monitors, logical_monitors, _ = dbus.Interface(dc, "org.gnome.Mutter.DisplayConfig").GetCurrentState()
            phys_by_conn: dict[str, tuple[int, int]] = {}
            for mon in monitors:
                conn = str(mon[0][0])
                for md in mon[1]:
                    if md[6].get("is-current"):
                        phys_by_conn[conn] = (int(md[1]), int(md[2]))
                        break
            for lm in logical_monitors:
                lx, ly, scale, _, is_pri, conns = int(lm[0]), int(lm[1]), float(lm[2]) or 1.0, lm[3], int(lm[4]), lm[5]
                if not conns:
                    continue
                conn = str(conns[0][0])
                pw, ph = phys_by_conn.get(conn, (1920, 1080))
                lw = max(1, int(round(pw / scale)))
                lh = max(1, int(round(ph / scale)))
                self.monitors[conn] = {
                    "connector": conn, "lx": lx, "ly": ly, "scale": scale,
                    "phys_w": pw, "phys_h": ph, "logical_w": lw, "logical_h": lh,
                    "primary": bool(is_pri == 1),
                }
                if is_pri == 1:
                    primary_conn = conn
        except Exception:
            pass
        if not self.monitors:
            self.monitors["eDP-1"] = {
                "connector": "eDP-1", "lx": 0, "ly": 0, "scale": 1.0,
                "phys_w": 1920, "phys_h": 1080, "logical_w": 1920, "logical_h": 1080,
                "primary": True,
            }
        if primary_conn not in self.monitors:
            primary_conn = next(iter(self.monitors))

        rd = self.bus.get_object("org.gnome.Mutter.RemoteDesktop", "/org/gnome/Mutter/RemoteDesktop")
        rd_sess_path = dbus.Interface(rd, "org.gnome.Mutter.RemoteDesktop").CreateSession()
        rd_obj = self.bus.get_object("org.gnome.Mutter.RemoteDesktop", rd_sess_path)
        self.rd_iface = dbus.Interface(rd_obj, "org.gnome.Mutter.RemoteDesktop.Session")
        rd_id = dbus.Interface(rd_obj, "org.freedesktop.DBus.Properties").Get(
            "org.gnome.Mutter.RemoteDesktop.Session", "SessionId"
        )

        sc = self.bus.get_object("org.gnome.Mutter.ScreenCast", "/org/gnome/Mutter/ScreenCast")
        sc_sess_path = dbus.Interface(sc, "org.gnome.Mutter.ScreenCast").CreateSession(
            {"remote-desktop-session-id": rd_id}
        )
        sc_sess = dbus.Interface(
            self.bus.get_object("org.gnome.Mutter.ScreenCast", sc_sess_path),
            "org.gnome.Mutter.ScreenCast.Session",
        )
        # cursor-mode=1 embeds the live GNOME cursor sprite directly into captured frames
        nids: dict[str, int] = {}
        for conn, minfo in self.monitors.items():
            sp = sc_sess.RecordMonitor(conn, {"cursor-mode": dbus.UInt32(1)})
            minfo["stream_path"] = sp
            so = self.bus.get_object("org.gnome.Mutter.ScreenCast", sp)
            dbus.Interface(so, "org.gnome.Mutter.ScreenCast.Stream").connect_to_signal(
                "PipeWireStreamAdded", lambda node_id, c=conn: nids.__setitem__(c, int(node_id))
            )
        self.rd_iface.Start()

        loop = GLib.MainLoop()
        GLib.timeout_add(1600, loop.quit)
        while len(nids) < len(self.monitors):
            loop.get_context().iteration(True)
            if len(nids) >= len(self.monitors):
                break
        if not nids:
            self.close()
            raise RuntimeError("PipeWireStreamAdded timed out")

        for conn, nid_val in nids.items():
            pipe_str = (
                f"pipewiresrc path={nid_val} do-timestamp=true ! "
                "videoconvert ! video/x-raw,format=RGB ! "
                "appsink name=sink emit-signals=false max-buffers=1 drop=true"
            )
            pipe = Gst.parse_launch(pipe_str)
            sink = pipe.get_by_name("sink")
            pipe.set_state(Gst.State.PLAYING)
            self.monitors[conn]["pipe"] = pipe
            self.monitors[conn]["sink"] = sink

        for conn in list(self.monitors.keys()):
            if "sink" not in self.monitors[conn]:
                del self.monitors[conn]
        if primary_conn not in self.monitors:
            primary_conn = next(iter(self.monitors))

        self.active_monitor = primary_conn
        self.monitor_connector = primary_conn
        self.stream_path = self.monitors[primary_conn]["stream_path"]
        self.pipe = self.monitors[primary_conn]["pipe"]
        self.sink = self.monitors[primary_conn]["sink"]
        self.frame_w = self.monitors[primary_conn]["phys_w"]
        self.frame_h = self.monitors[primary_conn]["phys_h"]
        self.logical_w = self.monitors[primary_conn]["logical_w"]
        self.logical_h = self.monitors[primary_conn]["logical_h"]

        self.cur_x = 0.5
        self.cur_y = 0.5
        # Place cursor visibly near primary monitor center so user & GNOME focus align
        self.move_norm(0.5, 0.5, steps=6)

    def switch_monitor(self, target: str) -> str:
        conns = list(self.monitors.keys())
        if len(conns) <= 1:
            return self.active_monitor
        tl = str(target or "").strip().lower()
        chosen = None
        if tl == "next":
            idx = conns.index(self.active_monitor)
            chosen = conns[(idx + 1) % len(conns)]
        else:
            for c in conns:
                if c.lower() == tl or tl in c.lower():
                    chosen = c
                    break
        if chosen and chosen != self.active_monitor:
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
        for info in getattr(self, "monitors", {}).values():
            try:
                if info.get("pipe") is not None:
                    info["pipe"].set_state(self._Gst.State.NULL)
            except Exception:
                pass
        try:
            if getattr(self, "rd_iface", None) is not None:
                self.rd_iface.Stop()
        except Exception:
            pass

    def _capture_from_sink(self, sink, minfo: dict | None = None) -> tuple[bytes, int, int]:
        # Drain any queued frame so we always capture the freshest post-action frame
        latest = None
        for _ in range(4):
            s = sink.emit("try-pull-sample", 15 * self._Gst.MSECOND)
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
            img = Image.frombytes("RGB", (int(w), int(h)), bytes(mapinfo.data))
        finally:
            buf.unmap(mapinfo)
        return _encode_jpeg_resized(img)

    def capture_monitor(self, connector: str) -> tuple[bytes, int, int]:
        info = self.monitors[connector]
        shot, w, h = self._capture_from_sink(info["sink"], info)
        if connector == self.active_monitor:
            self.frame_w, self.frame_h = w, h
        return shot, w, h

    def capture_frame(self) -> tuple[bytes, int, int]:
        return self.capture_monitor(self.active_monitor)

    def move_norm(self, nx: float, ny: float, steps: int = 9):
        nx = max(0.0, min(1.0, nx))
        ny = max(0.0, min(1.0, ny))
        sx, sy = self.cur_x, self.cur_y
        steps = max(1, steps)
        for i in range(1, steps + 1):
            t = _ease_out_cubic(i / steps)
            px = (sx + (nx - sx) * t) * float(self.frame_w)
            py = (sy + (ny - sy) * t) * float(self.frame_h)
            self.rd_iface.NotifyPointerMotionAbsolute(self.stream_path, float(px), float(py))
            time.sleep(0.008)
        self.cur_x, self.cur_y = nx, ny

    def click_norm(self, nx: float, ny: float, button: int = BTN_LEFT, clicks: int = 1):
        self.move_norm(nx, ny, steps=9)
        time.sleep(0.03)
        for _ in range(clicks):
            self.rd_iface.NotifyPointerButton(self._dbus.Int32(button), self._dbus.Boolean(True))
            time.sleep(0.03)
            self.rd_iface.NotifyPointerButton(self._dbus.Int32(button), self._dbus.Boolean(False))
            time.sleep(0.04)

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
        ks = self._keysym_for_name(name)
        if ks is None:
            return
        self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(ks), self._dbus.Boolean(True))
        time.sleep(0.025)
        self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(ks), self._dbus.Boolean(False))

    def hotkey(self, keys: list[str]):
        syms = [ks for ks in (self._keysym_for_name(k) for k in keys) if ks is not None]
        for ks in syms:
            self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(ks), self._dbus.Boolean(True))
            time.sleep(0.02)
        for ks in reversed(syms):
            self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(ks), self._dbus.Boolean(False))
            time.sleep(0.015)

    def paste_text(self, text: str, press_enter: bool = False, clear_first: bool = True, terminal_mode: bool = False):
        if clear_first:
            self.hotkey(["ctrl", "a"])
            time.sleep(0.03)
            self.press_key("backspace")
            time.sleep(0.03)
        if set_clipboard(text):
            time.sleep(0.04)
            self.hotkey(["ctrl", "shift", "v"] if terminal_mode else ["ctrl", "v"])
            time.sleep(0.05)
        else:
            self.type_text(text, press_enter=False, clear_first=False)
        if press_enter:
            self.press_key("enter")

    def type_text(self, text: str, press_enter: bool = False, clear_first: bool = False):
        if clear_first:
            self.hotkey(["ctrl", "a"])
            time.sleep(0.03)
            self.press_key("backspace")
            time.sleep(0.03)
        if len(text) >= 6 or "\n" in text or any(ord(c) > 127 for c in text):
            self.paste_text(text, press_enter=press_enter, clear_first=False)
            return
        for ch in text:
            if ch == "\n":
                self.press_key("enter")
            elif ch == "\t":
                self.press_key("tab")
            else:
                ks = self._Gdk.unicode_to_keyval(ord(ch))
                if ks:
                    self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(int(ks)), self._dbus.Boolean(True))
                    time.sleep(0.01)
                    self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(int(ks)), self._dbus.Boolean(False))
            time.sleep(0.008)
        if press_enter:
            self.press_key("enter")

    def scroll(self, nx: float, ny: float, delta: int):
        self.move_norm(nx, ny, steps=7)
        time.sleep(0.03)
        ticks = max(-10, min(10, int(delta)))
        # Mutter vertical discrete axis: positive steps = scroll DOWN, negative = scroll UP
        step_dir = -1 if ticks > 0 else 1
        for _ in range(abs(ticks)):
            self.rd_iface.NotifyPointerAxisDiscrete(self._dbus.UInt32(0), self._dbus.Int32(step_dir))
            time.sleep(0.03)


class VirtualDesktopInput:
    """Fallback kernel uinput pointer + keyboard when GNOME Mutter RemoteDesktop is unavailable."""

    def __init__(self):
        self.fd_kbd = os.open("/dev/uinput", os.O_WRONLY | os.O_NONBLOCK)
        fcntl.ioctl(self.fd_kbd, UI_SET_EVBIT, EV_KEY)
        fcntl.ioctl(self.fd_kbd, UI_SET_EVBIT, EV_REL)
        fcntl.ioctl(self.fd_kbd, UI_SET_RELBIT, REL_WHEEL)
        all_keys = {k for k, _ in CHAR_MAP.values()} | set(SPECIAL_KEYS.values())
        for code in all_keys:
            fcntl.ioctl(self.fd_kbd, UI_SET_KEYBIT, code)
        fcntl.ioctl(self.fd_kbd, UI_DEV_SETUP, struct.pack("HHHH80sI", 0x03, 0x1D50, 0xF001, 1, b"FRIDAY Virtual Keyboard", 0))
        fcntl.ioctl(self.fd_kbd, UI_DEV_CREATE)

        self.fd = os.open("/dev/uinput", os.O_WRONLY | os.O_NONBLOCK)
        fcntl.ioctl(self.fd, UI_SET_EVBIT, EV_KEY)
        fcntl.ioctl(self.fd, UI_SET_EVBIT, EV_ABS)
        fcntl.ioctl(self.fd, UI_SET_ABSBIT, ABS_X)
        fcntl.ioctl(self.fd, UI_SET_ABSBIT, ABS_Y)
        fcntl.ioctl(self.fd, UI_SET_KEYBIT, BTN_LEFT)
        fcntl.ioctl(self.fd, UI_SET_KEYBIT, BTN_RIGHT)
        fcntl.ioctl(self.fd, UI_SET_KEYBIT, BTN_MIDDLE)
        fcntl.ioctl(self.fd, UI_SET_PROPBIT, INPUT_PROP_DIRECT)
        # uinput_abs_setup requires 28 bytes ("HH6i": code, 2-byte pad, value, min, max, fuzz, flat, res)
        fcntl.ioctl(self.fd, UI_ABS_SETUP, struct.pack("HH6i", ABS_X, 0, 0, 0, 32767, 0, 0, 0))
        fcntl.ioctl(self.fd, UI_ABS_SETUP, struct.pack("HH6i", ABS_Y, 0, 0, 0, 32767, 0, 0, 0))
        fcntl.ioctl(self.fd, UI_DEV_SETUP, struct.pack("HHHH80sI", 0x03, 0x1D50, 0xF002, 1, b"FRIDAY Virtual Pointer", 0))
        fcntl.ioctl(self.fd, UI_DEV_CREATE)
        time.sleep(0.35)
        self.cur_x = 0.5
        self.cur_y = 0.5

    def close(self):
        for fd in (getattr(self, "fd", None), getattr(self, "fd_kbd", None)):
            if fd is None:
                continue
            try:
                fcntl.ioctl(fd, UI_DEV_DESTROY)
            except Exception:
                pass
            try:
                os.close(fd)
            except Exception:
                pass

    def _emit_fd(self, fd: int, etype: int, code: int, val: int):
        t = time.time()
        os.write(fd, struct.pack("qqHHi", int(t), int((t - int(t)) * 1_000_000), etype, code, val))

    def _emit(self, etype: int, code: int, val: int):
        self._emit_fd(self.fd, etype, code, val)

    def move_norm(self, nx: float, ny: float, steps: int = 9):
        nx = max(0.0, min(1.0, nx))
        ny = max(0.0, min(1.0, ny))
        sx, sy = self.cur_x, self.cur_y
        for i in range(1, steps + 1):
            t = _ease_out_cubic(i / steps)
            ix = sx + (nx - sx) * t
            iy = sy + (ny - sy) * t
            self._emit(EV_ABS, ABS_X, int(ix * 32767))
            self._emit(EV_ABS, ABS_Y, int(iy * 32767))
            self._emit(EV_SYN, SYN_REPORT, 0)
            time.sleep(0.008)
        self.cur_x, self.cur_y = nx, ny

    def click_norm(self, nx: float, ny: float, button: int = BTN_LEFT, clicks: int = 1):
        self.move_norm(nx, ny, steps=9)
        time.sleep(0.03)
        for _ in range(clicks):
            self._emit(EV_KEY, button, 1)
            self._emit(EV_SYN, SYN_REPORT, 0)
            time.sleep(0.03)
            self._emit(EV_KEY, button, 0)
            self._emit(EV_SYN, SYN_REPORT, 0)
            time.sleep(0.04)

    def press_key(self, name: str):
        code = SPECIAL_KEYS.get(name.strip().lower())
        if code is None:
            pair = CHAR_MAP.get(name.strip().lower())
            code = pair[0] if pair else None
        if code is None:
            return
        self._emit_fd(self.fd_kbd, EV_KEY, code, 1)
        self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
        time.sleep(0.03)
        self._emit_fd(self.fd_kbd, EV_KEY, code, 0)
        self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)

    def hotkey(self, keys: list[str]):
        codes = []
        for k in keys:
            kl = k.strip().lower()
            code = SPECIAL_KEYS.get(kl) or (CHAR_MAP[kl][0] if kl in CHAR_MAP else None)
            if code is not None:
                codes.append(code)
        for c in codes:
            self._emit_fd(self.fd_kbd, EV_KEY, c, 1)
            self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            time.sleep(0.02)
        for c in reversed(codes):
            self._emit_fd(self.fd_kbd, EV_KEY, c, 0)
            self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            time.sleep(0.02)

    def paste_text(self, text: str, press_enter: bool = False, clear_first: bool = True, terminal_mode: bool = False):
        if clear_first:
            self.hotkey(["ctrl", "a"])
            time.sleep(0.03)
            self.press_key("backspace")
            time.sleep(0.03)
        if set_clipboard(text):
            time.sleep(0.04)
            self.hotkey(["ctrl", "shift", "v"] if terminal_mode else ["ctrl", "v"])
            time.sleep(0.05)
        else:
            self.type_text(text, press_enter=False, clear_first=False)
        if press_enter:
            self.press_key("enter")

    def type_text(self, text: str, press_enter: bool = False, clear_first: bool = False):
        if clear_first:
            self.hotkey(["ctrl", "a"])
            time.sleep(0.03)
            self.press_key("backspace")
            time.sleep(0.03)
        if len(text) >= 6 or "\n" in text or any(ord(c) > 127 for c in text):
            self.paste_text(text, press_enter=press_enter, clear_first=False)
            return
        for ch in text:
            spec = CHAR_MAP.get(ch)
            if not spec:
                continue
            code, need_shift = spec
            if need_shift:
                self._emit_fd(self.fd_kbd, EV_KEY, KEY_LEFTSHIFT, 1)
                self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            self._emit_fd(self.fd_kbd, EV_KEY, code, 1)
            self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            time.sleep(0.02)
            self._emit_fd(self.fd_kbd, EV_KEY, code, 0)
            self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            if need_shift:
                self._emit_fd(self.fd_kbd, EV_KEY, KEY_LEFTSHIFT, 0)
                self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            time.sleep(0.015)
        if press_enter:
            self.press_key("enter")

    def scroll(self, nx: float, ny: float, delta: int):
        self.move_norm(nx, ny, steps=8)
        ticks = max(-8, min(8, int(delta)))
        step_dir = 1 if ticks > 0 else -1
        for _ in range(abs(ticks)):
            self._emit_fd(self.fd_kbd, EV_REL, REL_WHEEL, step_dir)
            self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            time.sleep(0.04)

    def capture_frame(self) -> tuple[bytes, int, int]:
        return capture_portal_desktop()


def capture_portal_desktop() -> tuple[bytes, int, int]:
    """Captures the live GNOME Wayland desktop via XDG Desktop Portal Screenshot."""
    import dbus
    from dbus.mainloop.glib import DBusGMainLoop
    from gi.repository import GLib

    DBusGMainLoop(set_as_default=True)
    bus = dbus.SessionBus()
    portal = bus.get_object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
    iface = dbus.Interface(portal, "org.freedesktop.portal.Screenshot")
    loop = GLib.MainLoop()
    result_uri = {"uri": ""}

    def on_resp(code, results):
        if int(code) == 0 and "uri" in results:
            result_uri["uri"] = str(results["uri"])
        loop.quit()

    handle = iface.Screenshot("", {"interactive": dbus.Boolean(False)})
    bus.add_signal_receiver(on_resp, signal_name="Response", dbus_interface="org.freedesktop.portal.Request", path=handle)
    GLib.timeout_add(7000, loop.quit)
    loop.run()

    uri = result_uri["uri"]
    if not uri.startswith("file://"):
        raise RuntimeError("Portal screenshot failed or returned empty URI")
    file_path = urllib.parse.unquote(uri[len("file://"):])
    try:
        img = Image.open(file_path).convert("RGB")
    finally:
        if os.path.exists(file_path):
            try:
                os.remove(file_path)
            except OSError:
                pass

    orig_w, orig_h = img.size
    max_w = 1440
    if orig_w > max_w:
        scale = max_w / float(orig_w)
        img = img.resize((max_w, max(1, int(orig_h * scale))), Image.Resampling.LANCZOS)
    buf = io.BytesIO()
    img.save(buf, format="JPEG", quality=68)
    return buf.getvalue(), orig_w, orig_h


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


def create_desktop_backend():
    """Creates silent Mutter PipeWire + RemoteDesktop controller, falling back cleanly if unavailable."""
    try:
        return MutterDesktopController()
    except Exception:
        return VirtualDesktopInput()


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
    for m, k in _vision_candidates(api_key, model):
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
        f"Goal: {goal}\nClaimed completion summary: {claimed_summary}\n"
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
        return bool(parsed.get("verified", False)), str(parsed.get("reason", ""))
    except Exception as exc:
        print(f"[verify_desktop_goal] {exc}", file=sys.stderr, flush=True)
        return False, f"Verification call failed: {exc}"


def _guess_window_monitor(ext, monitors: dict[str, dict]) -> str:
    if not ext or not monitors or len(monitors) <= 1:
        return next(iter(monitors), "") if monitors else ""
    best_mon = ""
    best_score = 10**9
    for conn, m in monitors.items():
        score = abs(ext.width - m["logical_w"]) + abs(ext.height - m["logical_h"])
        if score < best_score:
            best_score = score
            best_mon = conn
    return best_mon if best_score <= 120 else ""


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
                    wmon = _guess_window_monitor(wext, monitors)
                    mon_tag = f" @{wmon}" if wmon else ""
                    tag = "*ACTIVE*" if is_active else ""
                    windows.append(f"{tag}[{aname}{mon_tag}] {wname[:70]}")
                    if is_active:
                        active_desc = f"{aname}{mon_tag}: {wname[:90]}"
                        active_wins.insert(0, (aname, win, wmon))
                    else:
                        active_wins.append((aname, win, wmon))
        if active_wins and active_wins[0][0].lower() not in skip_subtree_apps and (not cur_mon or not active_wins[0][2] or active_wins[0][2] == cur_mon):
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
                    if visible and role in interactive_roles:
                        comp = node.get_component_iface()
                        ext = comp.get_extents(Atspi.CoordType.SCREEN) if comp else None
                        if ext and ext.width >= 6 and ext.height >= 6 and 0 <= ext.x < fw and 0 <= ext.y < fh:
                            cx = max(1, min(999, int(((ext.x + ext.width / 2.0) / fw) * 1000.0)))
                            cy = max(1, min(999, int(((ext.y + ext.height / 2.0) / fh) * 1000.0)))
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
                except Exception:
                    continue
    except Exception:
        pass
    clip = get_clipboard().replace("\n", " ").strip()[:100]
    mons_str = ", ".join(monitors.keys()) if monitors else (cur_mon or "default")
    summary = (
        f"Viewing Monitor: {cur_mon or 'default'} ({fw}x{fh} logical) | Available Monitors: {mons_str}\n"
        f"Active Window: {active_desc or 'Unknown'}\n"
        f"Open Windows: {' | '.join(windows[:12]) or 'None detected'}\n"
        f"Clipboard Preview: {repr(clip) if clip else '(empty)'}\n"
        "Interactive UI Tree Elements:\n" +
        ("\n".join(f"[{e['id']}] <{e['role']}{' ' + e['flags'] if e['flags'] else ''}> \"{e['name']}\" @({e['cx']},{e['cy']})" for e in elements) or "(visual screen only — use exact coordinates or shortcuts)")
    )
    return summary, elements


def ask_gemini_vision(api_key: str, model: str, goal: str, jpeg_bytes: bytes, history: list[str], step: int, orig_w: int, orig_h: int, ui_context: str = "") -> dict:
    sys_prompt = (
        "You are FRIDAY Desktop Computer-Use Vision Agent controlling Ajay's Linux GNOME desktop like Muse AI / Skydive.\n"
        f"Screen: {orig_w}x{orig_h} (normalized x=0..1000 left->right, y=0..1000 top->bottom).\n"
        "Allowed actions (return ONLY 1 raw JSON object, no markdown):\n"
        '1) {"thought":"...","action":"open_app","app":"chatgpt | brave-browser | gnome-control-center | gnome-calculator | nautilus | gnome-terminal | code | <any app name>","url":"optional https://...","status":"..."} (Use open_app ONLY if window is not already open!)\n'
        '2) {"thought":"...","action":"goto_url","url":"https://...","status":"..."} (Focuses address bar via Ctrl+L, clears old URL completely, pastes exact URL via clipboard + Enter. NEVER type URLs manually into middle of existing URL!)\n'
        '3) {"thought":"...","action":"click_element","id":1,"button":"left|double|right","status":"..."} (Preferred when element appears in Interactive UI Tree!)\n'
        '4) {"thought":"...","action":"type_element","id":1,"text":"...","clear_first":true,"press_enter":true,"status":"..."} (Clears field then pastes/types cleanly into AT-SPI element [id]!)\n'
        '5) {"thought":"...","action":"click","x":500,"y":500,"button":"left|right|double","status":"..."}\n'
        '6) {"thought":"...","action":"type","x":500,"y":500,"text":"...","clear_first":true,"press_enter":false,"status":"..."} (Clears existing text with Ctrl+A+Backspace if clear_first=true, then fast clipboard paste! Set clear_first=false only when appending.)\n'
        '7) {"thought":"...","action":"copy","x":500,"y":500,"select_all":false,"status":"..."} (Copies selection via Ctrl+C into clipboard and returns copied text in history!)\n'
        '8) {"thought":"...","action":"paste","x":500,"y":500,"text":"optional text to put in clipboard before Ctrl+V","clear_first":false,"press_enter":false,"status":"..."}\n'
        '9) {"thought":"...","action":"hotkey","keys":["ctrl","l"],"status":"..."} (Useful: ["ctrl","shift","o"] new chat, ["ctrl","l"] URL bar, ["ctrl","t"] new tab, ["ctrl","a"] select all, ["ctrl","c"] copy, ["ctrl","v"] paste, ["alt","tab"] switch window)\n'
        '10) {"thought":"...","action":"key","key":"enter|escape|tab|super|backspace|space|up|down","status":"..."}\n'
        '11) {"thought":"...","action":"scroll","x":500,"y":500,"delta":-5,"status":"..."}\n'
        '12) {"thought":"...","action":"wait","seconds":1.2,"status":"..."}\n'
        '13) {"thought":"...","action":"done","summary":"Exact verified observation on screen","status":"Completed"}\n'
        '14) {"thought":"...","action":"error","summary":"Honest reason if blocked (e.g. login/QR required or contact not found)"}\n'
        '15) {"thought":"...","action":"switch_monitor","monitor":"HDMI-1 | eDP-1 | next","status":"..."} (Switch viewed monitor whenever target app shows @HDMI-1 or @eDP-1 in Open Windows!)\n'
        "Critical Rules:\n"
        "- CRITICAL FOCUS CHECK: Always check `Active Window:` AND `Viewing Monitor:`! If TARGET app itself is tagged `@other_monitor` (e.g. `[Codex @HDMI-1]` when viewing `eDP-1`), call `switch_monitor` ONCE to that monitor! Do NOT ping-pong `switch_monitor` back and forth!\n"
        "- If your target window is on the SAME monitor as `Viewing Monitor` (or `@eDP-1`) but `Active Window:` is Terminal/Antigravity (even if target shows faintly through semi-transparent terminal!), your target is BEHIND Terminal! Bring it to front via `open_app` (with URL if browser) OR `{\"action\":\"key\",\"key\":\"super\"}` then click its preview in Overview!\n"
        "- NEVER insert a URL inside another URL: ALWAYS use goto_url OR clear_first=true!\n"
        "- For long text/prompts/URLs/Hindi, clear_first=true uses clipboard Ctrl+V automatically for speed & accuracy.\n"
        "- Inspect Open Windows first: if Brave/ChatGPT/Settings/Calculator is already open and visible, do NOT call open_app again — interact directly via click_element/type_element or x,y.\n"
        "- For Calculator: confirm the requested expression & final result (e.g. 15 for 7+8) are clearly shown on the calculator display before calling done.\n"
        "- For GNOME Settings Style (Default vs Dark), carefully distinguish the Dark tile from Default before clicking, and confirm visual highlight changed.\n"
        "- For WhatsApp Web: ONLY send to the EXACT requested contact name; if QR login is shown or exact contact is missing, return action=\"error\" immediately instead of messaging someone else.\n"
        "- NEVER claim done until screenshot clearly proves every requested outcome."
    )
    hist_text = "\n".join(history[-8:]) if history else "None yet."
    user_text = f"Goal: {goal}\nStep: {step}/22\n{ui_context}\nRecent actions:\n{hist_text}\nLook at the current screenshot and return JSON:"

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


def _resolve_desktop_command(app_name: str) -> list[str] | None:
    aliases = {
        "brave": "brave-browser", "brave-browser": "brave-browser",
        "chrome": "google-chrome", "google-chrome": "google-chrome",
        "chromium": "chromium", "files": "nautilus", "nautilus": "nautilus",
        "calculator": "gnome-calculator", "gnome-calculator": "gnome-calculator",
        "terminal": "gnome-terminal", "gnome-terminal": "gnome-terminal",
        "vscode": "code", "code": "code",
        "settings": "gnome-control-center", "control center": "gnome-control-center", "gnome-control-center": "gnome-control-center",
        "chatgpt": "chatgpt", "gedit": "gnome-text-editor",
    }
    raw = app_name.strip().lower()
    if not raw:
        return None
    mapped = aliases.get(raw) or aliases.get(raw.split()[0], "")
    if mapped:
        exe = shutil.which(mapped)
        if exe:
            return [exe, "--new-window"] if mapped in ("brave-browser", "google-chrome", "chromium") else [exe]
    exe_direct = shutil.which(raw) or shutil.which(raw.split()[0])
    if exe_direct and "/" not in raw:
        return [exe_direct]
    for base in (Path.home() / ".local" / "share" / "applications", Path("/usr/share/applications")):
        if not base.exists():
            continue
        for df in base.glob("*.desktop"):
            try:
                txt = df.read_text(encoding="utf-8", errors="ignore")
                m_name = re.search(r"^Name=(.+)$", txt, re.M)
                m_exec = re.search(r"^Exec=(.+)$", txt, re.M)
                if not m_exec:
                    continue
                d_name = (m_name.group(1).strip().lower() if m_name else df.stem.lower())
                if raw == d_name or raw in d_name or raw == df.stem.lower():
                    cmd_str = re.sub(r"\s+%[uUfFdDnNickvm]", "", m_exec.group(1)).strip()
                    parts = [p.strip('"').strip("'") for p in cmd_str.split() if p.strip()]
                    if parts and parts[0] != "true":
                        return parts
            except Exception:
                continue
    return None


def safe_launch_app(app_name: str, opt_url: str = ""):
    cmd = _resolve_desktop_command(app_name)
    if not cmd:
        return False
    if opt_url and (opt_url.startswith("https://") or opt_url.startswith("http://")):
        cmd = cmd + [opt_url]
    env = _ensure_display_env()
    subprocess.Popen(cmd, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
    return True


def _push_frame_async(coord_url: str, token: str, task_id: str, url: str, status_text: str, jpeg_bytes: bytes):
    b64 = base64.b64encode(jpeg_bytes).decode() if jpeg_bytes else ""
    def _send():
        try:
            coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/takeover/frame", {
                "current_url": url,
                "status_text": status_text[:140],
                "frame_jpeg_base64": b64,
            })
        except Exception:
            pass
    threading.Thread(target=_send, daemon=True).start()


def _trace_log(task_id: str, msg: str):
    try:
        with open("/tmp/friday-desktop-trace.log", "a", encoding="utf-8") as fh:
            fh.write(f"[{time.strftime('%H:%M:%S')}] [{task_id}] {msg[:260]}\n")
    except Exception:
        pass


def run_agent(coord_url: str, token: str, task_id: str, goal: str):
    _ensure_display_env()
    api_key = (os.environ.get("GEMINI_CHAT_KEY") or os.environ.get("GEMINI_PLAN_KEY") or os.environ.get("GEMINI_LIVE_KEY") or "").strip()
    model = os.environ.get("FRIDAY_VISION_MODEL", "gemini-flash-lite-latest").strip()
    if not api_key:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": "Missing GEMINI_PLAN_KEY/GEMINI_CHAT_KEY"})
        return

    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "running", "receipt": f"Starting desktop vision agent ({model})"})
    vdev = create_desktop_backend()
    history: list[str] = []
    last_url = "desktop://linux"
    atspi_nodes: list[dict] = []

    try:
        for step in range(1, 23):
            # 1. Poll takeover pause/stop & relay human inputs
            while True:
                try:
                    st = coord_request(coord_url, token, "GET", f"/v1/tasks/{task_id}/takeover")
                except urllib.error.HTTPError:
                    st = {}
                t_state = st.get("state", "automated")
                if t_state == "stopped":
                    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "cancelled", "receipt": "Stopped by Admin"})
                    return
                try:
                    ins = coord_request(coord_url, token, "GET", f"/v1/tasks/{task_id}/takeover/inputs")
                    for ev in ins.get("inputs", []):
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
                            safe_launch_app("brave-browser", ev["url_value"])
                        elif k == "back":
                            vdev.hotkey(["alt", "left"])
                except Exception:
                    pass
                if t_state != "takeover_paused":
                    break
                try:
                    shot, _, _ = vdev.capture_frame()
                    _push_frame_async(coord_url, token, task_id, last_url, "Takeover active (your control)", shot)
                except Exception:
                    pass
                time.sleep(0.28)

            # 2. Capture silent frame + fast AT-SPI desktop tree
            jpeg_bytes, orig_w, orig_h = vdev.capture_frame()
            ui_context, atspi_nodes = collect_atspi_context(orig_w, orig_h, vdev=vdev)
            _push_frame_async(coord_url, token, task_id, last_url, f"Step {step}: Observing screen...", jpeg_bytes)

            # 3. Ask Gemini Vision for next atomic action
            try:
                plan = ask_gemini_vision(api_key, model, goal, jpeg_bytes, history, step, orig_w, orig_h, ui_context)
            except Exception as exc:
                history.append(f"Step {step} vision error: {exc}")
                time.sleep(0.6)
                continue

            act = str(plan.get("action", "")).lower().strip()
            status_txt = str(plan.get("status") or plan.get("thought") or act)[:140]
            _trace_log(task_id, f"step={step} mon={getattr(vdev, 'active_monitor', '')} active={ui_context.splitlines()[1] if len(ui_context.splitlines()) > 1 else ''} act={act} status={status_txt}")
            _push_frame_async(coord_url, token, task_id, str(plan.get("url") or last_url), status_txt, b"")

            if act == "done":
                summary = str(plan.get("summary") or "Completed desktop goal.")
                final_shot, _, _ = vdev.capture_frame()
                verified, reason = verify_desktop_goal(api_key, model, goal, final_shot, summary, history)
                _trace_log(task_id, f"verify_done={verified} reason={reason}")
                if not verified and step < 21:
                    history.append(f"Step {step} VERIFICATION REJECTED 'done': {reason or 'Goal not visually confirmed yet'}. Keep working cleanly.")
                    _push_frame_async(coord_url, token, task_id, last_url, f"Verify rejected: {reason}"[:140], final_shot)
                    time.sleep(0.25)
                    continue
                if not verified:
                    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": f"Unverified: {reason or summary}"[:220]})
                    return
                try:
                    Path("/tmp/friday-desktop-final.jpg").write_bytes(final_shot)
                    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/takeover/frame", {
                        "current_url": last_url,
                        "status_text": summary[:140],
                        "frame_jpeg_base64": base64.b64encode(final_shot).decode(),
                    })
                except Exception:
                    pass
                coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "succeeded", "receipt": summary[:220]})
                return

            if act == "error":
                coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": str(plan.get("summary", "Blocked"))[:220]})
                return

            if act == "open_app":
                app = str(plan.get("app") or "")
                opt_url = str(plan.get("url") or "")
                if opt_url:
                    last_url = opt_url
                mon_keys = list(getattr(vdev, "monitors", {}).keys())
                pre_shots: dict[str, bytes] = {}
                for mk in mon_keys:
                    try:
                        pre_shots[mk], _, _ = vdev.capture_monitor(mk)
                    except Exception:
                        pass
                vdev.move_norm(0.5, 0.5, steps=6)
                launched = safe_launch_app(app, opt_url)
                if not launched and app.strip():
                    vdev.press_key("super")
                    time.sleep(0.45)
                    vdev.type_text(app.strip(), press_enter=True)
                after_shot = jpeg_bytes
                diff = 0.0
                switched_to = ""
                for _ in range(6):
                    time.sleep(0.6)
                    after_shot, _, _ = vdev.capture_frame()
                    cur_mon = getattr(vdev, "active_monitor", "")
                    diff = _frame_diff_pct(pre_shots.get(cur_mon, jpeg_bytes), after_shot)
                    if diff >= 3.0:
                        break
                    for mk in mon_keys:
                        if mk == cur_mon:
                            continue
                        try:
                            other_shot, _, _ = vdev.capture_monitor(mk)
                            odiff = _frame_diff_pct(pre_shots.get(mk, other_shot), other_shot)
                            if odiff >= 2.2 and hasattr(vdev, "switch_monitor"):
                                switched_to = vdev.switch_monitor(mk)
                                vdev.move_norm(0.5, 0.5, steps=5)
                                diff = odiff
                                break
                        except Exception:
                            pass
                    if switched_to:
                        break
                if not switched_to and diff < 0.4 and hasattr(vdev, "switch_monitor"):
                    # Check if AT-SPI sees the target app *ACTIVE* or open on another monitor
                    post_ctx, _ = collect_atspi_context(orig_w, orig_h, vdev=vdev)
                    tok = app.strip().lower().split()[0] if app.strip() else ""
                    active_line = post_ctx.splitlines()[1] if len(post_ctx.splitlines()) > 1 else ""
                    for mk in mon_keys:
                        if mk == getattr(vdev, "active_monitor", ""):
                            continue
                        if f"@{mk}" in active_line:
                            switched_to = vdev.switch_monitor(mk)
                            vdev.move_norm(0.5, 0.5, steps=5)
                            break
                        if tok and f"@{mk}" in post_ctx and (tok in post_ctx.lower() or ("chatgpt" in tok and "codex" in post_ctx.lower())):
                            switched_to = vdev.switch_monitor(mk)
                            vdev.move_norm(0.5, 0.5, steps=5)
                            break
                if not switched_to and diff < 0.4 and launched and app.strip():
                    vdev.press_key("super")
                    time.sleep(0.45)
                    vdev.type_text(app.strip().split()[0], press_enter=False)
                    time.sleep(0.25)
                    vdev.press_key("enter")
                    time.sleep(0.9)
                    after_shot, _, _ = vdev.capture_frame()
                    diff = _frame_diff_pct(jpeg_bytes, after_shot)
                extra = f" -> auto-switched view to monitor {switched_to}" if switched_to else (" - WARNING window did not come to foreground" if 0 <= diff < 0.4 else "")
                history.append(f"Step {step}: opened/focused app '{app}' (screen changed {diff}%){extra}")
            elif act == "switch_monitor":
                mon_req = str(plan.get("monitor") or "next")
                if hasattr(vdev, "switch_monitor"):
                    prev_m = getattr(vdev, "active_monitor", "")
                    active_m = vdev.switch_monitor(mon_req)
                    vdev.move_norm(0.5, 0.5, steps=5)
                    warn = ""
                    if active_m == prev_m or (history and "switched monitor view" in history[-1]):
                        warn = " - WARNING: do NOT ping-pong switch_monitor; if target app is not on top, call open_app or press Super Overview to focus it!"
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
                    time.sleep(1.1)
                    after_shot, _, _ = vdev.capture_frame()
                    diff = _frame_diff_pct(jpeg_bytes, after_shot)
                    history.append(f"Step {step}: goto_url '{url_val}' (screen changed {diff}%)")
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
                    time.sleep(0.32)
                    after_shot, _, _ = vdev.capture_frame()
                    diff = _frame_diff_pct(jpeg_bytes, after_shot)
                    history.append(f"Step {step}: {act} [{eid} '{match['name']}'] (screen changed {diff}%)")
            elif act == "move":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                vdev.move_norm(nx, ny, steps=9)
                history.append(f"Step {step}: moved pointer to ({plan.get('x')},{plan.get('y')}) - {status_txt}")
                time.sleep(0.15)
            elif act == "click":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                btn_str = str(plan.get("button", "left")).lower()
                btn = BTN_RIGHT if btn_str == "right" else BTN_LEFT
                clicks = 2 if btn_str == "double" else 1
                vdev.click_norm(nx, ny, button=btn, clicks=clicks)
                time.sleep(0.35)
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
                time.sleep(0.35)
                after_shot, _, _ = vdev.capture_frame()
                diff = _frame_diff_pct(jpeg_bytes, after_shot)
                note = " - WARNING minimal change" if 0 <= diff < 0.1 else f" (changed {diff}%)"
                history.append(f"Step {step}: pasted/typed '{text[:40]}'{note}")
            elif act == "copy":
                if "x" in plan and "y" in plan and plan["x"] is not None:
                    vdev.click_norm(float(plan["x"]) / 1000.0, float(plan["y"]) / 1000.0)
                    time.sleep(0.06)
                if plan.get("select_all"):
                    vdev.hotkey(["ctrl", "a"])
                    time.sleep(0.05)
                vdev.hotkey(["ctrl", "c"])
                time.sleep(0.12)
                copied = get_clipboard().replace("\n", " ")[:120]
                history.append(f"Step {step}: copied clipboard='{copied}'")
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
                time.sleep(0.3)
                history.append(f"Step {step}: pasted clipboard")
            elif act == "hotkey":
                keys = [str(k) for k in plan.get("keys", [])]
                vdev.hotkey(keys)
                history.append(f"Step {step}: hotkey {keys}")
                time.sleep(0.35)
            elif act == "key":
                key_name = str(plan.get("key", ""))
                vdev.press_key(key_name)
                history.append(f"Step {step}: key {key_name}")
                time.sleep(0.35)
            elif act == "scroll":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                delta = int(plan.get("delta", -5))
                vdev.scroll(nx, ny, delta)
                history.append(f"Step {step}: scroll {delta}")
                time.sleep(0.3)
            else:
                time.sleep(min(2.5, float(plan.get("seconds", 0.8))))
                history.append(f"Step {step}: wait")

        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": "Stopped after 22 steps without verified goal completion"})
    except Exception as exc:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": str(exc)[:220]})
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
    run_agent(args.coord_url, tok, args.task_id, args.prompt)
