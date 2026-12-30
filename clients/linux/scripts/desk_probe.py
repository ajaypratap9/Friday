#!/usr/bin/env python3
"""Read-only D00 inventory. No camera, screen, microphone or input sessions."""
import argparse
import json
import os
from pathlib import Path
import re
import resource
import subprocess
import time
from typing import Callable


def read(path: Path) -> str | None:
    try:
        return path.read_text().strip() or None
    except OSError:
        return None


def query(*args: str) -> str | None:
    try:
        p = subprocess.run(args, capture_output=True, text=True, timeout=2, check=False,
                           env={**os.environ, "LC_ALL": "C"})
        if p.returncode or "dconf-CRITICAL" in p.stderr:
            return None
        return p.stdout.strip() or None
    except (OSError, subprocess.TimeoutExpired):
        return None


def parse_layout(state: tuple) -> list[dict]:
    """Unpack Mutter's physical modes and mirror groups. Never export EDID IDs."""
    _, physical, logical, _ = state
    modes = {str(spec[0]): (int(m[1]), int(m[2]))
             for spec, options, _ in physical for m in options if m[6].get("is-current")}
    builtin = {str(spec[0]): bool(props.get("is-builtin", False))
               for spec, _, props in physical}
    result = []
    for x, y, scale, transform, primary, specs, _ in logical:
        connectors = [str(spec[0]) for spec in specs]
        if not connectors or scale <= 0 or any(k not in modes for k in connectors):
            raise ValueError("Incomplete display state")
        w, h = modes[connectors[0]]
        if min(w, h) <= 0 or int(transform) not in range(8):
            raise ValueError("Invalid monitor mode")
        if int(transform) % 2:
            w, h = h, w
        result.append(dict(builtin=any(builtin[k] for k in connectors),
                           connector=connectors[0], outputs=connectors, lx=int(x), ly=int(y),
                           scale=float(scale), primary=bool(primary), transform=int(transform),
                           phys_w=w, phys_h=h, logical_w=round(w / scale), logical_h=round(h / scale)))
    return result


def display_state() -> tuple[int, list[dict]] | None:
    try:
        from gi.repository import Gio, GLib
    except ImportError:
        return None
    try:
        bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
        name = "org.gnome.Mutter.DisplayConfig"
        reply = bus.call_sync(name, "/" + name.replace(".", "/"), name, "GetCurrentState",
                              None, None, Gio.DBusCallFlags.NO_AUTO_START, 1500, None)
        state = reply.unpack()
        return int(state[0]), parse_layout(state)
    except (GLib.Error, ValueError, TypeError, IndexError, KeyError):
        return None


def logical_screens() -> list[dict] | None:
    state = display_state()
    return state[1] if state else None


def physical_outputs(root: Path) -> list[dict] | None:
    files = sorted((root / "drm").glob("card*-*/status"))
    if not files:
        return None
    return [{"output": f.parent.name.split("-", 1)[1], "connection": read(f),
             "enabled": {"enabled": True, "disabled": False}.get(read(f.parent / "enabled"))}
            for f in files]


def cameras(root: Path, dev: Path) -> list[dict] | None:
    video = root / "video4linux"
    if not video.is_dir():
        return None
    groups = {}
    for node in sorted(video.glob("video[0-9]*")):
        # USB devices can expose several V4L interfaces and metadata nodes.
        parent = (node / "device").resolve()
        usb = next((p for p in parent.parents if (p / "idVendor").exists()), parent)
        cam = groups.setdefault(usb, {"name": read(node / "name"), "nodes": [], "candidate": None})
        path = dev / node.name
        access = "unknown" if not path.exists() else (
            "readable" if os.access(path, os.R_OK) else "denied")
        cam["nodes"].append({"node": path.name, "file_access": access})
        if read(node / "index") == "0" and cam["candidate"] is None:
            cam["candidate"] = path.name
    return list(groups.values())


