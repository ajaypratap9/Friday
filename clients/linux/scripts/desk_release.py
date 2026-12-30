#!/usr/bin/env python3
"""Release measurements. Only counters, elapsed times and anonymous layout data leave the probe."""
import argparse
import json
import math
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import time
from collections import defaultdict

from desk_probe import probe

ROOT = Path(__file__).resolve().parents[3]
VOICE = re.compile(r"(?:^|\s)(claim_ms|mic_first_ms|upgrade_ms|ready_ms|first_upload_ms|reply_audio_ms|upload_drops)=(\d{1,9})$")
SCENARIOS = ("locked_arrival", "hotplug_drag", "suspend_resume", "offline_stop",
             "camera_denied", "live_phone_audio", "idle_24h", "pilot_7d")


def summary(values):
    ordered = sorted(values)
    return {"n": len(ordered), **{
        f"p{p}": ordered[math.ceil(len(ordered) * p / 100) - 1] if ordered else None
        for p in (50, 95)
    }}


def voice_log(lines):
    samples = defaultdict(list)
    for line in lines:
        # Reject unknown metrics. Never persist free text, audio, usernames or call IDs.
        match = VOICE.search(line.strip())
        if match and ("FridayVoice" in line or line.startswith(match[1] + "=")):
            samples[match[1]].append(int(match[2]))
    return {name: summary(values) for name, values in samples.items()}


def identity():
    def git(*args):
        result = subprocess.run(["git", *args], cwd=ROOT, stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, text=True, timeout=10)
        return result.stdout.strip() if result.returncode == 0 else None

    return dict(revision=git("rev-parse", "HEAD"), dirty=bool(git("status", "--porcelain")),
                kernel=platform.release(), arch=platform.machine(), python=platform.python_version())


def inventory():
    data = probe()
    return {
        "baseline": data["baseline"],
        "layout": None if data["logical"] is None else [
            {"size": [s["logical_w"], s["logical_h"]], "scale": s["scale"],
             "primary": s["primary"], "outputs": len(s["outputs"])} for s in data["logical"]],
        "cameras_visible": len(data["cameras"] or []),
        "camera_disabled": data["camera_disabled"],
        "session": data["session"] if data["session"] in ("wayland", "x11") else None,
    }


def battery_watts(root=Path("/sys/class/power_supply")):
    # Battery discharge is not a measure of AC wall power.
    readings = []
    for item in root.glob("BAT*"):
        try:
            if (item / "status").read_text().strip() == "Discharging":
                readings.append(int((item / "power_now").read_text()) / 1_000_000)
        except (OSError, ValueError):
            return None
    return round(sum(readings), 3) if readings else None


def proc_counters(pid):
    # /proc/pid/stat comm can contain spaces and parentheses.
    fields = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()
    if fields[0] == "Z":
        raise ProcessLookupError
    return (int(fields[19]), (int(fields[11]) + int(fields[12])) / os.sysconf("SC_CLK_TCK"),
            int(fields[21]) * os.sysconf("SC_PAGE_SIZE") // 1024)


def watch(pid, seconds, interval):
    birth, cpu, _ = proc_counters(pid)
    start = prior = time.monotonic()
    rss, usage, watts, gaps = [], [], [], 0
    outcome = "window_observed"
    try:
        while time.monotonic() - start < seconds:
            time.sleep(max(0, min(interval, seconds - (time.monotonic() - start))))
            new_birth, new_cpu, mem = proc_counters(pid)
            now = time.monotonic()
            if birth != new_birth:
                outcome = "pid_replaced"
                break
            if now - prior > 2 * interval:
                gaps += 1
            usage.append(round((new_cpu - cpu) * 100 / max(.001, now - prior), 2))
            rss.append(mem)
            power = battery_watts()
            if power is not None:
                watts.append(power)
            prior, cpu = now, new_cpu
    except (OSError, KeyboardInterrupt):
        outcome = "interrupted_or_process_gone"
    return dict(outcome=outcome, elapsed_s=round(time.monotonic() - start, 3),
                gaps=gaps, rss_kib=summary(rss), cpu_percent_one_core=summary(usage),
                battery_discharge_w=summary(watts), peak_rss_kib=max(rss, default=None))


def check_linux():
    result = subprocess.run([sys.executable, "-m", "unittest", "discover", "-s", "clients/linux/tests"],
                            cwd=ROOT, capture_output=True, text=True, timeout=240)
    count = re.search(r"Ran (\d+) tests?", result.stderr)
    if result.returncode:
        print(result.stderr, file=sys.stderr)
    return {"tests": int(count[1]) if count else 0,
            "passed": result.returncode == 0 and count is not None and int(count[1]) > 0}


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--voice-log", action="store_true", help="aggregate Android FridayVoice logcat from stdin")
    ap.add_argument("--check", action="store_true", help="run the Linux regression suite")
    ap.add_argument("--pid", type=int, help="sample the running desk process")
    ap.add_argument("--mode", choices=("idle", "presence", "gestures", "rendering"), default="idle")
    ap.add_argument("--seconds", type=int, default=30)
    ap.add_argument("--interval", type=int, default=5)
    args = ap.parse_args()
    if args.voice_log:
        timings = voice_log(sys.stdin)
        print(json.dumps(timings, indent=2))
        return 0 if timings else 2
    if not 1 <= args.seconds <= 604800 or not 1 <= args.interval <= 300:
        ap.error("Use 1–604800 seconds and a 1–300 second interval.")
    report = dict(environment=identity(), passive=inventory(),
                  hardware={name: "unverified" for name in SCENARIOS})
    success = True
    if args.check:
        report["linux"] = check_linux()
        success = report["linux"]["passed"]
    if args.pid is not None:
        try:
            observations = watch(args.pid, args.seconds, args.interval)
        except OSError:
            ap.error("Cannot sample this desk process.")
        report["process"] = dict(mode=args.mode, **observations)
        success = success and observations["outcome"] == "window_observed" and not observations["gaps"]
    print(json.dumps(report, indent=2))
    return 0 if success else 1


if __name__ == "__main__":
    sys.exit(main())
