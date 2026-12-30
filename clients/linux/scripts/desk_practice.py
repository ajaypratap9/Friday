"""Opt-in gesture laboratory. All event consumers draw inside FRIDAY."""
from collections import deque
from concurrent.futures import ThreadPoolExecutor
from math import ceil, dist
import time

import gi
gi.require_version("Gtk", "4.0")
from gi.repository import Gtk, Gdk, GLib
from desk_board import draw
from desk_lab import Studio
from desk_gestures import OsPointerBridge, Pointer, Practice, Reach, STALE, decode, clamp
from desk_hands import LocalHands, PREVIEW_SIZE, live_preview
from desk_safety import ActionFence, LocalStop


class Gestures:
    checking_led = False
    swap_labels = True
    waiting_arm = False
    user_armed = False
    PREVIEW_STALE = .65
    mouse_grace_until = 0.0
    os_bridge = None
    os_control = None
    pending_preview = None
    shown_at = None
    feedback_until = 0
    retry_at = None
    retries = 0

    def __init__(self, panel):
        self.panel = panel
        self.desk = panel.controller
        self.views = panel.screens
        self.layout = self.views.layout
        self.pool = ThreadPoolExecutor(max_workers=1)
        self.worker = self.future = self.timer = None
        self.full = {}
        self.reaches = {}
        self.keys = set()
        self.ages = deque(maxlen=180)
        self.results = deque(maxlen=30)
        self.drawn = None
        self.page = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=10)
        for edge in ("start","end","top","bottom"):
            getattr(self.page,"set_margin_"+edge)(14)
        self.info = Gtk.Label(xalign=0,wrap=True)
        status = Gtk.Box(spacing=8)
        self.page.append(status)
        self.start = self.views.button(status,"Start tracking",self.begin)
        self.start.add_css_class("suggested-action")
        self.confirm = self.views.button(status,"LED is on",self.confirm_camera)
        self.confirm.set_visible(False)
        status.append(self.info)
        row = Gtk.Box(spacing=8)
        self.page.append(row)
        self.selector = Gtk.DropDown.new_from_strings(["Right hand","Left hand"])
        row.append(self.selector)
        self.swap = Gtk.CheckButton(label="Swap L/R",active=self.swap_labels)
        self.swap.set_tooltip_text("Swap hand labels only. Keep pointer movement mirrored.")
        row.append(self.swap)
        self.viewer = Gtk.CheckButton(label="Two-hand model viewer")
        row.append(self.viewer)
        self.mirror = Gtk.CheckButton(label="Mirror preview",active=True)
        row.append(self.mirror)
        self.os_control = Gtk.CheckButton(label="Control OS mouse (Portal)")
        self.os_control.set_tooltip_text("Optional Wayland RemoteDesktop control. Moving your mouse or pressing Esc takes back control immediately.")
        self.os_control.connect("toggled", self.toggle_os_control)
        row.append(self.os_control)
        row.append(Gtk.Label(label="Palm pause · s"))
        self.delay = Gtk.SpinButton.new_with_range(.3,2,.1)
        self.delay.set_value(.7)
        row.append(self.delay)
        self.studio = Studio(self)
        self.page.append(self.studio.controls)
        center = Gtk.Box(spacing=10)
        self.page.append(center)
        self.canvas = Gtk.DrawingArea(content_height=360,content_width=420,hexpand=True,vexpand=True)
        center.append(self.canvas)
        self.image = Gtk.Picture(width_request=PREVIEW_SIZE[0],height_request=PREVIEW_SIZE[1],visible=False)
        self.image.set_valign(Gtk.Align.CENTER)
        center.append(self.image)
        self.canvas.set_draw_func(lambda a,c,w,h: self.paint(c,w,h,self.active,False))
        row = Gtk.Box(spacing=8)
        self.page.append(row)
        self.views.button(status,"Enable / pause · G",self.arm)
        self.views.button(row,"Calibrate · C",self.calibrate)
        self.views.button(row,"Next · N",lambda: self.switch(1))
        self.views.button(row,"All screens",self.show_all)
        self.views.button(row,"Reset",self.reset)
        self.views.button(row,"Camera Off",lambda: panel.control(self.desk.camera_off))
        self.page.append(Gtk.Label(xalign=0,wrap=True,label=(
            "Local practice only. Point, then pinch and release. Hold 250 ms and move to drag. "
            "Move two fingers vertically to scroll or sideways to switch screens. Hold an open palm to pause. "
            "Press C to start, then C at each of five markers. Arrow keys and Enter practise without a camera. "
            "Esc closes the boards. Ctrl+Shift+K turns the camera off.")))
        self.metrics = Gtk.Label(xalign=0,wrap=True)
        self.page.insert_child_after(self.metrics, status)
        self.page.append(self.studio.page)
        self.reset()
        self.selector.connect("notify::selected",self.hand_changed)
        self.swap.connect("toggled",self.hand_changed)
        self.viewer.connect("toggled",self.change_viewer)
        self.mirror.connect("toggled",lambda *_: self.clear_image())
        self.bind(panel)
        panel.pages.connect("notify::visible-child",self.changed_page)

    def changed_page(self,*_):
        if self.panel.pages.get_visible_child_name() != "gestures":
            self.stop()
            if self.full:
                self.views.dismiss()

    def selected(self):
        return "Left" if self.selector.get_selected() else "Right"

    def hand_changed(self,*_):
        # A hand preference change must not release the camera or replay an old pinch.
        if self.swap_labels != self.swap.get_active():
            self.reaches.clear()
        self.swap_labels = self.swap.get_active()
        self.samples = None
        self.waiting_arm = False
        self.pointer.cancel("Passive")
        self.pointer.side = self.selected()
        self.pointer.reach = None if self.pointer.viewer else self.reaches.get((self.selected(),self.active))
        self.accept_after = time.monotonic()
        self.metrics.set_text("")
        if self.worker and not self.checking_led:
            self.info.set_text(self.tracking_hint())
        self.redraw()

    def change_viewer(self,*_):
        if not self.timer or not self.permitted():
            self.reset()
            return
        if self.viewer.get_active() and not self.studio.scene.study.supported:
            self.reset()
            return
        # Keep the active stream, consent and cancellation fence across model changes.
        if self.worker:
            self.worker.close()
        self.worker = self.future = None
        self.clear_image()
        self.reset_board()
        self.retries = 0
        self.start_worker()

    def reset(self):
        self.stop()
        self.reset_board()

    def reset_board(self):
        self.active = 0
        self.board = Practice(len(self.layout.screens))
        self.pointer = Pointer(self.layout.revision,self.selected(),self.viewer.get_active())
        self.pointer.reach = None if self.pointer.viewer else self.reaches.get((self.selected(),0))
        self.studio.show(self.pointer.viewer)
        self.keyboard = True
        self.samples = None
        self.ages.clear()
        self.metrics.set_text("")
        self.info.set_text("Start tracking opens the local camera. Check the webcam light, then press G.")
        self.redraw()

    def layout_changed(self):
        interrupted = self.timer is not None
        self.reaches.clear()
        self.disable_os_bridge()
        self.reset()
        if interrupted:
            self.info.set_text("Screen layout changed. Start tracking again when the screens are ready.")

    def disable_os_bridge(self):
        bridge = getattr(self, "os_bridge", None)
        if bridge is not None:
            bridge.close()
            self.os_bridge = None
        if getattr(self, "os_control", None) is not None and self.os_control.get_active():
            self.os_control.set_active(False)

    def toggle_os_control(self, button):
        self.mouse_grace_until = time.monotonic() + .65
        if not button.get_active():
            bridge = getattr(self, "os_bridge", None)
            if bridge is not None:
                bridge.close()
                self.os_bridge = None
            return
        if not self.layout.screens:
            button.set_active(False)
            self.info.set_text("Wait for GNOME screen geometry before enabling OS mouse control.")
            return
        try:
            bridge = OsPointerBridge()
            bridge.open(self.layout.screens, self.fence.check if getattr(self, "fence", None) else (lambda: None))
            self.os_bridge = bridge
            self.info.set_text("OS Wayland pointer granted. Press G and show your hand to move cursor. Esc or mouse cancels.")
        except Exception as exc:
            button.set_active(False)
            self.os_bridge = None
            self.info.set_text(str(exc) or "Wayland RemoteDesktop permission declined.")

    def bind(self, window):
        key = Gtk.EventControllerKey()
        key.set_propagation_phase(Gtk.PropagationPhase.CAPTURE)
        key.connect("key-pressed", self.key)
        key.connect("key-released",lambda _,val,code,mods: self.keys.discard(code))
        window.add_controller(key)
        mouse = Gtk.EventControllerMotion()
        previous = None
        def motion(_,x,y):
            nonlocal previous
            # GTK sends stationary or micro-drift motion events when clicking buttons or changing HUD.
            if previous is None:
                previous = (x,y)
                return
            if time.monotonic() < getattr(self, "mouse_grace_until", 0.0):
                previous = (x,y)
                return
            if dist(previous, (x,y)) >= 18:
                previous = (x,y)
                self.interrupt("Mouse override")
        mouse.connect("motion",motion)
        window.add_controller(mouse)
        window.connect("notify::is-active",self.focus)

    def interrupt(self, reason):
        self.waiting_arm = False
        if reason in ("Mouse override", "Keyboard override", "Focus changed", "Back to panel", "Calibrating"):
            self.user_armed = False
        bridge = getattr(self, "os_bridge", None)
        if bridge is not None:
            bridge.set_drag(False)
        if self.worker:
            self.accept_after = time.monotonic()
            if self.pointer.armed and reason in ("Mouse override","Keyboard override"):
                self.info.set_text(reason+" · Press G to enable gestures again.")
            self.pointer.cancel(reason)
            self.redraw()

    def focus(self, window, *_):
        if not window.is_active():
            self.studio.sketch.clear()
            self.keys.clear()
            if getattr(self, "os_bridge", None) and self.os_bridge.active:
                return
            self.clear_image()
            self.interrupt("Focus changed")

    def key(self, controller, val, code, mods):
        if self.panel.pages.get_visible_child_name() != "gestures":
            return False
        key = (Gdk.keyval_name(val) or "").lower()
        if mods & (Gdk.ModifierType.CONTROL_MASK | Gdk.ModifierType.ALT_MASK):
            if mods & Gdk.ModifierType.CONTROL_MASK and mods & Gdk.ModifierType.SHIFT_MASK:
                if key == "k":
                    self.panel.control(self.desk.camera_off)
                    return True
                if key == "escape":
                    self.panel.on_stop_friday(None)
                    return True
            return False
        if code in self.keys:
            return True
        commands = {"c":self.calibrate,"n":lambda:self.switch(1),"g":self.arm}
        if self.pointer.viewer:
            commands.update(space=self.studio.toggle,r=self.studio.rotate)
        if key in commands:
            self.keys.add(code)
            commands[key]()
            return True
        if key == "escape":
            self.stop()
            self.views.dismiss()
            return True
        arrows = {"left":(-1,0),"right":(1,0),"up":(0,-1),"down":(0,1)}
        if key in arrows or key in ("return","kp_enter"):
            if self.pointer.viewer or self.samples is not None:
                return False
            self.interrupt("Keyboard override")
            if not self.keyboard:
                self.board.feedback = ""
            self.keyboard = True
            if key in arrows:
                self.board.keyboard = tuple(clamp(x+d*10/max(1,s)) for x,d,s in
                                            zip(self.board.keyboard,arrows[key],self.size()))
            else:
                self.keys.add(code)
                self.board.select(self.active,self.board.keyboard,self.size(),True)
            self.redraw()
            return True
        if self.worker:
            self.interrupt("Keyboard override")
        return False

    def arm(self):
        self.mouse_grace_until = time.monotonic() + .65
        if self.checking_led:
            self.info.set_text("Confirm the webcam light first.")
            return
        if not self.worker or self.samples is not None:
            self.info.set_text("Start tracking and finish calibration before arming.")
            return
        if self.waiting_arm:
            self.waiting_arm = False
            self.user_armed = False
            self.info.set_text(self.tracking_hint())
            return
        self.keyboard = False
        self.board.feedback = ""
        self.accept_after = time.monotonic()
        if self.pointer.armed:
            self.user_armed = False
            bridge = getattr(self, "os_bridge", None)
            if bridge is not None:
                bridge.set_drag(False)
        else:
            self.user_armed = True
        if not self.pointer.armed and (self.pointer.expire(self.accept_after,self.layout.revision)
                or not self.pointer.point or self.pointer.viewer and not self.pointer.other_tip):
            self.waiting_arm = True
            self.info.set_text("Waiting for both hands · G cancels" if self.pointer.viewer
                               else "Waiting for the selected hand · show your hand to auto-enable (G cancels)")
            return
        self.pointer.toggle(self.accept_after,self.layout.revision)
        if not self.pointer.viewer:
            self.info.set_text("Pinch and release to select. Press G to pause." if self.pointer.armed
                               else self.tracking_hint())
        if self.pointer.viewer:
            self.info.set_text("Spread to zoom · Move both hands sideways to rotate · Space pauses playback."
                               if self.pointer.armed else "Show both hands and press G to resume.")
        self.redraw()

    def switch(self, direction, gesture=False):
        if not gesture:
            self.interrupt("Screen switch")
            self.samples = None
        self.active = (self.active+direction)%self.board.count
        self.pointer.reach = None if self.pointer.viewer else self.reaches.get((self.selected(),self.active))
        self.pointer.point = self.pointer.raw = None
        self.board.feedback = f"Screen {self.active+1:02}" if self.board.count>1 else "Only one screen"
        self.redraw()

    def calibrate(self):
        p = self.pointer
        if not self.worker or p.viewer or self.checking_led:
            self.info.set_text("Start single-hand tracking to calibrate.")
            return
        self.keyboard = False
        if self.samples is None:
            self.interrupt("Calibrating")
            self.samples = []
            p.reach = None
            self.info.set_text("Point comfortably at each highlighted marker and press C. Gold is raw, red is smoothed.")
        elif not p.expire(time.monotonic(),self.layout.revision) and p.raw:
            self.samples.append(p.raw)
            if len(self.samples) == 5:
                try:
                    p.reach = Reach(self.samples)
                    self.reaches[(p.side,self.active)] = p.reach
                    self.info.set_text("Calibrated for this screen. Press G to arm or N to switch.")
                except ValueError as exc:
                    self.info.set_text(str(exc))
                    p.reach = self.reaches.get((p.side,self.active))
                self.samples = None
                self.interrupt("Passive")
        self.redraw()

    def paint(self, ctx, width, height, idx, fullscreen=True):
        draw(ctx,width,height,self.pointer,self.board,idx,self.active,self.samples,self.keyboard,
             self.studio.scene if self.pointer.viewer else None)
        if (not self.keyboard and idx == self.active and bool(self.full) == fullscreen
                and self.pointer.point and self.pointer.last != self.drawn):
            self.drawn = self.pointer.last
            self.ages.append(1000*(time.monotonic()-self.drawn))

    def redraw(self):
        self.canvas.queue_draw()
        for window, area in self.full.values():
            area.queue_draw()

    def size(self):
        area = self.full[self.active][1] if self.active in self.full else self.canvas
        return area.get_width(),area.get_height()

    def attach_canvas(self, window, area, idx):
        self.full[idx] = (window,area)
        self.bind(window)
        area.set_draw_func(lambda a,c,w,h: self.paint(c,w,h,idx))

    def show_all(self):
        if not self.layout.screens:
            self.info.set_text("Waiting for GNOME. Practice in this panel meanwhile.")
            return
        self.interrupt("Opening boards")
        self.clear_image()
        self.views.dismiss()
        for i in range(len(self.layout.screens)):
            if not self.views.show_canvas(i,practice=self):
                break

    def exit_fullscreen(self):
        self.full.clear()
        self.interrupt("Back to panel")
        self.info.set_text("Practice is back in the panel. Use N to change screen.")

    def clear_image(self):
        self.pending_preview = self.shown_at = None
        self.image.set_visible(False)
        self.image.set_paintable(None)

    def preview(self, frame, records=(), intent="Starting camera", fps=0):
        stale = getattr(self, "PREVIEW_STALE", STALE)
        if (not self.mirror.get_active() or self.full or not self.views.personal()
                or not frame or time.monotonic()-frame[1] >= stale):
            self.clear_image()
            return
        w,h = PREVIEW_SIZE
        image = live_preview(frame[2],records,self.swap_labels,self.selected(),intent,fps)
        tex = Gdk.MemoryTexture.new(w,h,Gdk.MemoryFormat.R8G8B8,
                                   GLib.Bytes.new(image.tobytes()),w*3)
        self.image.set_paintable(tex)
        self.image.set_visible(True)
        self.shown_at = frame[1]

    def focused(self):
        bridge = getattr(self, "os_bridge", None)
        if bridge is not None and bridge.active:
            return (not self.panel.presenting.get_active()
                    and self.layout.revision == self.pointer.revision)
        return (not self.panel.presenting.get_active()
                and self.layout.revision == self.pointer.revision
                and self.panel.pages.get_visible_child_name() == "gestures"
                and (self.panel.is_active() or any(w.is_active() for w,a in self.full.values())))

    def permitted(self):
        d = self.desk
        return ((d.gesture_only or (d.mode and d.key and d.trial is None))
                and d.allowed and not d.locked and not d.reason and not d.fault and not d.paused
                and d.camera.pipe is not None and d.camera.fast and self.focused())

    def camera_problem(self):
        d = self.desk
        if self.panel.control_error:
            return "Desk paused. Check local settings and camera access."
        if d.fault:
            return d.fault
        if d.paused:
            return "Camera paused for a call. Use Retry in Desk after the call."
        if d.reason == "AC disconnected or unknown":
            return "Connect your charger, then start tracking again."
        if d.reason:
            return d.reason
        if d.locked:
            return "Unlock the local desktop before tracking."
        if not d.allowed:
            return "Camera disabled in GNOME Privacy. Allow camera access and retry."
        return "Camera off or session changed. Keep Gestures focused and presentation off."

    def begin(self):
        if self.timer:
            self.stop()
            return
        if self.pointer.viewer and not self.studio.scene.study.supported:
            self.info.set_text("Select a supported claim before opening the camera for this model.")
            return
        if self.layout.revision != self.pointer.revision:
            self.layout_changed()
        if not self.focused():
            self.info.set_text("Focus Gestures and turn off Presentation before starting.")
            return
        if self.desk.trial is not None:
            self.info.set_text("Finish the camera light check in Desk first.")
            return
        self.panel.control(self.desk.begin_gesture)
        if not self.permitted():
            problem = self.camera_problem()
            self.panel.control(self.desk.end_gesture)
            self.info.set_text(problem)
            return
        self.timer = GLib.timeout_add(10,self.tick)
        self.start.set_label("End tracking")
        try:
            self.fence = ActionFence(watch_layout=True)
        except LocalStop:
            self.stop("Tracking blocked by a session change. Retry when ready.")
            return
        self.checking_led = self.desk.gesture_pending
        self.preview_sequence = None
        self.confirm.set_sensitive(False)
        self.confirm.set_visible(self.checking_led)
        self.retries = 0
        self.start_worker()

    def confirm_camera(self):
        if not self.timer or not self.permitted() or not self.checking_led:
            return
        frame = self.desk.camera.rgb
        if not frame or time.monotonic()-frame[1] >= STALE:
            self.info.set_text("Waiting for a fresh camera frame. Check the light again.")
            return
        self.panel.control(self.desk.confirm)
        if not self.permitted() or self.desk.gesture_pending:
            self.stop("Camera light check failed. Start tracking again.")
            return
        self.checking_led = False
        self.confirm.set_visible(False)
        self.info.set_text("Loading local hand model…" if self.stamp is None else self.tracking_hint())

    def tracking_hint(self):
        if self.pointer.viewer:
            return "Show both index fingers. Press G when the red and mint dots appear."
        return "Show the selected hand. G arms the board. C starts calibration."

    def recover_worker(self, now):
        # Restart only the inference helper. The foreground camera and stop fence stay live.
        self.waiting_arm = False
        self.pointer.cancel("Reconnecting")
        self.samples = None
        self.worker.close()
        self.worker = self.future = None
        self.retry_at = now + min(8, .25 * 2**min(self.retries,5))
        self.retries += 1
        self.metrics.set_text("Camera active · Restarting local hand detector…")
        self.clear_image()
        self.redraw()
        return True

    def start_worker(self):
        self.waiting_arm = False
        self.retry_at = None
        try:
            self.worker = LocalHands(self.pointer.viewer)
            self.ages.clear()
            self.results.clear()
            self.future = self.pool.submit(self.worker.receive)
            self.metrics.set_text("")
            self.started = self.accept_after = self.last_seen = time.monotonic()
            self.stamp = None
            self.last_sequence = self.next_frame = 0
            self.keyboard = False
            self.board.feedback = ""
            self.info.set_text("Opening camera… Check the webcam light." if self.checking_led
                               else "Loading local hand model…")
        except Exception:
            self.stop("Hand tracker unavailable. Run friday-setup-hands. Arrow keys and Enter still work.")

    def consume(self, result, now):
        if self.stamp <= self.accept_after:
            self.pending_preview = None
            return
        hands = [hand for item in result["hands"] if (hand := decode(item,swap=self.swap_labels))]
        p = self.pointer
        p.pause_delay = self.delay.get_value()
        armed = p.armed
        # One missing frame used to erase both dots and cancel G. Preserve only
        # the last visual pose briefly. A fresh release is needed for a new pinch.
        gap = not hands or (p.viewer and len(hands)==1 and p.other_tip is not None)
        # A low-confidence label flip at the same wrist is a missed observation,
        # never permission to operate with the opposite hand.
        if (len(hands)==1 and len(result["hands"])==1 and hands[0].side!=p.side
                and p.wrist and dist(p.wrist,hands[0].wrist)<.09 and result["hands"][0][1]<.8):
            gap = True
        if gap and p.last is not None and p.revision==self.layout.revision:
            p.missing_sample(now)
            event = None
        else:
            # Allow modest live GStreamer/CPU jitter (<550ms) without throwing away armed state,
            # while preserving deterministic STALE semantics in unit tests.
            feed_stamp = (max(self.stamp, now - .16)
                          if (getattr(self, "timer", None) and 0 <= now - self.stamp < .55)
                          else self.stamp)
            event = p.feed(hands,feed_stamp,now,self.layout.revision)
        if armed and not p.armed and p.state == "Paused":
            self.user_armed = False
            bridge = getattr(self, "os_bridge", None)
            if bridge is not None:
                bridge.set_drag(False)
        if (armed and not p.armed and getattr(self, "user_armed", False)
                and not self.checking_led and p.state in ("Tracking lost", "Show both hands")):
            self.waiting_arm = True
        if (self.waiting_arm and not self.checking_led and p.point and p.state!="Reacquiring"
                and (not p.viewer or p.other_tip)):
            p.toggle(now,self.layout.revision)
            self.waiting_arm = False
            self.info.set_text("Gestures enabled · G pauses")
        if armed and not p.armed and p.state in ("Tracking lost","Show both hands"):
            self.info.set_text("Tracking is still on. Hold your hand in view to continue or press G.")
        if p.viewer and armed and p.state=="Paused" and self.studio.scene.running:
            self.studio.toggle()
        if hands:
            self.last_seen = now
        if p.state=="Reacquiring":
            detection = "Reacquiring hand"
        elif p.viewer and p.point:
            detection = ("Both hands tracked" if p.other_tip else "Show both index fingers")
        elif p.point:
            detection = f"{p.side} hand tracked"
        elif hands and not any(h.side == p.side for h in hands):
            detection = f"{hands[0].side} hand detected · Show your {p.side.lower()} hand or change selection"
        elif result["hands"]:
            detection = "Hand visible · Hold your whole hand in view"
        else:
            detection = f"Looking for your {p.side.lower()} hand"
        self.results.append(now)
        elapsed = self.results[-1]-self.results[0]
        fps = (len(self.results)-1)/elapsed if elapsed else 0
        if event and not self.keyboard:
            kind, value = event
            if kind == "scroll":
                self.board.scroll(value)
            elif kind == "switch":
                self.switch(value,True)
            elif kind == "drop":
                self.board.token = (self.active,value)
                self.board.feedback = "Dropped"
            elif kind == "select":
                self.board.select(self.active,value,self.size())
            self.feedback_until = now+.4
            self.feedback = {"select":"Click","drop":"Dropped","scroll":"Scroll","switch":"Screen switch"}[kind]
        bridge = getattr(self, "os_bridge", None)
        if bridge is not None and bridge.active and not self.keyboard and not p.viewer:
            try:
                if p.armed and p.point and self.layout.screens:
                    connector = self.layout.screens[self.active]["connector"]
                    bridge.move(connector, p.point)
                    bridge.set_drag(p.dragging)
                    if event:
                        kind, value = event
                        if kind == "select":
                            bridge.click()
                        elif kind == "drop":
                            bridge.set_drag(False)
                        elif kind == "scroll":
                            bridge.scroll(value)
                elif not p.armed:
                    bridge.set_drag(False)
            except Exception as exc:
                self.disable_os_bridge()
                self.interrupt("OS control stopped")
                self.info.set_text(str(exc) or "OS mouse control stopped.")
        intent = self.feedback if now<self.feedback_until and not p.down else p.state
        if p.state=="Reacquiring":
            intent = p.state
        if self.checking_led:
            intent = "Check webcam light"
        elif self.waiting_arm:
            intent = "Waiting for hands"
        elif not p.armed:
            intent = "Press G to enable" if p.state=="Passive" else p.state+" / G"
        if self.pending_preview is not None:
            frame,self.pending_preview = self.pending_preview,None
            if frame[1]==self.stamp:
                self.preview(frame,result["hands"],intent,fps)
        age = round(sorted(self.ages)[ceil(.95*len(self.ages))-1]) if self.ages else "—"
        if hasattr(self,"mirror") and self.mirror.get_active() and not self.full and not self.views.personal():
            detection += " · Preview needs the private laptop display"
        self.metrics.set_text(f'{intent}   ·   {detection}   ·   {fps:.1f} fps   ·   {result["width"]} px   ·   {result["ms"]:.0f} ms inference'
                              f'   ·   frame to draw p95 {age} ms   ·   {self.board.hits}/{self.board.attempts} hits')
        self.redraw()

    def tick(self):
        try:
            self.fence.check()
            if not self.permitted():
                self.stop(self.camera_problem())
                return False
            now = time.monotonic()
            if self.checking_led:
                frame = self.desk.camera.rgb
                ready = bool(frame and now-frame[1] < STALE)
                self.confirm.set_sensitive(ready)
                message = ("Camera on · Confirm the webcam light to arm · End tracking to stop" if ready
                           else "Waiting for live camera frames")
                if self.info.get_text() != message:
                    self.info.set_text(message)
            if self.retry_at is not None:
                if now >= self.retry_at:
                    self.start_worker()
                return self.timer is not None
            if self.shown_at is not None and now-self.shown_at >= getattr(self, "PREVIEW_STALE", STALE):
                self.image.set_visible(False)
                self.image.set_paintable(None)
                self.shown_at = None
            was_armed = self.pointer.armed
            if self.pointer.expire(now,self.layout.revision):
                if was_armed and getattr(self, "user_armed", False) and not self.checking_led and self.pointer.state == "Tracking lost":
                    self.waiting_arm = True
                if not self.checking_led:
                    self.info.set_text(self.tracking_hint())
                self.redraw()
            if self.future and self.future.done():
                try:
                    result = self.future.result()
                except (OSError, RuntimeError, ValueError):
                    return self.recover_worker(now)
                self.future = None
                if self.stamp is None:
                    if not result.get("ready"):
                        return self.recover_worker(now)
                    self.last_seen = time.monotonic()
                    if not self.checking_led:
                        self.info.set_text(self.tracking_hint())
                else:
                    self.retries = 0
                    self.consume(result,now)
            if self.future and now-self.started > (30 if self.stamp is None else 5):
                return self.recover_worker(now)
            if self.stamp is None and self.future:
                # DeskMode polls the camera while the model warms up.
                frame = self.desk.camera.rgb
                if frame and frame[0] != self.preview_sequence:
                    self.preview(frame)
                    self.preview_sequence = frame[0]
                elif not frame or now-frame[1] >= STALE or not self.views.personal():
                    self.clear_image()
                return True
            camera = self.desk.camera
            if not camera.fast:
                raise RuntimeError
            try:
                camera.poll()
            except Exception as exc:
                self.desk._failed(exc)
                raise
            frame = camera.rgb
            if not self.views.personal() or not frame or now-frame[1] >= STALE:
                self.clear_image()
            if (not self.future and frame and frame[0] != self.last_sequence
                    and now >= self.next_frame and now-frame[1] < getattr(self, "PREVIEW_STALE", STALE)):
                # Keep at most one in-flight RGB frame. Render after its own
                # detection completes, never on the next camera image.
                self.pending_preview = (frame if self.views.personal() and not self.full
                                        and self.mirror.get_active() else None)
                self.last_sequence, self.stamp, _ = frame
                self.started = now
                self.next_frame = now+(.08 if now-self.last_seen > 8 else .03)
                self.future = self.pool.submit(self.worker.detect,frame)
            return True
        except LocalStop:
            self.stop("Tracking stopped. Check the session and screen layout before restarting.")
            return False
        except Exception:
            self.stop(self.desk.fault or "Hand tracking interrupted. Check the local hand model and retry.")
            return False

    def stop(self, reason="Tracking off · Keyboard practice available."):
        self.retry_at = None
        self.waiting_arm = False
        self.user_armed = False
        self.feedback_until = 0
        self.disable_os_bridge()
        if hasattr(self,"studio"):
            self.studio.sketch.clear()
        if self.timer:
            GLib.source_remove(self.timer)
            self.timer = None
            self.checking_led = False
            self.confirm.set_visible(False)
            self.panel.control(self.desk.end_gesture)
        if self.worker:
            self.worker.close()
            self.worker = self.future = None
        if hasattr(self,"pointer"):
            self.start.set_label("Start tracking")
            self.pointer.cancel("Passive")
            self.samples = None
            self.pointer.reach = None if self.pointer.viewer else self.reaches.get((self.selected(),self.active))
            self.keyboard = True
            self.board.feedback = ""
            self.clear_image()
            self.info.set_text(reason)
            self.metrics.set_text("")
            self.redraw()

    def close(self):
        self.stop()
        self.studio.close()
        self.pool.shutdown(wait=False,cancel_futures=True)
