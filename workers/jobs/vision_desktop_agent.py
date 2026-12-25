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
import io
import json
import os
import re
import shutil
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


def _ease_out_cubic(t: float) -> float:
    return 1.0 - (1.0 - t) ** 3


def _encode_jpeg_resized(img: Image.Image, max_w: int = 1440, quality: int = 72) -> tuple[bytes, int, int]:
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

        # Select primary monitor from Mutter DisplayConfig
        self.monitor_connector = "eDP-1"
        self.frame_w = 1920
        self.frame_h = 1080
        try:
            dc = self.bus.get_object("org.gnome.Mutter.DisplayConfig", "/org/gnome/Mutter/DisplayConfig")
            _, monitors, logical_monitors, _ = dbus.Interface(dc, "org.gnome.Mutter.DisplayConfig").GetCurrentState()
            primary_mon = None
            for lm in logical_monitors:
                if int(lm[4]) == 1 and lm[5]:
                    primary_mon = str(lm[5][0][0])
                    break
            if not primary_mon and logical_monitors and logical_monitors[0][5]:
                primary_mon = str(logical_monitors[0][5][0][0])
            if primary_mon:
                self.monitor_connector = primary_mon
            for mon in monitors:
                if str(mon[0][0]) == self.monitor_connector:
                    for md in mon[1]:
                        if md[6].get("is-current"):
                            self.frame_w = int(md[1])
                            self.frame_h = int(md[2])
                            break
        except Exception:
            pass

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
        self.stream_path = sc_sess.RecordMonitor(self.monitor_connector, {"cursor-mode": dbus.UInt32(1)})
        nid = {"id": None}
        stream_obj = self.bus.get_object("org.gnome.Mutter.ScreenCast", self.stream_path)
        dbus.Interface(stream_obj, "org.gnome.Mutter.ScreenCast.Stream").connect_to_signal(
            "PipeWireStreamAdded", lambda node_id: nid.__setitem__("id", int(node_id))
        )
        self.rd_iface.Start()

        loop = GLib.MainLoop()
        GLib.timeout_add(1200, loop.quit)
        while nid["id"] is None:
            loop.get_context().iteration(True)
            if nid["id"] is not None:
                break
        if nid["id"] is None:
            self.close()
            raise RuntimeError("PipeWireStreamAdded timed out")

        pipe_str = (
            f"pipewiresrc path={nid['id']} do-timestamp=true ! "
            "videoconvert ! video/x-raw,format=RGB ! "
            "appsink name=sink emit-signals=false max-buffers=1 drop=true"
        )
        self.pipe = Gst.parse_launch(pipe_str)
        self.sink = self.pipe.get_by_name("sink")
        self.pipe.set_state(Gst.State.PLAYING)

        self.cur_x = 0.5
        self.cur_y = 0.5
        # Place cursor visibly near primary monitor center so user & GNOME focus align
        self.move_norm(0.5, 0.5, steps=6)

    def close(self):
        try:
            if getattr(self, "pipe", None) is not None:
                self.pipe.set_state(self._Gst.State.NULL)
        except Exception:
            pass
        try:
            if getattr(self, "rd_iface", None) is not None:
                self.rd_iface.Stop()
        except Exception:
            pass

    def capture_frame(self) -> tuple[bytes, int, int]:
        # Drain any queued frame so we always capture the freshest post-action frame
        latest = None
        for _ in range(4):
            s = self.sink.emit("try-pull-sample", 15 * self._Gst.MSECOND)
            if s is None:
                break
            latest = s
        if latest is None:
            latest = self.sink.emit("try-pull-sample", 2 * self._Gst.SECOND)
        if latest is None:
            raise RuntimeError("No PipeWire video frame received from Mutter ScreenCast")
        buf = latest.get_buffer()
        caps = latest.get_caps().get_structure(0)
        _, w = caps.get_int("width")
        _, h = caps.get_int("height")
        self.frame_w, self.frame_h = int(w), int(h)
        ok, mapinfo = buf.map(self._Gst.MapFlags.READ)
        if not ok:
            raise RuntimeError("Failed to map PipeWire frame buffer")
        try:
            img = Image.frombytes("RGB", (self.frame_w, self.frame_h), bytes(mapinfo.data))
        finally:
            buf.unmap(mapinfo)
        return _encode_jpeg_resized(img)

    def move_norm(self, nx: float, ny: float, steps: int = 20):
        nx = max(0.0, min(1.0, nx))
        ny = max(0.0, min(1.0, ny))
        sx, sy = self.cur_x, self.cur_y
        steps = max(1, steps)
        for i in range(1, steps + 1):
            t = _ease_out_cubic(i / steps)
            px = (sx + (nx - sx) * t) * float(self.frame_w)
            py = (sy + (ny - sy) * t) * float(self.frame_h)
            self.rd_iface.NotifyPointerMotionAbsolute(self.stream_path, float(px), float(py))
            time.sleep(0.012)
        self.cur_x, self.cur_y = nx, ny

    def click_norm(self, nx: float, ny: float, button: int = BTN_LEFT, clicks: int = 1):
        self.move_norm(nx, ny, steps=20)
        time.sleep(0.07)
        for _ in range(clicks):
            self.rd_iface.NotifyPointerButton(self._dbus.Int32(button), self._dbus.Boolean(True))
            time.sleep(0.045)
            self.rd_iface.NotifyPointerButton(self._dbus.Int32(button), self._dbus.Boolean(False))
            time.sleep(0.08)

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
        time.sleep(0.035)
        self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(ks), self._dbus.Boolean(False))

    def hotkey(self, keys: list[str]):
        syms = [ks for ks in (self._keysym_for_name(k) for k in keys) if ks is not None]
        for ks in syms:
            self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(ks), self._dbus.Boolean(True))
            time.sleep(0.025)
        for ks in reversed(syms):
            self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(ks), self._dbus.Boolean(False))
            time.sleep(0.02)

    def type_text(self, text: str, press_enter: bool = False):
        for ch in text:
            if ch == "\n":
                self.press_key("enter")
            elif ch == "\t":
                self.press_key("tab")
            else:
                ks = self._Gdk.unicode_to_keyval(ord(ch))
                if ks:
                    self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(int(ks)), self._dbus.Boolean(True))
                    time.sleep(0.015)
                    self.rd_iface.NotifyKeyboardKeysym(self._dbus.UInt32(int(ks)), self._dbus.Boolean(False))
            time.sleep(0.012)
        if press_enter:
            self.press_key("enter")

    def scroll(self, nx: float, ny: float, delta: int):
        self.move_norm(nx, ny, steps=12)
        time.sleep(0.04)
        ticks = max(-10, min(10, int(delta)))
        # Mutter vertical discrete axis: positive steps = scroll DOWN, negative = scroll UP
        step_dir = -1 if ticks > 0 else 1
        for _ in range(abs(ticks)):
            self.rd_iface.NotifyPointerAxisDiscrete(self._dbus.UInt32(0), self._dbus.Int32(step_dir))
            time.sleep(0.04)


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

    def move_norm(self, nx: float, ny: float, steps: int = 18):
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
            time.sleep(0.012)
        self.cur_x, self.cur_y = nx, ny

    def click_norm(self, nx: float, ny: float, button: int = BTN_LEFT, clicks: int = 1):
        self.move_norm(nx, ny, steps=18)
        time.sleep(0.06)
        for _ in range(clicks):
            self._emit(EV_KEY, button, 1)
            self._emit(EV_SYN, SYN_REPORT, 0)
            time.sleep(0.045)
            self._emit(EV_KEY, button, 0)
            self._emit(EV_SYN, SYN_REPORT, 0)
            time.sleep(0.07)

    def press_key(self, name: str):
        code = SPECIAL_KEYS.get(name.strip().lower())
        if code is None:
            pair = CHAR_MAP.get(name.strip().lower())
            code = pair[0] if pair else None
        if code is None:
            return
        self._emit_fd(self.fd_kbd, EV_KEY, code, 1)
        self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
        time.sleep(0.04)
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
            time.sleep(0.03)
        for c in reversed(codes):
            self._emit_fd(self.fd_kbd, EV_KEY, c, 0)
            self._emit_fd(self.fd_kbd, EV_SYN, SYN_REPORT, 0)
            time.sleep(0.025)

    def type_text(self, text: str, press_enter: bool = False):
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
    with urllib.request.urlopen(req, timeout=15) as resp:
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


