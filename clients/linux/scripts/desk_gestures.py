"""D04. Coordinates and events belong exclusively to FRIDAY's practice board."""
from dataclasses import dataclass
from math import dist, isfinite, exp

STALE = .250
PINCH_CLOSE = .38
PINCH_OPEN = .55
DRAG_HOLD = .25
CLICK_COOLDOWN = .15
REACH = ((.12, .16), (.88, .16), (.88, .84), (.12, .84), (.5, .5))


def clamp(x):
    return min(1., max(0., x))


@dataclass(frozen=True)
class Hand:
    side: str
    tip: tuple
    wrist: tuple
    pinch: float
    palm: bool = False
    two: bool = False
    palm_y: float | None = None


def decode(record, *, swap=False):
    """MediaPipe input has already been mirrored. Measure distances in pixel aspect."""
    side, score, points = record
    if (side not in ("Left", "Right") or not .50 <= score <= 1 or len(points) != 21
            or any(len(p) != 2 or not all(isfinite(v) for v in p) for p in points)):
        return None
    # The preview is mirrored independently. Only translate the anatomical label.
    if swap:
        side = "Right" if side=="Left" else "Left"
    p = [(x, .75*y) for x, y in points]
    # A turned palm looks narrow. Use its length as a second scale reference.
    width = max(dist(p[5],p[17]), .65*dist(p[0],p[9]))
    if width < .032 or not all(-.08 <= v <= 1.08 for i in (0,4,8) for v in points[i]):
        return None
    extended = [dist(p[0],p[i]) > 1.12*dist(p[0],p[i-2]) and
                (p[i][1] < p[i-2][1] or dist(p[0],p[i]) > 1.28*dist(p[0],p[i-2]))
                for i in (8,12,16,20)]
    pinch = dist(p[4],p[8])/width
    palm = all(extended) and pinch > .85 and dist(p[4],p[5]) > .65*width
    two = extended[0] and extended[1] and not any(extended[2:]) and pinch > PINCH_OPEN
    return Hand(side,tuple(map(clamp,points[8])),tuple(points[0]),pinch,palm,two,
                (points[0][1]+points[9][1])*.5)


def smooth(previous, point, dt):
    if previous is None:
        return point
    delta = dist(previous,point)
    if delta < .003:
        return previous
    alpha = 1-exp(-dt*(10+min(70,delta*820)))
    return tuple(a+(b-a)*alpha for a,b in zip(previous,point))


class Reach:
    """Piecewise linear mapping around the user's neutral point, per hand and screen."""
    def __init__(self, samples):
        a,b,c,d,mid = samples
        self.axes = (((a[0]+d[0])/2, mid[0], (b[0]+c[0])/2),
                     ((a[1]+b[1])/2, mid[1], (d[1]+c[1])/2))
        for lo, center, hi in self.axes:
            if not 0 <= lo < center-.06 < center+.06 < hi <= 1:
                raise ValueError("Reach too small or reversed. Repeat the five points.")
        if min(b[0]-a[0], c[0]-d[0], d[1]-a[1], c[1]-b[1]) < .12:
            raise ValueError("Corners out of order. Try again.")

    def map(self, point):
        result = []
        for x, (lo, mid, hi), edge in zip(point, self.axes, REACH[0]):
            result.append(clamp(.5 + (x-mid)*(.5-edge)/(hi-mid if x > mid else mid-lo)))
        return tuple(result)


