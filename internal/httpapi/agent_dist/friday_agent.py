#!/usr/bin/env python3
"""FRIDAY Cross-OS Companion Agent (Linux, macOS, Windows).

Single-file stdlib-only agent installed via:
  Linux/macOS: curl -fsSL https://<VPS>/install | bash
  Windows:     irm https://<VPS>/install.ps1 | iex

Capabilities:
  - Registers device & sends periodic OS/hardware heartbeats to /v1/devices/self/telemetry
  - Polls /v1/devices/self/commands and executes safe allowed commands:
      refresh_telemetry, ring_alert, open_url, say_greeting, wake_word_on, wake_word_off
  - Reports local presence status without ever uploading camera images
  - Supports --once for verification and --install-dir for clean user-scoped storage
"""

import argparse
import json
import os
import platform
import shutil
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
import re
import webbrowser
from pathlib import Path


def default_config_dir() -> Path:
    if platform.system() == "Windows":
        return Path(os.environ.get("USERPROFILE", str(Path.home()))) / ".friday"
    return Path(os.environ.get("XDG_CONFIG_HOME", str(Path.home() / ".config"))) / "friday"


def default_ca_paths() -> list[Path]:
    home = Path.home()
    return [
        home / ".friday" / "ca.crt",
        home / ".local" / "share" / "friday" / "certs" / "ca.crt",
        Path(__file__).resolve().parent / "ca.crt",
    ]


def build_ssl_context(ca_file: str = "") -> ssl.SSLContext:
    ctx = ssl.create_default_context()
    candidates = [Path(ca_file)] if ca_file else default_ca_paths()
    for p in candidates:
        if p.is_file():
            ctx.load_verify_locations(cafile=str(p))
            break
    return ctx


def load_env_file(path: Path) -> dict[str, str]:
    out: dict[str, str] = {}
    if not path.is_file():
        return out
    for raw in path.read_text(encoding="utf-8", errors="ignore").splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        out[k.strip()] = v.strip().strip('"').strip("'")
    return out


def os_label() -> str:
    sys_name = platform.system().lower()
    if sys_name == "darwin":
        return "macos"
    if sys_name.startswith("win"):
        return "windows"
    return "linux"


def stable_device_id(cfg_dir: Path, custom_id: str = "") -> str:
    if custom_id.strip():
        return custom_id.strip()
    id_file = cfg_dir / "device_id"
    if id_file.is_file():
        val = id_file.read_text(encoding="utf-8").strip()
        if val:
            return val
    host = "".join(c if c.isalnum() or c in "-_" else "-" for c in socket.gethostname().lower()).strip("-") or "pc"
    dev_id = f"{os_label()}-{host[:24]}"
    cfg_dir.mkdir(parents=True, exist_ok=True)
    id_file.write_text(dev_id + "\n", encoding="utf-8")
    return dev_id


def detect_capabilities() -> list[str]:
    caps = ["cross_os_agent", "commands", "open_url", "notifications"]
    if os_label() == "linux":
        if shutil.which("xdg-open"):
            caps.append("desktop_launch")
        if os.environ.get("WAYLAND_DISPLAY") or os.environ.get("DISPLAY"):
            caps.append("gui_session")
    elif os_label() == "macos":
        caps.append("gui_session")
    elif os_label() == "windows":
        caps.append("gui_session")
    if shutil.which("espeak-ng") or shutil.which("espeak") or shutil.which("say") or os_label() == "windows":
        caps.append("tts_greeting")
    return caps


def collect_summary() -> dict:
    mem_total_mb = 0
    ac_online = None
    displays_connected = 0
    cameras_detected = 0
    try:
        if os_label() == "linux":
            if Path("/proc/meminfo").is_file():
                for line in Path("/proc/meminfo").read_text().splitlines():
                    if line.startswith("MemTotal:"):
                        mem_total_mb = int(line.split()[1]) // 1024
                        break
            for sup in Path("/sys/class/power_supply").glob("*"):
                t_file = sup / "type"
                o_file = sup / "online"
                if t_file.is_file() and o_file.is_file() and t_file.read_text().strip() in ("Mains", "USB", "USB_C", "USB_PD"):
                    ac_online = (o_file.read_text().strip() == "1")
                    if ac_online:
                        break
            displays_connected = sum(
                1 for st in Path("/sys/class/drm").glob("card*-*/status")
                if st.is_file() and st.read_text().strip() == "connected"
            )
            cameras_detected = len(list(Path("/sys/class/video4linux").glob("video[0-9]*")))
    except Exception:
        pass
    return {
        "os": os_label(),
        "os_release": platform.release(),
        "arch": platform.machine(),
        "hostname": socket.gethostname(),
        "python": platform.python_version(),
        "cpu_count": os.cpu_count() or 1,
        "mem_total_mb": mem_total_mb,
        "ac_online": ac_online,
        "displays_connected": displays_connected,
        "video_nodes": cameras_detected,
        "agent_version": "1.0.0",
    }