def _vision_candidates(primary_key: str, primary_model: str) -> list[tuple[str, str]]:
    models = []
    for m in (primary_model, "gemini-3-flash-preview", "gemini-3.1-flash-lite-preview"):
        m = (m or "").strip()
        if m and m not in models:
            models.append(m)
    keys = []
    for k in (
        os.environ.get("GEMINI_PLAN_KEY", ""),
        primary_key,
        os.environ.get("GEMINI_CHAT_KEY", ""),
        os.environ.get("GEMINI_LIVE_KEY", ""),
    ):
        k = (k or "").strip()
        if k and k not in keys:
            keys.append(k)
    pairs: list[tuple[str, str]] = []
    for m in models:
        for k in keys:
            pairs.append((m, k))
    return pairs


def _post_gemini_vision(api_key: str, model: str, payload: dict, timeout: int = 30) -> dict:
    last_err: Exception | None = None
    for m, k in _vision_candidates(api_key, model):
        req = urllib.request.Request(
            f"https://generativelanguage.googleapis.com/v1beta/models/{m}:generateContent",
            data=json.dumps(payload).encode(),
            headers={"Content-Type": "application/json", "x-goog-api-key": k},
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                return json.loads(resp.read())
        except urllib.error.HTTPError as e:
            body = ""
            try:
                body = e.read().decode("utf-8", errors="ignore")[:240]
            except Exception:
                pass
            last_err = RuntimeError(f"Vision HTTP {e.code} ({m}): {body}")
            if e.code in (404, 429, 500, 502, 503, 504):
                continue
            raise last_err
        except Exception as e:
            last_err = e
            continue
    raise last_err or RuntimeError("No Gemini vision key/model succeeded")


def verify_desktop_goal(api_key: str, model: str, goal: str, jpeg_bytes: bytes, claimed_summary: str) -> tuple[bool, str]:
    """Independent visual self-verification gate before allowing desktop agent to report done."""
    prompt = (
        f"Goal: {goal}\nClaimed completion summary: {claimed_summary}\n"
        "Inspect ONLY the provided screenshot objectively. Is the requested goal ACTUALLY visibly accomplished on screen right now?\n"
        'Return ONLY JSON: {"verified":true|false,"reason":"brief exact observation"}'
    )
    payload = {
        "contents": [{"role": "user", "parts": [{"text": prompt}, {"inline_data": {"mime_type": "image/jpeg", "data": base64.b64encode(jpeg_bytes).decode()}}]}],
        "generationConfig": {"temperature": 0.0, "responseMimeType": "application/json"},
    }
    try:
        d = _post_gemini_vision(api_key, model, payload, timeout=22)
        txt = d["candidates"][0]["content"]["parts"][0]["text"].strip()
        txt = re.sub(r"^```(?:json)?\s*|\s*```$", "", txt, flags=re.DOTALL).strip()
        parsed = json.loads(txt)
        return bool(parsed.get("verified", False)), str(parsed.get("reason", ""))
    except Exception as exc:
        print(f"[verify_desktop_goal] {exc}", file=sys.stderr, flush=True)
        return False, f"Verification call failed: {exc}"


def ask_gemini_vision(api_key: str, model: str, goal: str, jpeg_bytes: bytes, history: list[str], step: int, orig_w: int, orig_h: int) -> dict:
    sys_prompt = (
        "You are FRIDAY Desktop Computer-Use Vision Agent controlling Ajay's Linux GNOME desktop visually (just like Skydive). "
        "Examine the live desktop screenshot carefully and output ONLY a single raw JSON object (no markdown fences) for the next atomic action.\n"
        f"Desktop resolution shown in screenshot: {orig_w}x{orig_h} (primary monitor).\n"
        "Normalized coordinate space for x and y is 0..1000 (x=0 left edge, x=1000 right edge, y=0 top edge, y=1000 bottom edge).\n"
        "Allowed actions:\n"
        '1) {"thought":"...","action":"open_app","app":"brave-browser | google-chrome | code | nautilus | gnome-calculator | gnome-terminal","url":"optional https://...","status":"..."}\n'
        '2) {"thought":"...","action":"move","x":500,"y":500,"status":"..."} (smoothly move visible pointer to hover/highlight an element)\n'
        '3) {"thought":"...","action":"click","x":500,"y":500,"button":"left|right|double","status":"..."}\n'
        '4) {"thought":"...","action":"type","x":500,"y":500,"text":"...","press_enter":true,"status":"..."} (x,y optional if field is already focused)\n'
        '5) {"thought":"...","action":"hotkey","keys":["ctrl","l"],"status":"..."}\n'
        '6) {"thought":"...","action":"key","key":"enter|escape|tab|super|backspace|space|up|down","status":"..."}\n'
        '7) {"thought":"...","action":"scroll","x":500,"y":500,"delta":-4,"status":"..."} (negative scrolls down, positive up)\n'
        '8) {"thought":"...","action":"wait","seconds":2,"status":"..."}\n'
        '9) {"thought":"...","action":"done","summary":"Exact verified observation of completion","status":"Completed"}\n'
        '10) {"thought":"...","action":"error","summary":"Reason why task cannot proceed"}\n'
        "Rules:\n"
        "- Never claim done until the screenshot actually shows the requested result.\n"
        "- Always click real visible UI elements (buttons, search bars, links, thumbnails) cleanly using exact normalized center coordinates.\n"
        "- If a browser or app opens on another monitor or isn't visible yet, launch it once with open_app; afterwards control it visibly via click/type/scroll/hotkey."
    )
    hist_text = "\n".join(history[-8:]) if history else "None yet."
    user_text = f"Goal: {goal}\nStep: {step}/22\nRecent actions:\n{hist_text}\nLook at the current screenshot and return JSON:"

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

    d = _post_gemini_vision(api_key, model, payload, timeout=35)
    txt = d["candidates"][0]["content"]["parts"][0]["text"].strip()
    txt = re.sub(r"^```(?:json)?\s*|\s*```$", "", txt, flags=re.DOTALL).strip()
    return json.loads(txt)


def safe_launch_app(app_name: str, opt_url: str = ""):
    allowed = {
        "brave": "brave-browser",
        "brave-browser": "brave-browser",
        "chrome": "google-chrome",
        "google-chrome": "google-chrome",
        "chromium": "chromium",
        "files": "nautilus",
        "nautilus": "nautilus",
        "calculator": "gnome-calculator",
        "gnome-calculator": "gnome-calculator",
        "terminal": "gnome-terminal",
        "gnome-terminal": "gnome-terminal",
        "vscode": "code",
        "code": "code",
        "settings": "gnome-control-center",
        "gedit": "gnome-text-editor",
    }
    key = app_name.strip().lower().split()[0]
    exe_name = allowed.get(key, key)
    exe = shutil.which(exe_name) or shutil.which(app_name.strip())
    if not exe or "/" in app_name.strip().replace(exe or "", ""):
        return False
    cmd = [exe]
    if exe_name in ("brave-browser", "google-chrome", "chromium"):
        cmd.append("--new-window")
    if opt_url and (opt_url.startswith("https://") or opt_url.startswith("http://")):
        cmd.append(opt_url)
    env = dict(os.environ)
    env.setdefault("DISPLAY", ":0")
    env.setdefault("WAYLAND_DISPLAY", "wayland-0")
    env.setdefault("XDG_RUNTIME_DIR", f"/run/user/{os.getuid()}")
    subprocess.Popen(cmd, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
    return True


def run_agent(coord_url: str, token: str, task_id: str, goal: str):
    api_key = (os.environ.get("GEMINI_PLAN_KEY") or os.environ.get("GEMINI_CHAT_KEY") or os.environ.get("GEMINI_LIVE_KEY") or "").strip()
    model = os.environ.get("FRIDAY_VISION_MODEL", "gemini-3-flash-preview").strip()
    if not api_key:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": "Missing GEMINI_PLAN_KEY/GEMINI_CHAT_KEY"})
        return

    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "running", "receipt": f"Starting desktop vision agent ({model})"})
    vdev = create_desktop_backend()
    history: list[str] = []
    last_url = "desktop://linux"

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
                            vdev.type_text(txt.rstrip("\n"), press_enter=txt.endswith("\n"))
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
                # Stream frame silently while paused in human takeover
                try:
                    shot, _, _ = vdev.capture_frame()
                    coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/takeover/frame", {
                        "current_url": last_url,
                        "status_text": "Takeover active (your control)",
                        "frame_jpeg_base64": base64.b64encode(shot).decode(),
                    })
                except Exception:
                    pass
                time.sleep(0.55)

            # 2. Capture silent desktop frame & stream to mobile
            jpeg_bytes, orig_w, orig_h = vdev.capture_frame()
            coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/takeover/frame", {
                "current_url": last_url,
                "status_text": f"Step {step}: Inspecting screen...",
                "frame_jpeg_base64": base64.b64encode(jpeg_bytes).decode(),
            })

            # 3. Ask Gemini Vision for the next screen action
            try:
                plan = ask_gemini_vision(api_key, model, goal, jpeg_bytes, history, step, orig_w, orig_h)
            except Exception as exc:
                history.append(f"Step {step} vision error: {exc}")
                time.sleep(1.2)
                continue

            act = str(plan.get("action", "")).lower().strip()
            status_txt = str(plan.get("status") or plan.get("thought") or act)[:140]
            coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/takeover/frame", {
                "current_url": str(plan.get("url") or last_url),
                "status_text": status_txt,
                "frame_jpeg_base64": "",
            })

            if act == "done":
                summary = str(plan.get("summary") or "Completed desktop goal.")
                final_shot, _, _ = vdev.capture_frame()
                verified, reason = verify_desktop_goal(api_key, model, goal, final_shot, summary)
                if not verified and step < 21:
                    history.append(f"Step {step} VERIFICATION REJECTED 'done': {reason or 'Goal not visually confirmed yet'}. Keep working cleanly.")
                    time.sleep(0.5)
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
                # Move cursor to center of captured primary monitor so new windows spawn here
                vdev.move_norm(0.5, 0.5, steps=8)
                launched = safe_launch_app(app, opt_url)
                if not launched and app.strip():
                    # Universal human fallback via GNOME Overview Search for any installed GUI app
                    vdev.press_key("super")
                    time.sleep(0.55)
                    vdev.type_text(app.strip(), press_enter=True)
                time.sleep(2.4)
                after_shot, _, _ = vdev.capture_frame()
                diff = _frame_diff_pct(jpeg_bytes, after_shot)
                history.append(f"Step {step}: opened app '{app}' (screen changed {diff}%)" + (" - WARNING window may have spawned elsewhere, check screen or press Super" if 0 <= diff < 0.4 else ""))
            elif act == "move":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                vdev.move_norm(nx, ny, steps=22)
                history.append(f"Step {step}: moved pointer to ({plan.get('x')},{plan.get('y')}) - {status_txt}")
                time.sleep(0.45)
            elif act == "click":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                btn_str = str(plan.get("button", "left")).lower()
                btn = BTN_RIGHT if btn_str == "right" else BTN_LEFT
                clicks = 2 if btn_str == "double" else 1
                vdev.click_norm(nx, ny, button=btn, clicks=clicks)
                time.sleep(1.0)
                after_shot, _, _ = vdev.capture_frame()
                diff = _frame_diff_pct(jpeg_bytes, after_shot)
                note = " - WARNING click caused minimal screen change, adjust target!" if 0 <= diff < 0.15 else f" (screen changed {diff}%)"
                history.append(f"Step {step}: {btn_str} click at ({plan.get('x')},{plan.get('y')}) - {status_txt}{note}")
            elif act == "type":
                if "x" in plan and "y" in plan and plan["x"] is not None:
                    vdev.click_norm(float(plan["x"]) / 1000.0, float(plan["y"]) / 1000.0)
                    time.sleep(0.2)
                text = str(plan.get("text", ""))
                vdev.type_text(text, press_enter=bool(plan.get("press_enter", False)))
                time.sleep(1.2)
                after_shot, _, _ = vdev.capture_frame()
                diff = _frame_diff_pct(jpeg_bytes, after_shot)
                note = " - WARNING input had minimal visible change (ensure field focused)" if 0 <= diff < 0.15 else f" (screen changed {diff}%)"
                history.append(f"Step {step}: typed '{text[:40]}'{note}")
            elif act == "hotkey":
                keys = [str(k) for k in plan.get("keys", [])]
                vdev.hotkey(keys)
                history.append(f"Step {step}: hotkey {keys}")
                time.sleep(1.0)
            elif act == "key":
                key_name = str(plan.get("key", ""))
                vdev.press_key(key_name)
                history.append(f"Step {step}: key {key_name}")
                time.sleep(1.0)
            elif act == "scroll":
                nx = float(plan.get("x", 500)) / 1000.0
                ny = float(plan.get("y", 500)) / 1000.0
                delta = int(plan.get("delta", -4))
                vdev.scroll(nx, ny, delta)
                history.append(f"Step {step}: scroll {delta}")
                time.sleep(0.8)
            else:
                time.sleep(float(plan.get("seconds", 1.5)))
                history.append(f"Step {step}: wait")

        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": "Stopped after 22 steps without verified goal completion"})
    except Exception as exc:
        coord_request(coord_url, token, "POST", f"/v1/tasks/{task_id}/worker-status", {"state": "failed", "receipt": str(exc)[:220]})
    finally:
        vdev.close()


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--coord-url", default="http://127.0.0.1:18080")
    p.add_argument("--task-id", required=True)
    p.add_argument("--prompt", required=True)
    args = p.parse_args()
    tok = os.environ.get("FRIDAY_WORKER_TOKEN", "").strip()
    if not tok:
        print("FRIDAY_WORKER_TOKEN required", file=sys.stderr)
        sys.exit(2)
    run_agent(args.coord_url, tok, args.task_id, args.prompt)