class Pointer:
    def __init__(self, revision, side="Right", viewer=False):
        self.revision, self.side, self.viewer = revision, side, viewer
        self.pause_delay = .7
        self.reach = None
        self.zoom = 1.
        self.yaw = 0.
        self.last_click = -float("inf")
        self.cancel("Passive")

    def cancel(self, reason):
        self.armed = self.ready = False
        self.other_tip = None
        self.last = self.raw = self.point = self.wrist = None
        self.state = reason
        self.reset_pose()

    def reset_pose(self):
        self.down = self.opened = self.sweep = self.span = self.partner = None
        self.dragging = self.switched = False
        self.scroll_y = None

    def missing_sample(self, now):
        """Hold only the drawing through a short gap. Never finish an interrupted action."""
        if self.last is None or now-self.last >= STALE:
            self.cancel("Tracking lost")
            return
        self.reset_pose()
        self.ready = False
        self.state = "Reacquiring"

    def two_fingers(self, hand, stamp):
        self.ready = False
        y = hand.palm_y if hand.palm_y is not None else hand.tip[1]
        if self.switched:
            return
        if self.scroll_y is not None:
            dy = y-self.scroll_y
            if abs(dy) >= .004:
                self.scroll_y = y
                return "scroll",max(-.14,min(.14,dy*1.85))
            return
        self.state = "Two fingers"
        if self.sweep is None or stamp-self.sweep[0] > .7:
            self.sweep = stamp, hand.tip[0], y
        dx,dy = hand.tip[0]-self.sweep[1], y-self.sweep[2]
        if abs(dy) > .025 and abs(dy) > 1.25*abs(dx):
            self.scroll_y = y
            self.state = "Scroll"
            return "scroll",max(-.14,min(.14,dy*1.85))
        if abs(dx) >= .16 and abs(dx) > 1.6*abs(dy):
            self.switched = True
            self.state = "Screen switch"
            return "switch",1 if dx>0 else -1

    def expire(self, now, revision):
        if revision != self.revision or (self.last is not None and now-self.last >= STALE):
            self.cancel("Layout changed" if revision != self.revision else "Tracking lost")
            return True
        return False

    def toggle(self, now, revision):
        if self.armed:
            self.cancel("Paused")
        elif not self.expire(now, revision) and self.point is not None:
            self.reset_pose()
            self.armed, self.ready = True, False
            self.state = "Release to begin"
        else:
            self.state = "Show selected hand"

    def feed(self, hands, stamp, now, revision):
        # Reject late results even if they arrived after a new arm request.
        if self.expire(now, revision) or not 0 <= now-stamp < STALE:
            self.cancel("Tracking lost")
            return
        if self.last is not None and stamp <= self.last:
            return
        own = [h for h in hands if h.side == self.side]
        if len(own) != 1 or (self.wrist and dist(own[0].wrist, self.wrist) > .20):
            self.cancel("Tracking lost")
            return
        h = own[0]
        dt = stamp-self.last if self.last is not None else 0
        self.wrist, self.last = h.wrist, stamp
        self.raw = self.reach.map(h.tip) if self.reach else h.tip
        previous = self.point
        self.point = smooth(previous,self.raw,dt)
        if self.viewer:
            others = [x for x in hands if x.side != self.side]
            self.other_tip = smooth(self.other_tip,others[0].tip,dt) if len(others)==1 else None
        if not self.armed:
            if self.state != "Paused":
                self.state = "Passive"
            return
        if h.palm:
            if self.opened is None:
                self.reset_pose()
                self.opened = stamp
                self.ready = False
            self.state = "Hold to pause"
            if stamp-self.opened >= self.pause_delay:
                self.cancel("Paused")
            return
        self.opened = None
        if self.viewer:
            if len(others) != 1 or (self.partner and dist(others[0].wrist, self.partner) > .20):
                self.cancel("Show both hands")
                return
            other = others[0]
            self.partner = other.wrist
            # Small dead zones suppress tremor without shifting the control centre.
            span = max(.08, dist(h.tip,other.tip))
            mid = (h.tip[0]+other.tip[0])/2
            if self.span is None:
                self.span = span, self.zoom, mid, self.yaw
            yaw = self.span[3]+(mid-self.span[2])*4.8
            zoom = min(2.4, max(.5, self.span[1]*span/self.span[0]))
            if abs(yaw-self.yaw) >= .018:
                self.yaw = yaw
            if abs(zoom-self.zoom) >= .015:
                self.zoom = zoom
            self.state = "Zoom / rotate"
            return
        # A pinch release often looks like a V. Finish the pinch before changing modes.
        if self.down:
            start,origin = self.down
            if h.pinch >= PINCH_OPEN:
                dragged = self.dragging
                self.reset_pose()
                self.ready = True
                if dragged:
                    self.state = "Dropped"
                    return "drop",self.point
                if stamp-self.last_click >= CLICK_COOLDOWN:
                    self.last_click = stamp
                    self.state = "Click"
                    return "select",origin
                self.state = "Move"
                return
            if stamp-start >= DRAG_HOLD and dist(origin,self.point) > .024:
                self.dragging = True
            self.state = "Drag" if self.dragging else "Pinch"
            return
        if h.two:
            return self.two_fingers(h,stamp)
        self.sweep,self.switched,self.scroll_y = None,False,None
        if h.pinch >= PINCH_OPEN:
            self.ready = True
            self.state = "Move"
        elif self.ready and h.pinch <= PINCH_CLOSE:
            # Use the pre-pinch point, before the index curls towards the thumb.
            self.down = stamp,previous if previous is not None else self.point
            self.state = "Pinch"
        elif not self.ready:
            self.state = "Separate fingers first"


