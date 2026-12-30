#!/usr/bin/env python3
"""
FRIDAY Frameless Corner Looping Video Overlay + Live Voice Duplex Talk Card.
- Strictly undecorated corner card (ZERO close button, ZERO minimize button, ZERO playback controls).
- Plays bundled fridaylive.mp4 in a seamless muted hardware-accelerated loop via GStreamer gtksink.
- Streams 16kHz mono mic PCM over RFC6455 WebSocket to Coordinator /v1/live/duplex and plays 24kHz PCM replies.
"""

import argparse
from desk_arrival import voice_lock
from desk_safety import ActionFence, LocalStop
import base64
import json
import os
import signal
import socket
import ssl
import struct
import subprocess
import sys
import threading
import time
import urllib.parse
from pathlib import Path

# Force XWayland positioning on GNOME Wayland so bottom-right corner placement works cleanly
os.environ.setdefault("GDK_BACKEND", "x11")

import gi
gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
gi.require_version("Gst", "1.0")
from gi.repository import Gdk, GLib, Gst, Gtk, Gio  # noqa: E402

Gst.init(None)


def _build_coord_ssl_context() -> ssl.SSLContext:
    ctx = ssl.create_default_context()
    for ca in (
        Path.home() / ".local" / "share" / "friday" / "certs" / "ca.crt",
        Path(__file__).resolve().parents[3] / "clients" / "android" / "app" / "src" / "main" / "res" / "raw" / "friday_ca.crt",
    ):
        if ca.is_file():
            ctx.load_verify_locations(cafile=str(ca))
            break
    return ctx


def ws_connect(base_url: str, token: str, resume=""):
    u = urllib.parse.urlparse(base_url.rstrip("/") + "/v1/live/duplex")
    is_tls = u.scheme in ("https", "wss")
    port = u.port or (443 if is_tls else 80)
    raw = socket.create_connection((u.hostname, port), timeout=10)
    raw.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
    if is_tls:
        ctx = _build_coord_ssl_context()
        sock = ctx.wrap_socket(raw, server_hostname=u.hostname)
    else:
        sock = raw
    ws_key = base64.b64encode(os.urandom(16)).decode()
    query = urllib.parse.urlencode({"source": "desk", "resume": resume})
    req = (
        f"GET {u.path}?{query} HTTP/1.1\r\n"
        f"Host: {u.hostname}:{port}\r\n"
        "Upgrade: websocket\r\n"
        "Connection: Upgrade\r\n"
        f"Sec-WebSocket-Key: {ws_key}\r\n"
        "Sec-WebSocket-Version: 13\r\n"
        f"Authorization: Bearer {token}\r\n\r\n"
    )
    sock.sendall(req.encode("ascii"))
    buf = b""
    while b"\r\n\r\n" not in buf:
        c = sock.recv(4096)
        if not c:
            raise EOFError("WebSocket handshake EOF")
        buf += c
    first_line = buf.split(b"\r\n", 1)[0].decode(errors="replace")
    if "101" not in first_line:
        raise RuntimeError(f"WebSocket rejected: {first_line}")
    sock.settimeout(None)
    return sock


def ws_send_frame(sock, write_lock: threading.Lock, opcode: int, payload: bytes):
    n = len(payload)
    hdr = bytearray([0x80 | (opcode & 0x0F)])
    if n < 126:
        hdr.append(0x80 | n)
    elif n <= 0xFFFF:
        hdr.extend([0x80 | 126, (n >> 8) & 0xFF, n & 0xFF])
    else:
        hdr.extend([0x80 | 127, 0, 0, 0, 0, (n >> 24) & 0xFF, (n >> 16) & 0xFF, (n >> 8) & 0xFF, n & 0xFF])
    mask = os.urandom(4)
    masked = bytes(payload[i] ^ mask[i % 4] for i in range(n))
    with write_lock:
        sock.sendall(bytes(hdr) + mask + masked)


def ws_read_msg(sock):
    def rx(k: int) -> bytes:
        out = bytearray()
        while len(out) < k:
            c = sock.recv(k - len(out))
            if not c:
                raise EOFError("WebSocket EOF")
            out.extend(c)
        return bytes(out)

    assembled = bytearray()
    msg_op = 0
    while True:
        b1, b2 = rx(2)
        fin = (b1 & 0x80) != 0
        op = b1 & 0x0F
        ln = b2 & 0x7F
        if ln == 126:
            ln = struct.unpack(">H", rx(2))[0]
        elif ln == 127:
            ln = struct.unpack(">Q", rx(8))[0]
        if b2 & 0x80:
            _ = rx(4)
        data = rx(ln) if ln > 0 else b""
        if op in (0x8, 0x9, 0xA):
            return op, data
        if op != 0:
            msg_op = op
        assembled.extend(data)
        if fin:
            return msg_op, bytes(assembled)