def power_state(root: Path) -> dict:
    batteries, lines = [], []
    for supply in sorted((root / "power_supply").glob("*")):
        kind = read(supply / "type")
        if kind == "Battery":
            level = read(supply / "capacity")
            batteries.append(dict(percent=int(level) if level and level.isdigit() else None,
                                  state=read(supply / "status")))
        elif kind in ("Mains", "USB", "USB_C", "USB_PD"):
            lines.append(read(supply / "online"))
    return dict(ac=True if "1" in lines else False if lines and all(x == "0" for x in lines)
                else None, batteries=batteries)


def probe(root: Path = Path("/sys/class"), dev: Path = Path("/dev"),
          run: Callable = query, discover: Callable = logical_screens,
          clock: Callable = time.monotonic, pcm: Path = Path("/proc/asound/pcm")) -> dict:
    start = clock()
    cpu = time.process_time()
    outputs, displays, cams = physical_outputs(root), discover(), cameras(root, dev)
    power = power_state(root)
    hints = []
    if outputs is None:
        hints.append("Check the host DRM device inventory.")
    if displays is None:
        hints.append("Open diagnostics in your signed-in GNOME session to verify logical screens.")
    if not cams:
        hints.append("Check webcam visibility in the host session and the hardware privacy switch.")
    elif any(n["file_access"] != "readable" for c in cams for n in c["nodes"]):
        hints.append("Check device access and camera privacy settings locally. No access requested by this check.")
    sid = os.getenv("XDG_SESSION_ID") or "self"
    locked, idle = (run("loginctl", "show-session", sid, "-p", key, "--value")
                    for key in ("LockedHint", "IdleHint"))
    if locked not in ("yes", "no") or idle not in ("yes", "no"):
        listed = run("loginctl", "list-sessions", "--no-legend") or ""
        uid_str = str(os.getuid())
        resolved_sid = ""
        for line in listed.splitlines():
            parts = line.split()
            if len(parts) >= 6 and parts[1] == uid_str and parts[3] != "-" and parts[5] == "user":
                resolved_sid = parts[0]
                break
        if resolved_sid:
            locked, idle = (run("loginctl", "show-session", resolved_sid, "-p", key, "--value")
                            for key in ("LockedHint", "IdleHint"))
    if locked not in ("yes", "no"):
        gs = run("gdbus", "call", "--session", "--dest", "org.gnome.ScreenSaver",
                 "--object-path", "/org/gnome/ScreenSaver", "--method",
                 "org.gnome.ScreenSaver.GetActive") or ""
        if "true" in gs:
            locked = "yes"
        elif "false" in gs:
            locked = "no"
    if locked not in ("yes", "no") or idle not in ("yes", "no"):
        hints.append("Check logind in the local graphical session for idle and lock state.")

    def setting(schema, key):
        val = run("gsettings", "get", "org.gnome." + schema, key)
        return val.replace("uint32 ", "").strip("'") if val else None

    sleep = read(root.parent / "power/mem_sleep") or ""
    selected = re.search(r'\[([a-z0-9]+)\]', sleep)
    power["sleep_mode"] = selected[1] if selected else None
    power["idle_delay_s"] = setting("desktop.session", "idle-delay")
    power["lock_enabled"] = setting("desktop.screensaver", "lock-enabled")
    for source in ("ac", "battery"):
        for attr in ("type", "timeout"):
            key = f"sleep-inactive-{source}-{attr}"
            power[key] = setting("settings-daemon.plugins.power", key)
    camera_block = setting("desktop.privacy", "disable-camera")
    if camera_block == "true":
        hints.append("Camera disabled in GNOME Privacy. Keep it off or enable it during setup.")
    if camera_block is None or any(v is None for v in power.values()):
        hints.append("GNOME policy incomplete. Check Power and Privacy in the host session.")
    sound = read(pcm)
    audio = {}
    for key, endpoint, hw in [("microphone", "SOURCE", "capture"), ("speaker", "SINK", "playback")]:
        route = run("wpctl", "inspect", f"@DEFAULT_AUDIO_{endpoint}@")
        audio[key] = "default route" if route else (
            "hardware only" if sound and hw in sound else "unknown")
    if "default route" not in audio.values() or len(set(audio.values())) != 1:
        hints.append("Check PipeWire default input and output in Settings → Sound.")
    report = dict(physical=outputs, logical=displays, cameras=cams, capture_device=None,
                  compositor_access="available" if displays is not None else None,
                  camera_disabled=camera_block, power=power, audio=audio, hints=hints,
                  desktop=os.getenv("XDG_CURRENT_DESKTOP"), session=os.getenv("XDG_SESSION_TYPE"),
                  locked=locked if locked in ("yes","no") else None,
                  idle=idle if idle in ("yes","no") else None)
    report["baseline"] = dict(wall_ms=round((clock()-start)*1000, 2),
                              probe_cpu_ms=round((time.process_time()-cpu)*1000, 2),
                              peak_rss_kib=resource.getrusage(resource.RUSAGE_SELF).ru_maxrss,
                              camera_first_frame_ms=None)
    return report