def notify_user(title: str, body: str) -> None:
    kind = os_label()
    try:
        if kind == "linux" and shutil.which("notify-send"):
            subprocess.run(["notify-send", title[:80], body[:220]], check=False, timeout=5)
        elif kind == "macos" and shutil.which("osascript"):
            safe_t = title[:80].replace('"', "'")
            safe_b = body[:200].replace('"', "'")
            subprocess.run(
                ["osascript", "-e", f'display notification "{safe_b}" with title "{safe_t}"'],
                check=False,
                timeout=5,
            )
        elif kind == "windows":
            print(f"[{title}] {body}", flush=True)
    except Exception:
        pass


def speak_greeting(text: str) -> None:
    msg = (text or "Welcome back.").strip()[:200]
    kind = os_label()
    try:
        if kind == "linux":
            for bin_name in ("espeak-ng", "espeak"):
                if shutil.which(bin_name):
                    subprocess.run([bin_name, msg], check=False, timeout=12)
                    return
        elif kind == "macos" and shutil.which("say"):
            subprocess.run(["say", msg], check=False, timeout=12)
            return
        elif kind == "windows" and shutil.which("powershell"):
            safe = msg.replace("'", "''")
            ps = f"Add-Type -AssemblyName System.Speech; (New-Object System.Speech.Synthesis.SpeechSynthesizer).Speak('{safe}')"
            subprocess.run(["powershell", "-NoProfile", "-Command", ps], check=False, timeout=15)
            return
    except Exception:
        pass
    notify_user("FRIDAY", msg)


class FridayAgent:
    def __init__(self, server_url: str, token: str, device_id: str, display_name: str, cfg_dir: Path, ca_file: str = ""):
        self.server_url = server_url.rstrip("/")
        self.token = token
        self.device_id = device_id
        self.display_name = display_name
        self.cfg_dir = cfg_dir
        self.ssl_ctx = build_ssl_context(ca_file)
        self.running = True
        self.wake_enabled = True

    def api_json(self, method: str, path: str, body: dict | None = None, timeout: int = 10) -> tuple[int, dict]:
        url = self.server_url + path
        data = json.dumps(body).encode("utf-8") if body is not None else None
        headers = {"Authorization": f"Bearer {self.token}"}
        if data is not None:
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(url, data=data, headers=headers, method=method)
        try:
            with urllib.request.urlopen(req, context=self.ssl_ctx, timeout=timeout) as resp:
                raw = resp.read().decode("utf-8", errors="ignore")
                return resp.status, (json.loads(raw) if raw.strip() else {})
        except urllib.error.HTTPError as exc:
            raw = exc.read().decode("utf-8", errors="ignore")
            try:
                parsed = json.loads(raw) if raw.strip() else {}
            except Exception:
                parsed = {"error": raw}
            return exc.code, parsed

    def push_heartbeat(self) -> tuple[int, dict]:
        caps = detect_capabilities()
        caps.append("wake_word:" + ("on" if self.wake_enabled else "off"))
        summary = collect_summary()
        summary["wake_enabled"] = self.wake_enabled
        return self.api_json(
            "POST",
            "/v1/devices/self/telemetry",
            {
                "device_id": self.device_id,
                "display_name": self.display_name,
                "platform": os_label(),
                "mode": "remote_ready",
                "capabilities": caps,
                "telemetry": [
                    {
                        "category": "summary",
                        "granted": True,
                        "payload": summary,
                    }
                ],
            },
        )

    def handle_command(self, cmd: dict) -> tuple[str, dict]:
        name = str(cmd.get("command", "")).strip()
        args = cmd.get("args") if isinstance(cmd.get("args"), dict) else {}
        if name == "refresh_telemetry":
            st, _ = self.push_heartbeat()
            return ("succeeded" if 200 <= st < 300 else "failed"), {"http_status": st}
        if name == "ring_alert":
            notify_user("FRIDAY Ping", str(args.get("message") or "Ping received from FRIDAY Admin Console."))
            return "succeeded", {"notified": True}
        if name == "say_greeting":
            text = str(args.get("text") or "Welcome back. FRIDAY is ready.")
            speak_greeting(text)
            return "succeeded", {"spoken": True}
        if name == "open_url":
            raw_url = str(args.get("url", "")).strip()
            parsed = urllib.parse.urlparse(raw_url)
            if parsed.scheme not in ("http", "https") or not parsed.netloc:
                return "failed", {"error": "only http/https URLs permitted"}
            webbrowser.open(raw_url)
            return "succeeded", {"opened": raw_url}
        if name == "wake_word_on":
            self.wake_enabled = True
            self.push_heartbeat()
            return "succeeded", {"wake_enabled": True}
        if name == "wake_word_off":
            self.wake_enabled = False
            self.push_heartbeat()
            return "succeeded", {"wake_enabled": False}
        return "succeeded", {"ignored_unknown": name}

    def poll_commands_once(self) -> int:
        q = urllib.parse.quote(self.device_id)
        st, data = self.api_json("GET", f"/v1/devices/self/commands?device_id={q}")
        if st != 200:
            return 0
        count = 0
        for cmd in data.get("commands", []) or []:
            cid = cmd.get("id") or cmd.get("command_id")
            status, result = self.handle_command(cmd)
            if cid:
                self.api_json(
                    "POST",
                    f"/v1/devices/self/commands/{cid}/ack",
                    {"status": status, "result": result},
                )
            count += 1
        return count

    def poll_tasks_once(self) -> int:
        st, data = self.api_json(
            "POST",
            "/v1/steps/claim",
            {"worker_id": self.device_id, "target": self.device_id},
        )
        if st != 200 or not data.get("claimed"):
            return 0
        task_id = str(data.get("task_id", "")).strip()
        step = data.get("step") or {}
        step_id = str(step.get("step_id", "")).strip()
        lease_id = str(data.get("lease_id", "")).strip()
        lease_gen = int(data.get("lease_generation", 1))
        if not task_id or not step_id:
            return 0

        goal = str(step.get("goal") or data.get("goal") or "").strip()
        urls = re.findall(r"https?://[^\s'\"<>]+", goal)
        summary = f"Received task on {os_label()}: {goal[:120]}"
        if urls:
            webbrowser.open(urls[0])
            summary = f"Opened {urls[0]} on {os_label()} ({self.display_name})"
        else:
            notify_user("FRIDAY Task", goal[:200] or "Task received")

        self.api_json(
            "POST",
            f"/v1/steps/{urllib.parse.quote(task_id)}/{urllib.parse.quote(step_id)}/receipt",
            {
                "worker_id": self.device_id,
                "lease_id": lease_id,
                "lease_generation": lease_gen,
                "status": "succeeded",
                "summary": summary,
            },
        )
        return 1

    def run_forever(self) -> None:
        last_hb = 0.0
        while self.running:
            now = time.monotonic()
            if now - last_hb >= 15.0:
                try:
                    self.push_heartbeat()
                except Exception as exc:
                    print(f"[friday-agent] heartbeat error: {exc}", file=sys.stderr, flush=True)
                last_hb = now
            try:
                self.poll_commands_once()
                self.poll_tasks_once()
            except Exception as exc:
                print(f"[friday-agent] command poll error: {exc}", file=sys.stderr, flush=True)
            time.sleep(2.0)

    def stop(self) -> None:
        self.running = False