class FridayVoiceCardWindow(Gtk.Window):
    def __init__(self, video_path: Path, coord_url: str, token: str, smoke_secs: float = 0.0, resume=""):
        super().__init__(type=Gtk.WindowType.TOPLEVEL)
        self.coord_url = coord_url
        self.token = token
        self.resume = resume
        self.smoke_secs = smoke_secs
        self.running = True
        self.write_lock = threading.Lock()
        self.sock = None
        self.rec_proc = None
        self.play_proc = None
        self.play_lock = threading.Lock()
        self.last_activity = time.monotonic()

        # Pure frameless corner overlay: zero close button, zero minimize button, zero titlebar
        self.set_decorated(False)
        self.set_resizable(False)
        self.set_deletable(False)
        self.set_keep_above(True)
        self.set_skip_taskbar_hint(True)
        self.set_skip_pager_hint(True)
        self.set_accept_focus(False)
        self.set_default_size(144, 188)

        css = b"""
        window.friday-card {
            background-color: #0E1016;
            border-radius: 18px;
            border: 2.5px solid #D32F2F;
        }
        """
        prov = Gtk.CssProvider()
        prov.load_from_data(css)
        Gtk.StyleContext.add_provider_for_screen(
            Gdk.Screen.get_default(), prov, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION
        )
        self.get_style_context().add_class("friday-card")

        # GStreamer muted loop video fill with ZERO playback controls
        self.gtksink = Gst.ElementFactory.make("gtksink", "friday_gtksink")
        self.playbin = Gst.ElementFactory.make("playbin", "friday_playbin")
        self.playbin.set_property("uri", video_path.resolve().as_uri())
        self.playbin.set_property("video-sink", self.gtksink)
        self.playbin.set_property("mute", True)
        self.playbin.set_property("volume", 0.0)
        bus = self.playbin.get_bus()
        bus.add_signal_watch()
        bus.connect("message::eos", self._on_video_eos)

        vid_widget = self.gtksink.get_property("widget")
        vid_widget.set_hexpand(True)
        vid_widget.set_vexpand(True)
        self.add(vid_widget)

        self._place_bottom_right()
        self.connect("realize", lambda *_: self._place_bottom_right())
        self.show_all()
        self.playbin.set_state(Gst.State.PLAYING)

        if smoke_secs > 0:
            GLib.timeout_add(int(smoke_secs * 1000), self.shutdown)
        else:
            threading.Thread(target=self._run_voice_duplex, daemon=True).start()
            GLib.timeout_add(2000, self._check_idle_close)

    def _place_bottom_right(self):
        try:
            disp = Gdk.Display.get_default()
            mon = disp.get_primary_monitor() or disp.get_monitor(0)
            geom = mon.get_geometry()
            w, h = self.get_size()
            if w <= 1:
                w, h = 144, 188
            self.move(geom.x + geom.width - w - 16, geom.y + geom.height - h - 20)
        except Exception:
            pass

    def _on_video_eos(self, _bus, _msg):
        try:
            self.playbin.seek_simple(Gst.Format.TIME, Gst.SeekFlags.FLUSH | Gst.SeekFlags.KEY_UNIT, 0)
        except Exception:
            pass

    def _start_player(self):
        with self.play_lock:
            self._stop_player_locked()
            self.play_proc = subprocess.Popen(
                ["pacat", "--rate=24000", "--channels=1", "--format=s16le", "--latency-msec=40"],
                stdin=subprocess.PIPE,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
            )

    def _stop_player_locked(self):
        if self.play_proc is not None:
            try:
                if self.play_proc.stdin:
                    self.play_proc.stdin.close()
                self.play_proc.terminate()
            except Exception:
                pass
            self.play_proc = None

    def _flush_player(self):
        self._start_player()

    def _window_guide(self, direction):
        if self.running and direction in ("left","right"):
            self._panel_action("window-guide",GLib.Variant("s",direction))
        return False

    def _desk_views(self, preview, controls):
        # Do not auto-start the panel for a voice request.
        if not self.running or not isinstance(preview, str) or not isinstance(controls, str):
            return False
        return self._panel_action("desk-views",GLib.Variant("(ss)",(preview,controls)))

    @staticmethod
    def _panel_action(name,value):
        try:
            bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
            args = GLib.Variant("(sava{sv})", (name,[value],{}))
            bus.call("io.github.ajay.friday.phase1", "/io/github/ajay/friday/phase1",
                     "org.gtk.Actions", "Activate", args, None,
                     Gio.DBusCallFlags.NO_AUTO_START, 700, None, None)
        except GLib.Error:
            pass
        return False

    def _run_voice_duplex(self):
        try:
            self.sock = ws_connect(self.coord_url, self.token, self.resume)
            self._start_player()
            self.rec_proc = subprocess.Popen(
                ["pw-record", "--rate=16000", "--channels=1", "--format=s16", "-"],
                stdout=subprocess.PIPE,
                stderr=subprocess.DEVNULL,
            )

            # Arrival speech is local. A voice session waits for the user.
            def mic_loop():
                import math
                import struct as st
                noise_floor = 180.0
                speaking = False
                silent_chunks = 0
                speech_chunks = 0
                while self.running and self.rec_proc and self.rec_proc.stdout:
                    chunk = self.rec_proc.stdout.read(640)  # 20ms @ 16kHz mono PCM16
                    if not chunk:
                        break
                    try:
                        ws_send_frame(self.sock, self.write_lock, 0x2, chunk)
                        samples = st.unpack("<" + "h" * (len(chunk) // 2), chunk)
                        rms = math.sqrt(sum(s * s for s in samples) / max(1, len(samples)))
                        thresh = max(420.0, noise_floor * 2.4)
                        if rms >= thresh:
                            speaking = True
                            speech_chunks += 1
                            silent_chunks = 0
                        else:
                            if not speaking:
                                noise_floor = (noise_floor * 0.94) + (rms * 0.06)
                            else:
                                silent_chunks += 1
                                if silent_chunks >= 16 and speech_chunks >= 4:  # 320ms post-speech pause -> flush turn immediately
                                    speaking = False
                                    silent_chunks = 0
                                    speech_chunks = 0
                                    ws_send_frame(self.sock, self.write_lock, 0x1, b'{"type":"audio_stream_end"}')
                    except Exception:
                        break

            threading.Thread(target=mic_loop, daemon=True).start()

            while self.running:
                op, payload = ws_read_msg(self.sock)
                if op == 0x8:
                    break
                if op == 0x9:
                    ws_send_frame(self.sock, self.write_lock, 0xA, payload)
                elif op == 0x2 and payload:
                    self.last_activity = time.monotonic()
                    with self.play_lock:
                        p = self.play_proc
                    if p and p.stdin:
                        try:
                            p.stdin.write(payload)
                            p.stdin.flush()
                        except Exception:
                            self._start_player()
                elif op == 0x1:
                    try:
                        ev = json.loads(payload.decode("utf-8", errors="ignore"))
                    except Exception:
                        continue
                    t = ev.get("type")
                    if t in ("user_transcript", "ai_transcript", "turn_complete"):
                        self.last_activity = time.monotonic()
                    if t == "window_guide":
                        GLib.idle_add(self._window_guide,ev.get("direction"))
                        continue
                    if t == "desk_views":
                        GLib.idle_add(self._desk_views, ev.get("preview"), ev.get("controls"))
                    elif t == "interrupted":
                        self._flush_player()
                    elif t == "user_transcript":
                        import re as _re
                        low = _re.sub(r"[^a-z0-9\s]", " ", str(ev.get("text", "")).lower())
                        low = " ".join(low.split())
                        if any(k in low for k in (
                            "bye friday", "by friday", "goodbye friday", "friday bye",
                            "friday call end", "call end", "end call", "end the call",
                            "close card", "close friday", "band kar", "band karo", "stop listening",
                        )):
                            GLib.timeout_add(300, self.shutdown)
        except Exception:
            pass
        finally:
            GLib.idle_add(self.shutdown)

    def _check_idle_close(self):
        if not self.running:
            return False
        if time.monotonic() - self.last_activity > 45.0:
            self.shutdown()
            return False
        return True

    def shutdown(self, *_args):
        if not self.running:
            return False
        self.running = False
        try:
            self.playbin.set_state(Gst.State.NULL)
        except Exception:
            pass
        try:
            if self.rec_proc:
                self.rec_proc.terminate()
        except Exception:
            pass
        with self.play_lock:
            self._stop_player_locked()
        try:
            if self.sock:
                self.sock.close()
        except Exception:
            pass
        Gtk.main_quit()
        return False


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--coord-url", default=os.environ.get("FRIDAY_COORDINATOR_URL", "https://43.204.217.190:18443"))
    p.add_argument("--token", default=os.environ.get("FRIDAY_DEV_TOKEN", ""))
    p.add_argument("--video", default="/home/ajay/Documents/FRIDAY/fridaylive.mp4")
    p.add_argument("--resume", default="")
    p.add_argument("--smoke-secs", type=float, default=0.0)
    args = p.parse_args()

    try:
        owner = voice_lock()
        fence = ActionFence()
    except (OSError, LocalStop):
        return
    win = FridayVoiceCardWindow(Path(args.video), args.coord_url, args.token,
                                smoke_secs=args.smoke_secs, resume=args.resume)
    def check_stop():
        try:
            fence.check()
        except LocalStop:
            return win.shutdown()
        return win.running
    GLib.timeout_add(150, check_stop)
    signal.signal(signal.SIGTERM, lambda *_: GLib.idle_add(win.shutdown))
    signal.signal(signal.SIGINT, lambda *_: GLib.idle_add(win.shutdown))
    Gtk.main()
    owner.close()


if __name__ == "__main__":
    main()
