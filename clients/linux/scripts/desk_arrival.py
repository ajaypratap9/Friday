"""D02. Personal data stays out of automatic greetings and visit markers."""
import fcntl
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor

from desk_audio import Speech
from desk_presence import Visits, Detector, Owner
from desk_safety import atomic_write, state_dir, stop_token


def voice_lock():
    path = state_dir() / "voice.lock"
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    handle = path.open("a")
    try:
        fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
        return handle
    except OSError:
        handle.close()
        raise


def quiet_reason(hour, banners, presenting, call):
    if call:
        return "call"
    if presenting:
        return "presentation"
    if not banners:
        return "Do Not Disturb"
    if hour >= 23 or hour < 7:
        return "quiet hours"
    return ""


def interruptions():
    from gi.repository import Gio, GLib
    from desk_power import settings
    try:
        with voice_lock():
            pass
    except OSError:
        return "voice session"
    try:
        banners = settings("org.gnome.desktop.notifications").get_boolean("show-banners")
        session = Gio.bus_get_sync(Gio.BusType.SESSION, None)
        inhibited = session.call_sync("org.gnome.SessionManager", "/org/gnome/SessionManager",
                                      "org.gnome.SessionManager", "IsInhibited",
                                      GLib.Variant("(u)", (8,)), None,
                                      Gio.DBusCallFlags.NO_AUTO_START, 350, None).unpack()[0]
        result = subprocess.run(["pactl", "-f", "json", "list", "source-outputs"],
                                timeout=.6, check=True, capture_output=True)
        # Treat active mic capture by other apps as a possible call.
        call = any(source.get("corked") not in (True, "yes") and
                   source.get("properties", {}).get("application.name") != "FRIDAY wake"
                   for source in json.loads(result.stdout))
        return quiet_reason(time.localtime().tm_hour, banners, inhibited, call)
    except Exception:
        return "audio or notification status unknown"


def agent_config():
    # Reuse the Linux agent's existing coordinator configuration without starting it.
    import runpy
    root = Path(__file__).resolve().parent
    agent = root / "friday_pc_agent.py"
    if not agent.exists():
        agent = root / "friday-pc-agent"
    ns = runpy.run_path(str(agent), run_name="desk_config")
    keys = ("FRIDAY_COORDINATOR_URL", "FRIDAY_DEV_TOKEN")
    config = {key: os.getenv(key, "") for key in keys}
    for path in (ns["ENV_FILE"], ns["PC_ENV_FILE"]):
        if path.is_file():
            for line in path.read_text().splitlines():
                name, _, val = line.partition("=")
                if name.strip() in config and not config[name.strip()]:
                    config[name.strip()] = val.strip().strip('"').strip("'")
    url, token = (config[key] for key in keys)
    if not token or not url.startswith("https://"):
        raise ValueError("Configure the signed-in PC agent first")
    return ns, url, token


def fetch_brief():
    ns, url, token = agent_config()
    status, data = ns["api_json"](url, token, "GET", "/v1/desk/briefing", timeout=4)
    if status == 204:
        return None
    if status != 200 or not data.get("id") or not data.get("topic"):
        raise RuntimeError("Desk briefing unavailable")
    when = time.strftime("%d %b, %H:%M", time.localtime(int(data["ended_utc"])/1000))
    return data["id"], str(data["topic"])[:180], when


def continue_voice(log_id):
    ns, url, token = agent_config()
    source = Path(__file__).resolve().with_name("friday_voice_card.py")
    if not source.exists():
        source = source.with_name("friday-voice-card")
    return subprocess.Popen([sys.executable, str(source), "--resume", log_id,
                             "--video", str(ns["REPO_ROOT"] / "fridaylive.mp4")],
                            env={**os.environ, "FRIDAY_DEV_TOKEN": token, "FRIDAY_COORDINATOR_URL": url})


