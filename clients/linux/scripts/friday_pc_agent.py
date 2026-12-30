#!/usr/bin/env python3
"""
FRIDAY Linux PC Agent Daemon ("Second Home").
Works identically whether Coordinator runs on a remote VPS OR locally on this machine:
1) Sends heartbeats & presence for `desktop-linux` ("Ajay's Linux Laptop").
2) Polls `/v1/steps/claim` (target="desktop-linux") to claim & run Admin desktop tasks via vision_desktop_agent.py.
3) Polls `/v1/devices/self/commands` so Phone/Nav wake toggles & remote controls work cleanly on PC.
4) Runs local offline-first "Hey Friday" / "Friday" wake-word detection when toggled ON and launches
   the frameless corner looping fridaylive.mp4 voice card (`friday_voice_card.py`).
"""

import argparse
import glob
import io
import json
import os
import signal
import ssl
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
import wave
from pathlib import Path

from desk_safety import LocalStop, stop_token
from desk_input import DesktopFence, paused

import numpy as np

REPO_ROOT = Path(os.environ.get("FRIDAY_REPO_ROOT", "/home/ajay/Documents/FRIDAY"))
CONFIG_DIR = Path(os.environ.get("XDG_CONFIG_HOME", str(Path.home() / ".config"))) / "friday"
WAKE_STATE_FILE = CONFIG_DIR / "wake_state.json"
PC_ENV_FILE = CONFIG_DIR / "pc-agent.env"
ENV_FILE = REPO_ROOT / ".env"

def _build_coord_ssl_context() -> ssl.SSLContext:
    ctx = ssl.create_default_context()
    for ca in (
        Path.home() / ".local" / "share" / "friday" / "certs" / "ca.crt",
        REPO_ROOT / "clients" / "android" / "app" / "src" / "main" / "res" / "raw" / "friday_ca.crt",
    ):
        if ca.is_file():
            ctx.load_verify_locations(cafile=str(ca))
            break
    return ctx


SSL_CTX = _build_coord_ssl_context()


def load_env_defaults():
    for env_file in (ENV_FILE, PC_ENV_FILE):
        if not env_file.exists():
            continue
        for line in env_file.read_text(encoding="utf-8", errors="ignore").splitlines():
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            k, v = line.split("=", 1)
            k = k.strip()
            v = v.strip().strip('"').strip("'")
            if k and k not in os.environ:
                os.environ[k] = v


def read_wake_enabled() -> bool:
    try:
        data = json.loads(WAKE_STATE_FILE.read_text(encoding="utf-8"))
        return bool(data.get("enabled", True))
    except Exception:
        return True


def write_wake_enabled(enabled: bool):
    CONFIG_DIR.mkdir(parents=True, exist_ok=True)
    WAKE_STATE_FILE.write_text(json.dumps({"enabled": bool(enabled), "updated_utc": int(time.time() * 1000)}), encoding="utf-8")


def api_json(coord_url: str, token: str, method: str, path: str, body: dict | None = None, timeout: int = 10) -> tuple[int, dict]:
    url = coord_url.rstrip("/") + path
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(
        url,
        data=data,
        method=method,
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
        },
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout, context=SSL_CTX if url.startswith("https://") else None) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else {})
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, {"error": raw.decode(errors="ignore")}