class Practice:
    """40 logical pixel targets. Gesture and keyboard results are never mixed."""
    def __init__(self, count):
        self.count = max(1,count)
        self.attempts = self.hits = self.keys = self.key_hits = 0
        self.feedback = ""
        self.offset = 0.
        self.token = None
        self.keyboard = (.5,.5)

    @property
    def destination(self):
        return self.attempts % self.count

    @property
    def target(self):
        x,y = self.position(self.attempts)
        return x,y+self.offset

    def scroll(self, amount):
        self.offset = max(-.09,min(.09,self.offset+amount))
        self.feedback = "Scroll up" if amount < 0 else "Scroll down"

    @staticmethod
    def position(i):
        return (.15 + .70*((i*7+3)%13)/12, .25 + .5*((i*3+2)%11)/10)

    def select(self, screen, point, size, keyboard=False):
        i = self.keys if keyboard else self.attempts
        if i >= 50 or min(size) < 1:
            return
        delta = [(a-b)*length for a,b,length in zip(self.position(i) if keyboard else self.target,point,size)]
        hit = screen == i % self.count and dist(delta,(0,0)) <= 20
        self.feedback = ("Keyboard · " if keyboard else "") + ("Hit" if hit else "Miss")
        if keyboard:
            self.keys += 1
            self.key_hits += int(hit)
        else:
            self.attempts += 1
            self.hits += int(hit)


class OsPointerBridge:
    """Optional D05 XDG RemoteDesktop pointer/click/scroll bridge for Wayland."""

    BTN_LEFT = 0x110

    def __init__(self, portal_factory=None):
        self._portal_factory = portal_factory
        self.portal = None
        self.granted = {}
        self.held = False
        self.scroll_acc = 0.0
        self.active = False

    def open(self, screens, check_fn):
        self.close()
        if not screens:
            raise ValueError("Displays are not ready yet.")
        if self._portal_factory is not None:
            portal = self._portal_factory(check_fn)
        else:
            import dbus
            from desk_portal import Portal
            portal = Portal(dbus.SessionBus(), check_fn)
        granted = portal.open(screens)
        self.portal = portal
        self.granted = granted
        self.held = False
        self.scroll_acc = 0.0
        self.active = True
        return granted

    def move(self, connector, point):
        if not self.active or self.portal is None:
            return
        screen = self.granted.get(connector)
        if not screen and self.granted:
            screen = next(iter(self.granted.values()))
        if not screen or not point:
            return
        x = clamp(point[0]) * max(1, int(screen["logical_w"]) - 1)
        y = clamp(point[1]) * max(1, int(screen["logical_h"]) - 1)
        self.portal.move(screen["stream_path"], x, y)

    def click(self):
        if not self.active or self.portal is None:
            return
        self.set_drag(False)
        self.portal.send("button", self.BTN_LEFT, True)
        self.held = True
        try:
            self.portal.send("button", self.BTN_LEFT, False)
        finally:
            self.held = False

    def set_drag(self, down):
        if not self.active or self.portal is None:
            if not down:
                self.held = False
            return
        want = bool(down)
        if want == self.held:
            return
        if want:
            self.portal.send("button", self.BTN_LEFT, True)
            self.held = True
        else:
            try:
                self.portal.send("button", self.BTN_LEFT, False)
            finally:
                self.held = False

    def scroll(self, dy):
        if not self.active or self.portal is None:
            return
        self.scroll_acc += float(dy)
        while abs(self.scroll_acc) >= 0.025:
            step = 1 if self.scroll_acc > 0 else -1
            self.portal.scroll(step)
            self.scroll_acc -= 0.025 * step

    def close(self):
        portal = self.portal
        self.active = False
        self.portal = None
        if portal is not None:
            if self.held:
                try:
                    portal.send("button", self.BTN_LEFT, False)
                except Exception:
                    pass
            self.held = False
            try:
                portal.close()
            except Exception:
                pass