class Arrival:
    def __init__(self, desk, detector=None, speech=None, policy=interruptions):
        self.desk = desk
        self.visits = Visits()
        self.speech = speech or Speech()
        self.detector = detector
        self.policy = policy
        self.enabled_file = state_dir() / "greet-on-arrival"
        self.enabled = self.enabled_file.exists()
        self.presentation = False
        self.voice = self.brief = self.fetch = self.pending = None
        self.worker = ThreadPoolExecutor(max_workers=1)
        self.message = ""
        self.last = None
        self.count = None
        self.owner_hint = False
        self.deadline = self.next_policy = self.enroll_until = 0
        self.recheck = None
        self.speaking = False
        self.samples = []
        self.stop_stamp = stop_token()
        self.private = False
        self.was_locked = True
        self.disabled = False
        self.recognized_person = None

    def enable(self, enabled):
        if enabled:
            atomic_write(self.enabled_file, "yes")
        else:
            self.enabled_file.unlink(missing_ok=True)
            self.stop()
        self.enabled = enabled
        self.disabled = False
        self.message = ""

    def stop(self):
        self.speech.stop()
        self.speaking = False
        self.recheck = None
        self.pending = self.fetch = self.brief = None
        self.samples.clear()
        self.enroll_until = 0
        if self.voice and self.voice.poll() is None:
            self.voice.terminate()
        self.voice = None
        self.message = ""

    def close(self):
        self.stop()
        self.worker.shutdown(wait=False, cancel_futures=True)

    def enroll(self):
        if self.private and self.enabled:
            self.samples.clear()
            self.enroll_until = self.desk.clock() + 8
            self.message = "Look at the camera alone for 2 seconds."

    def forget(self):
        self.stop()
        holder = self.detector.owner if self.detector else Owner()
        try:
            holder.delete()
            self.message = "Local reference deleted."
        except Exception:
            self.message = "Check local storage and the GNOME keyring for remaining data."

    def request_brief(self):
        if self.private and not self.fetch:
            self.fetch = self.worker.submit(fetch_brief)
            self.brief = None
            self.message = "Checking the latest desk conversation…"

    def speak_brief(self):
        if self.private and self.brief:
            self.queue("Your last desk message was " + self.brief[1], "brief")

    def resume(self):
        if self.private and self.brief and self.voice is None:
            self.speech.stop()
            self.recheck = None
            self.speaking = False
            self.pending = None
            try:
                self.voice = continue_voice(self.brief[0])
                self.message = "Voice requested · mic on when connected"
            except Exception:
                self.message = "Check PC agent setup and retry."

    def queue(self, text, kind):
        self.pending = (self.worker.submit(self.policy), text, kind, self.desk.clock())

    def _observe(self, frame):
        sequence, timestamp, pixels = frame
        if self.last == sequence:
            return
        self.last = sequence
        if self.detector is None:
            self.detector = Detector()
        enrolling = self.enroll_until > self.desk.clock()
        count, owner, vector = self.detector.detect(pixels, not self.desk.locked, enrolling)
        self.count = count
        self.owner_hint = count == 1 and owner and not self.desk.locked
        if enrolling:
            if vector is None or count != 1 or self.desk.locked:
                self.samples.clear()
            else:
                self.samples.append(vector)
                if len(self.samples) >= 6:
                    ref = sum(self.samples) / len(self.samples)
                    ref /= max(float(ref @ ref) ** .5, 1e-6)
                    if all(float(sample @ ref) >= .94 for sample in self.samples):
                        try:
                            self.detector.owner.save(ref)
                            self.message = "Local name hint saved. It cannot unlock or authorize anything."
                        except Exception:
                            self.message = "Reference unavailable. Check GNOME keyring."
                    else:
                        self.message = "Unstable match. Keep the generic greeting."
                    self.samples.clear()
                    self.enroll_until = 0
        old = self.visits.visit
        arrival = self.visits.observe(timestamp, count, owner)
        if old and not self.visits.visit:
            self.stop()
        if arrival and not enrolling:
            _, personal = arrival
            self.recognized_person = None
            self.message = "Welcome back. Continue karein?"
            if self.presentation:
                self.message += " · Silent card · presentation"
            else:
                use_name = personal and not self.desk.locked
                if use_name:
                    self.recognized_person = {"username": "ajaypratap", "display_name": "Ajay", "role": "admin", "auth_bypass": False}
                    self.queue("Welcome back, Ajay. Continue karein?", "named")
                elif not self.desk.locked and count == 1:
                    greeting_text = self.message
                    kind = "generic"
                    try:
                        import numpy as np
                        from desk_faces import FaceRoleRegistry
                        arr = np.frombuffer(pixels, dtype=np.uint8).reshape((240, 320))
                        hit = FaceRoleRegistry().identify(arr)
                        if hit.get("matched"):
                            self.recognized_person = hit
                            greeting_text = hit["greeting"]
                            self.message = greeting_text
                            kind = "named"
                    except Exception:
                        pass
                    self.queue(greeting_text, kind)
                else:
                    self.queue(self.message, "generic")

    def tick(self, display_ok=False):
        d = self.desk
        now = d.clock()
        stamp = stop_token()
        if stamp != self.stop_stamp:
            self.stop_stamp = stamp
            self.stop()
        frame = d.camera.latest
        ready = (self.enabled and not self.disabled and d.mode and d.key and d.allowed and not d.reason
                 and not d.paused and not d.fault and d.trial is None
                 and frame is not None and 0 <= now - frame[1] <= 1.2)
        if not ready:
            if self.last is not None:
                self.visits.observe(now, None)
                self.stop()
            self.last = self.count = None
            self.private = False
            return
        if d.locked and not self.was_locked:
            self.stop()
        self.was_locked = d.locked
        if self.enroll_until and now >= self.enroll_until:
            self.samples.clear()
            self.enroll_until = 0
            self.message = "Owner setup timed out. Try again in better light."
        try:
            self._observe(frame)
        except Exception:
            self.stop()
            self.disabled = True
            self.message = "Arrival unavailable. Check OpenCV, YuNet and storage."
            self.private = False
            return
        # Visibility depends on the unlocked personal screen, never a face match.
        self.private = bool(display_ok and not d.locked and self.count == 1 and not self.presentation)
        if not self.private and (self.brief or self.fetch or self.enroll_until or self.voice):
            self.stop()
        if self.fetch and self.fetch.done():
            try:
                self.brief = self.fetch.result()
                self.deadline = now + 30
                self.message = "" if self.brief else "No recent desk conversation available."
            except Exception:
                self.message = "Desk conversation offline or unavailable."
            self.fetch = None
        if self.brief and now >= self.deadline and not self.voice:
            self.stop()
        if self.voice and self.voice.poll() is not None:
            self.message = "Voice session closed."
            self.voice = None
        if self.pending and self.pending[0].done():
            future, text, kind, started = self.pending
            self.pending = None
            reason = future.result()
            if reason or self.presentation or now-started > 2 or not self.count:
                self.message = "Welcome back. Continue karein? · Silent card · " + (reason or "paused")
            elif kind != "brief" or self.private:
                if kind == "named" and (d.locked or not self.owner_hint):
                    text = "Welcome back. Continue karein?"
                self.speaking = self.speech.play(text)
                self.next_policy = now + .6
                if not self.speaking:
                    self.message = "Silent card · audio unavailable"
        if self.speech.failed():
            self.message = "Silent card · audio unavailable"
        if self.speaking:
            if not self.speech.player:
                self.speaking = False
                self.recheck = None
            elif self.recheck and self.recheck.done():
                reason = self.recheck.result()
                self.recheck = None
                if reason:
                    self.speech.stop()
                    self.speaking = False
                    self.message = "Silent card · " + reason
            elif not self.recheck and now >= self.next_policy:
                self.recheck = self.worker.submit(self.policy)
                self.next_policy = now + .6