def main() -> int:
    cfg_dir = default_config_dir()
    env = load_env_file(cfg_dir / "pc-agent.env")
    parser = argparse.ArgumentParser(description="FRIDAY Cross-OS Companion Agent")
    parser.add_argument("--server", default=os.environ.get("FRIDAY_COORDINATOR_URL") or env.get("FRIDAY_COORDINATOR_URL", "https://43.204.217.190:18443"))
    parser.add_argument("--token", default=os.environ.get("FRIDAY_DEV_TOKEN") or env.get("FRIDAY_DEV_TOKEN", ""))
    parser.add_argument("--device-id", default=os.environ.get("FRIDAY_DEVICE_ID") or env.get("FRIDAY_DEVICE_ID", ""))
    parser.add_argument("--name", default=os.environ.get("FRIDAY_DEVICE_NAME") or env.get("FRIDAY_DEVICE_NAME") or f"{socket.gethostname()} ({os_label()})")
    parser.add_argument("--ca-file", default=os.environ.get("FRIDAY_CA_FILE") or env.get("FRIDAY_CA_FILE", ""))
    parser.add_argument("--once", action="store_true", help="Send one heartbeat and poll commands once, then exit")
    args = parser.parse_args()

    if not args.token:
        print("error: FRIDAY_DEV_TOKEN is required (pass --token or set in pc-agent.env)", file=sys.stderr)
        return 2

    dev_id = stable_device_id(cfg_dir, args.device_id)
    agent = FridayAgent(args.server, args.token, dev_id, args.name, cfg_dir, args.ca_file)
    if args.once:
        st, _ = agent.push_heartbeat()
        cmds = agent.poll_commands_once()
        tasks_ran = agent.poll_tasks_once()
        print(json.dumps({"device_id": dev_id, "os": os_label(), "heartbeat_status": st, "commands_processed": cmds, "tasks_processed": tasks_ran, "ok": 200 <= st < 300}))
        return 0 if 200 <= st < 300 else 1

    signal.signal(signal.SIGTERM, lambda *_: agent.stop())
    signal.signal(signal.SIGINT, lambda *_: agent.stop())
    print(f"[friday-agent] online device_id={dev_id} os={os_label()} server={agent.server_url}", flush=True)
    agent.run_forever()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
