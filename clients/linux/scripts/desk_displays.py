"""Read-only screen geometry, per-layout FRIDAY roles and revocable point mapping."""
import hashlib
import json
import math
from pathlib import Path


def rect(screen):
    return screen["lx"], screen["ly"], screen["logical_w"], screen["logical_h"]


def reconcile(screens, monitors):
    """Prefer actual GDK logical edges over fractional scale rounding estimates.

    Only accept matching GNOME and GDK snapshots. A mirror may have one GDK
    representative or several connectors covering precisely the same rectangle.
    """
    if not screens or not monitors:
        return []
    seen = set()
    result = []
    for original in screens:
        s = original.copy()
        outputs = sorted(s["outputs"])
        if not outputs or seen.intersection(outputs) or len(outputs) != len(set(outputs)):
            return []
        seen.update(outputs)
        boxes = {monitors[k] for k in outputs if k in monitors}
        if len(boxes) != 1:
            return []
        x, y, w, h = boxes.pop()
        if ((x, y) != (s["lx"], s["ly"]) or min(w, h) < 1
                or abs(s["logical_w"]-w) > 1 or abs(s["logical_h"]-h) > 1):
            return []
        s.update(logical_w=w, logical_h=h, outputs=outputs)
        if any(overlap(rect(s), rect(other)) for other in result):
            return []
        result.append(s)
    if set(monitors) - seen or sum(bool(s["primary"]) for s in result) != 1:
        return []
    return sorted(result, key=lambda s: (s["lx"], s["ly"]))


def overlap(a, b):
    x, y, w, h = a
    u, v, p, q = b
    return max(0, min(x+w, u+p)-max(x, u)) * max(0, min(y+h, v+q)-max(y, v))


def containing_window(box, screens):
    """Unknown or tied window positions must never pick a connector arbitrarily."""
    scores = [(overlap(box, rect(s)), s["connector"]) for s in screens]
    best = max((area for area, _ in scores), default=0)
    hits = [key for area, key in scores if area == best and area > 0]
    return hits[0] if len(hits) == 1 else ""


def clamp_point(screens, x, y):
    """Project a desktop point onto the closest visible pixel, including gaps."""
    if not screens or not all(map(math.isfinite, (x, y))):
        raise ValueError("No valid screen point")
    def nearest(screen):
        left, top, width, height = rect(screen)
        return (max(left, min(left+width-1, round(x))),
                max(top, min(top+height-1, round(y))))
    return min(map(nearest, screens), key=lambda p: (p[0]-x)**2 + (p[1]-y)**2)


def mapped_point(screen, u, v, frame_size=None):
    """Global logical pixel and local upright capture pixel from normalized UV.

    Capture coordinates use actual frame dimensions when supplied. They never
    include desktop offsets. Display transforms are already applied to both sizes.
    """
    def pixel(value, size):
        if size < 1 or not math.isfinite(value):
            raise ValueError("Invalid coordinate or bounds")
        return min(size-1, max(0, math.floor(max(0, min(1, value))*size)))
    x, y, w, h = rect(screen)
    cw, ch = frame_size or (screen["phys_w"], screen["phys_h"])
    return (x+pixel(u,w), y+pixel(v,h)), (pixel(u,cw), pixel(v,ch))


def layout_key(screens):
    data = [(s["outputs"], rect(s), s["scale"], s["transform"], s["primary"],
             s["phys_w"], s["phys_h"], s.get("builtin")) for s in screens]
    return hashlib.sha256(json.dumps(data, sort_keys=True).encode()).hexdigest()


def resolve(screens, target):
    if not screens:
        raise ValueError("Wait for a stable display layout.")
    if target in ("left", "right"):
        centers = [s["lx"] + s["logical_w"]/2 for s in screens]
        edge = (min if target == "left" else max)(centers)
        matches = [s for s, center in zip(screens, centers) if center == edge]
    elif target == "primary":
        matches = [s for s in screens if s["primary"]]
    elif target in ("laptop", "external"):
        matches = [s for s in screens if s.get("builtin") is (target == "laptop")]
    else:
        matches = [s for s in screens if target in s["outputs"]]
    if len(matches) != 1:
        raise ValueError("Target unavailable or ambiguous. Pick a numbered screen.")
    return matches[0]["connector"]


def default_roles(screens):
    primary = resolve(screens, "primary")
    internal = [s["connector"] for s in screens if s.get("builtin")]
    controls = internal[0] if len(internal) == 1 else primary
    preview = next((s["connector"] for s in screens if s["connector"] != controls), controls)
    return {"preview": preview, "controls": controls}


class Layout:
    """Immediately revoke the old map. Publish only two matching settled probes."""
    settle = .24

    def __init__(self, file, write):
        self.file = Path(file)
        self.write = write
        self.revision = 0
        self.screens = []
        self.roles = {}
        self.drag = None
        self.signature = self.pending = None
        try:
            self.prefs = json.loads(self.file.read_text())
            if not isinstance(self.prefs, dict):
                self.prefs = {}
        except (ValueError, OSError):
            self.prefs = {}

    def invalidate(self):
        self.revision += 1
        self.screens = []
        self.roles = {}
        self.signature = self.pending = self.drag = None

    def sample(self, serial, screens, now):
        """Returns True on publication or invalidation."""
        if not screens:
            changed = bool(self.screens)
            if changed or self.pending:
                self.invalidate()
            return changed
        key = layout_key(screens)
        signature = (serial, key)
        if signature == self.signature:
            return False
        if self.pending is None or signature != self.pending[0]:
            changed = bool(self.screens)
            self.invalidate()
            self.pending = signature, now
            return changed
        if now - self.pending[1] < self.settle:
            return False
        self.signature = signature
        self.pending = None
        self.screens = screens
        self.roles = default_roles(screens)
        saved = self.prefs.get(key)
        if isinstance(saved, dict) and set(saved) == set(self.roles):
            try:
                self.roles = {role: resolve(screens, value) for role, value in saved.items()}
            except (TypeError, ValueError):
                pass
        return True

    def assign(self, preview, controls, revision, persist=True):
        if not self.screens or revision != self.revision:
            raise ValueError("Layout changed. Select again.")
        roles = {"preview": resolve(self.screens, preview),
                 "controls": resolve(self.screens, controls)}
        if persist:
            updates = {**self.prefs, self.signature[1]: roles}
            self.write(self.file, json.dumps(updates, sort_keys=True))
            self.prefs = updates
        self.roles = roles
        self.revision += 1
        self.drag = None

    def personal(self, connector):
        return any(s["primary"] and s.get("builtin") and s["outputs"] == [connector]
                   and s["connector"] == self.roles["controls"] for s in self.screens)

    def start_drag(self, target):
        self.drag = self.revision, resolve(self.screens, target)

    def drag_point(self, revision, u, v, release=False):
        if not self.drag or self.drag[0] != revision or revision != self.revision:
            return None
        target = self.drag[1]
        if release:
            self.drag = None
        screen = next(s for s in self.screens if s["connector"] == target)
        return mapped_point(screen, u, v)