class FridayPcAgent:
    def __init__(self, coord_url: str, token: str, worker_id: str = "desktop-linux"):
        self.coord_url = coord_url.rstrip("/")
        self.token = token
        self.worker_id = worker_id
        self.running = True
        self.card_proc: subprocess.Popen | None = None
        self.card_lock = threading.Lock()
        self.whisper_model = None
        if not WAKE_STATE_FILE.exists():
            write_wake_enabled(True)

    def _voice_card_active(self) -> bool:
        with self.card_lock:
            if self.card_proc is None:
                return False
            if self.card_proc.poll() is None:
                return True
            self.card_proc = None
            return False

    def launch_voice_card(self):
        with self.card_lock:
            if self.card_proc is not None and self.card_proc.poll() is None:
                return
            script = str(REPO_ROOT / "clients" / "linux" / "scripts" / "friday_voice_card.py")
            video = str(REPO_ROOT / "fridaylive.mp4")
            env = dict(os.environ)
            env.setdefault("DISPLAY", ":0")
            env.setdefault("WAYLAND_DISPLAY", "wayland-0")
            env.setdefault("XDG_RUNTIME_DIR", f"/run/user/{os.getuid()}")
            env["GDK_BACKEND"] = "x11"
            env["FRIDAY_DEV_TOKEN"] = self.token
            self.card_proc = subprocess.Popen(
                ["python3", script, "--coord-url", self.coord_url, "--video", video],
                env=env,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                start_new_session=True,
            )

    def stop_voice_card(self):
        with self.card_lock:
            if self.card_proc is not None and self.card_proc.poll() is None:
                try:
                    self.card_proc.terminate()
                except Exception:
                    pass
            self.card_proc = None

    def heartbeat_loop(self):
        while self.running:
            try:
                wake_on = read_wake_enabled()
                caps = ["wake_word:" + ("on" if wake_on else "off"), "voice_card"] + ([] if paused() else ["desktop_control", "portal_required"])
                api_json(
                    self.coord_url,
                    self.token,
                    "POST",
                    "/v1/devices/self/telemetry",
                    {
                        "device_id": self.worker_id,
                        "display_name": "Ajay's Linux Laptop",
                        "platform": "linux",
                        "mode": "remote_ready",
                        "capabilities": caps,
                        "telemetry": [
                            {
                                "category": "summary",
                                "granted": True,
                                "payload": {"wake_enabled": wake_on, "voice_card_active": self._voice_card_active()},
                            }
                        ],
                    },
                )
            except Exception:
                pass
            time.sleep(6.0)

    def command_poll_loop(self):
        while self.running:
            try:
                st, data = api_json(
                    self.coord_url,
                    self.token,
                    "GET",
                    f"/v1/devices/self/commands?device_id={self.worker_id}",
                )
                if st == 200:
                    for cmd in data.get("commands", []):
                        cid = cmd.get("id") or cmd.get("command_id")
                        cname = str(cmd.get("command", "")).strip()
                        if cname == "wake_word_on":
                            write_wake_enabled(True)
                        elif cname == "wake_word_off":
                            write_wake_enabled(False)
                            self.stop_voice_card()
                        elif cname == "wake_word_toggle":
                            nxt = not read_wake_enabled()
                            write_wake_enabled(nxt)
                            if not nxt:
                                self.stop_voice_card()
                        elif cname == "open_voice_card":
                            self.launch_voice_card()
                        elif cname == "refresh_telemetry":
                            wake_on = read_wake_enabled()
                            caps = ["wake_word:" + ("on" if wake_on else "off"), "voice_card"] + ([] if paused() else ["desktop_control", "portal_required"])
                            api_json(
                                self.coord_url,
                                self.token,
                                "POST",
                                "/v1/devices/self/telemetry",
                                {
                                    "device_id": self.worker_id,
                                    "display_name": "Ajay's Linux Laptop",
                                    "platform": "linux",
                                    "mode": "remote_ready",
                                    "capabilities": caps,
                                    "telemetry": [
                                        {
                                            "category": "summary",
                                            "granted": True,
                                            "payload": {"wake_enabled": wake_on, "voice_card_active": self._voice_card_active()},
                                        }
                                    ],
                                },
                            )
                        if cid:
                            api_json(
                                self.coord_url,
                                self.token,
                                "POST",
                                f"/v1/devices/self/commands/{cid}/ack",
                                {"status": "succeeded", "result": {"wake_enabled": read_wake_enabled()}},
                            )
            except Exception:
                pass
            time.sleep(1.5)

    def _run_claimed_task(self, claimed: dict, fence):
        task_id = claimed["task_id"]
        step = claimed.get("step", "execute")
        gen = int(claimed.get("generation", 1))
        payload = {}
        try:
            payload = json.loads(claimed.get("payload") or "{}")
        except Exception:
            pass
        prompt = str(payload.get("prompt") or claimed.get("operation") or "").strip()

        agent_script = str(REPO_ROOT / "workers" / "jobs" / "vision_desktop_agent.py")
        env = dict(os.environ)
        env["FRIDAY_WORKER_GENERATION"] = str(gen)
        env["FRIDAY_WORKER_ID"] = self.worker_id
        env["FRIDAY_WORKER_TOKEN"] = self.token
        env.setdefault("DISPLAY", ":0")
        env.setdefault("WAYLAND_DISPLAY", "wayland-0")
        env.setdefault("XDG_RUNTIME_DIR", f"/run/user/{os.getuid()}")
        if not env.get("XAUTHORITY"):
            cands = sorted(glob.glob(f"/run/user/{os.getuid()}/.mutter-Xwaylandauth.*"))
            if cands:
                env["XAUTHORITY"] = cands[0]

        fence.check()
        proc = subprocess.Popen(
            ["python3", agent_script, "--coord-url", self.coord_url, "--task-id", task_id, "--prompt", prompt],
            env=env,
            cwd=str(REPO_ROOT),
        )
        # The old 25 s sleep left children running after Stop or a lost lease.
        try:
            renew_at = time.monotonic()+25
            while proc.poll() is None:
                fence.check()
                if not self.running:
                    raise LocalStop()
                if time.monotonic() >= renew_at:
                    status,_ = api_json(self.coord_url,self.token,"POST",
                        f"/v1/steps/{task_id}/{step}/renew",
                        {"worker":self.worker_id,"generation":gen,"lease_seconds":120}, timeout=3)
                    if status != 200:
                        raise LocalStop("Lease lost")
                    renew_at = time.monotonic()+25
                time.sleep(.12)
        except Exception:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=2)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
            raise LocalStop("Desktop task interrupted")
        rc = proc.returncode
        if rc != 0:
            api_json(
                self.coord_url,
                self.token,
                "POST",
                f"/v1/tasks/{task_id}/worker-status",
                {"generation": gen, "worker": self.worker_id, "state": "failed", "receipt": f"PC agent exited with code {rc}"},
            )

    def task_claim_loop(self):
        while self.running:
            try:
                fence = DesktopFence()
                st, claimed = api_json(
                    self.coord_url,
                    self.token,
                    "POST",
                    "/v1/steps/claim",
                    {"worker": self.worker_id, "target": self.worker_id, "lease_seconds": 120},
                )
                if st == 200 and claimed.get("task_id"):
                    try:
                        fence.check()
                        self._run_claimed_task(claimed,fence)
                    except LocalStop:
                        api_json(self.coord_url, self.token, "POST",
                                 f"/v1/tasks/{claimed['task_id']}/worker-status",
                                 {"generation": claimed.get("generation"), "worker": self.worker_id, "state": "cancelled", "receipt": "Local session changed during claim"})
                        continue
                    continue
            except Exception:
                pass
            time.sleep(0.65)

    def _ensure_whisper(self):
        if self.whisper_model is None:
            from faster_whisper import WhisperModel
            self.whisper_model = WhisperModel("tiny", device="cpu", compute_type="int8")
        return self.whisper_model

    def wake_word_loop(self):
        """Offline passive mic wake-word detector ('Hey Friday' / 'Friday') toggling via wake_state.json."""
        ring_chunks: list[bytes] = []
        max_chunks = 24  # ~1.5s @ 64ms chunks
        cooldown_until = 0.0
        proc = None

        while self.running:
            if not read_wake_enabled() or self._voice_card_active():
                if proc is not None:
                    try:
                        proc.terminate()
                    except Exception:
                        pass
                    proc = None
                ring_chunks.clear()
                time.sleep(0.45)
                continue

            if proc is None or proc.poll() is not None:
                env = dict(os.environ)
                env.setdefault("XDG_RUNTIME_DIR", f"/run/user/{os.getuid()}")
                proc = subprocess.Popen(
                    ["pw-record", "-P", '{ application.name = "FRIDAY wake" }', "--rate=16000", "--channels=1", "--format=s16", "-"],
                    stdout=subprocess.PIPE,
                    stderr=subprocess.DEVNULL,
                    env=env,
                )

            chunk = proc.stdout.read(2048) if proc.stdout else b""  # 64ms @ 16kHz PCM16
            if not chunk:
                time.sleep(0.2)
                continue

            ring_chunks.append(chunk)
            if len(ring_chunks) > max_chunks:
                ring_chunks.pop(0)

            now = time.monotonic()
            if now < cooldown_until or len(ring_chunks) < 12:
                continue

            samples = np.frombuffer(b"".join(ring_chunks[-14:]), dtype=np.int16)
            rms = float(np.sqrt(np.mean(samples.astype(np.float32) ** 2))) if len(samples) else 0.0
            if rms < 900.0:
                continue

            # Transcribe recent 1.4s speech window locally offline via cached tiny Whisper
            try:
                model = self._ensure_whisper()
                wav_io = io.BytesIO()
                with wave.open(wav_io, "wb") as wf:
                    wf.setnchannels(1)
                    wf.setsampwidth(2)
                    wf.setframerate(16000)
                    wf.writeframes(b"".join(ring_chunks))
                wav_io.seek(0)
                segs, _ = model.transcribe(wav_io, language="en", beam_size=1, vad_filter=True)
                text = " ".join(s.text for s in segs).lower().strip()
                if any(w in text for w in ("friday", "hey friday", "hi friday", "ok friday", "frida", "fry day")):
                    cooldown_until = time.monotonic() + 6.0
                    ring_chunks.clear()
                    self.launch_voice_card()
                else:
                    cooldown_until = time.monotonic() + 1.0
            except Exception:
                cooldown_until = time.monotonic() + 2.0

    def run(self):
        threads = [
            threading.Thread(target=self.heartbeat_loop, daemon=True),
            threading.Thread(target=self.command_poll_loop, daemon=True),
            threading.Thread(target=self.task_claim_loop, daemon=True),
            threading.Thread(target=self.wake_word_loop, daemon=True),
        ]
        stamp = stop_token()
        for t in threads:
            t.start()
        while self.running:
            time.sleep(0.25)
            try:
                current = stop_token()
            except LocalStop:
                self.stop_voice_card()
                continue
            if current != stamp:
                self.stop_voice_card()
                stamp = current

    def stop(self):
        self.running = False
        self.stop_voice_card()


def main():
    load_env_defaults()
    p = argparse.ArgumentParser()
    p.add_argument("--coord-url", default=os.environ.get("FRIDAY_COORDINATOR_URL", "https://43.204.217.190:18443"))
    p.add_argument("--token", default=os.environ.get("FRIDAY_DEV_TOKEN", "personal-usb-tok"))
    p.add_argument("--toggle-wake", action="store_true")
    p.add_argument("--open-card", action="store_true")
    args = p.parse_args()

    if args.toggle_wake:
        nxt = not read_wake_enabled()
        write_wake_enabled(nxt)
        print(json.dumps({"wake_enabled": nxt}))
        subprocess.run(["notify-send", "FRIDAY Wake Word", "Listening ('Hey Friday') ON" if nxt else "Wake Word OFF"], check=False)
        return

    agent = FridayPcAgent(args.coord_url, args.token)
    if args.open_card:
        agent.launch_voice_card()
        return

    signal.signal(signal.SIGTERM, lambda *_: agent.stop())
    signal.signal(signal.SIGINT, lambda *_: agent.stop())
    agent.run()


if __name__ == "__main__":
    main()