def describe(d: dict) -> str:
    def show(v):
        return "unknown" if v is None else str(v)

    outputs, screens, cams = d["physical"], d["logical"], d["cameras"]
    connected = None if outputs is None or any(x["connection"] not in ("connected", "disconnected")
                                               for x in outputs) else sum(
        x["connection"] == "connected" for x in outputs)
    enabled = None if outputs is None or any(x["enabled"] is None for x in outputs) else sum(
        x["enabled"] for x in outputs)
    count = len(screens) if screens is not None else None
    lines = [f'{show(connected)} connected   /   {show(enabled)} enabled output{"s" if enabled != 1 else ""}   /   '
             f'{show(count)} logical screen{"s" if count != 1 else ""}',
             "This inventory does not capture audio, video or screenshots", "", "DISPLAYS",
             f'GNOME display configuration: {show(d["compositor_access"])}']
    if connected and enabled == 0:
        lines.append("Displays remain connected. If blanked, wake them normally and refresh.")
    for item in outputs or []:
        lines.append(f'{item["output"]}   {show(item["connection"])}   enabled: {show(item["enabled"])}')
    for i, s in enumerate(screens or [], 1):
        lines.append(f'{i}   {" + ".join(s["outputs"])}   {s["logical_w"]}×{s["logical_h"]} at '
                     f'({s["lx"]}, {s["ly"]})   {s["scale"]:.0%}' + ("   primary" if s["primary"] else ""))
    lines.extend(["", f'CAMERAS   {show(len(cams) if cams is not None else None)}'])
    for c in cams or []:
        lines.append(f'{show(c["name"])}   candidate: {show(c["candidate"])}')
        lines.extend(f'  {n["node"]}   {n["file_access"]}' for n in c["nodes"])
    lines.append(f'Camera disabled by policy: {show(d["camera_disabled"])}   ·   Streaming permission untested')
    lines.append("Camera selection and streaming are separate from this inventory.")
    p = d["power"]
    lines.extend(["", "SESSION", f'{show(d["desktop"])} / {show(d["session"])}   locked: {show(d["locked"])}   idle: {show(d["idle"])}',
                  f'Automatic lock enabled: {show(p["lock_enabled"])}',
                  f'Mic: {d["audio"]["microphone"]}   ·   Speaker: {d["audio"]["speaker"]}',
                  f'AC: {show(p["ac"])}   ·   Sleep: {show(p["sleep_mode"])}   ·   Idle delay (s): {show(p["idle_delay_s"])}'])
    for b in p["batteries"]:
        lines.append(f'Battery: {show(b["percent"])}%   {show(b["state"])}')
    for src in ("ac", "battery"):
        prefix = f"sleep-inactive-{src}-"
        lines.append(f'{src.upper()} idle action: {show(p[prefix+"type"])}   timeout (s): {show(p[prefix+"timeout"])}')
    if d["hints"]:
        lines.extend(["", "CHECKS"] + d["hints"])
    return "\n".join(lines)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true")
    result = probe()
    print(json.dumps(result, indent=2) if parser.parse_args().json else describe(result))
