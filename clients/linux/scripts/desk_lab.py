"""Local Studio controls. Public canvases receive only the mechanical model."""
import threading
import time
from gi.repository import Gtk, GLib, Gdk
from desk_studio import PARTS, NOTES, SHOTS, CLAIMS, Study, Scene
from desk_safety import ActionFence, state_dir


class Studio:
    def __init__(self, gestures):
        self.g = gestures
        self.scene = Scene()
        self.timer = None
        self.closed = False
        self.controls = Gtk.Box(spacing=7)
        self.page = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=8)
        button = gestures.views.button
        self.play = button(self.controls,"Pause", self.toggle)
        self.slow = Gtk.CheckButton(label="¼ speed")
        self.controls.append(self.slow)
        self.cutaway = Gtk.CheckButton(label="Cutaway",active=True)
        self.controls.append(self.cutaway)
        self.design = Gtk.DropDown.new_from_strings(["A · 24 / 96","B · 32 / 96","C · 32 / 128"])
        self.controls.append(self.design)
        self.part = Gtk.DropDown.new_from_strings(list(PARTS))
        self.controls.append(self.part)
        button(self.controls, "Rotate", self.rotate)
        self.note = Gtk.Label(xalign=0, wrap=True)
        self.page.append(self.note)
        row = Gtk.Box(spacing=8)
        self.page.append(row)
        for title,part,angle in SHOTS:
            button(row,title,lambda i=part,a=angle:self.shot(i,a))
        self.export = button(row,"Export six files",self.save)
        self.message = Gtk.Label(xalign=0,wrap=True,selectable=True)
        self.page.append(self.message)
        self.claim = Gtk.DropDown.new_from_strings(list(CLAIMS))
        self.page.append(self.claim)
        self.evidence = Gtk.Label(xalign=0,wrap=True,selectable=True)
        self.page.append(self.evidence)
        self.slow.connect("toggled",self.update)
        self.cutaway.connect("toggled",self.update)
        for choice in (self.part, self.design,self.claim):
            choice.connect("notify::selected",self.update)
        self.sketch = Sketch(gestures,self.page)
        self.update()

    def show(self, enabled):
        self.sketch.clear()
        self.controls.set_visible(enabled)
        self.page.set_visible(enabled)
        if enabled and not self.timer:
            self.last = time.monotonic()
            self.timer = GLib.timeout_add(33,self.frame)
        elif not enabled and self.timer:
            GLib.source_remove(self.timer)
            self.timer = None

    def frame(self):
        self.sketch.guard()
        now = time.monotonic()
        if (self.g.page.get_mapped() and self.scene.running and self.scene.study.supported):
            self.scene.advance(now-self.last)
            self.g.redraw()
        self.last = now
        return True

    def toggle(self):
        self.scene.running = not self.scene.running
        self.play.set_label("Pause" if self.scene.running else "Play")

    def rotate(self):
        self.g.pointer.reset_pose()
        self.g.pointer.yaw += .35
        self.g.redraw()

    def shot(self, part, angle):
        if self.scene.running:
            self.toggle()
        self.scene.phase = angle
        self.part.set_selected(part)
        self.g.redraw()

    def update(self,*_):
        s = self.scene
        study = Study(self.design.get_selected(),self.claim.get_selected())
        if s.study != study:
            self.g.stop("Study changed. Start tracking again to control the model.")
        s.study = study
        s.part = self.part.get_selected()
        s.cutaway = self.cutaway.get_active()
        s.speed = .25 if self.slow.get_active() else 1
        self.note.set_text(NOTES[s.part]+"  ·  G arms both hands. Spread to zoom or move together to rotate."
                           if study.supported else "Model withheld. Review the missing evidence below.")
        self.evidence.set_text("\n".join(study.report()))
        if hasattr(self.g,"canvas"):
            self.g.redraw()

    def save(self):
        from desk_export import export
        study = self.scene.study
        self.export.set_sensitive(False)
        self.message.set_text("Generating and checking six local files…")
        def finish(text):
            if not self.closed:
                self.export.set_sensitive(True)
                self.message.set_text(text)
            return False
        def run():
            try:
                folder = export(study,state_dir()/"studio",ActionFence())
                text = f"Checked design {chr(65+study.revision)} · {folder}"
            except ImportError as exc:
                text = f"Missing export dependency · {exc.name}. See D07 setup."
            except Exception as exc:
                text = f"Export stopped · {type(exc).__name__}. No incomplete bundle published."
            GLib.idle_add(finish,text)
        threading.Thread(target=run,daemon=True).start()

    def close(self):
        self.closed = True
        self.show(False)


class Sketch:
    """One deliberate, local still on a new stream. Never reuse a presence frame."""
    def __init__(self, g, page):
        self.g = g
        self.pending = False
        self.expires = None
        row = Gtk.Box(spacing=8)
        page.append(row)
        g.views.button(row,"Open sketch camera",self.open)
        self.take = g.views.button(row,"LED is on · Capture one sketch",self.capture)
        self.take.set_sensitive(False)
        g.views.button(row,"Discard",self.clear)
        self.status = Gtk.Label(xalign=0,wrap=True)
        page.append(self.status)
        self.picture = Gtk.Picture(visible=False)
        page.append(self.picture)

    def private(self):
        g = self.g
        return g.focused() and not g.full and g.views.personal() and g.pointer.viewer

    def open(self):
        self.clear()
        g = self.g
        d = g.desk
        if d.mode or g.timer or d.camera.pipe is not None or not self.private():
            self.status.set_text("Use the unmirrored laptop Controls display with Desk Mode and tracking off.")
            return
        g.panel.control(lambda: d.begin_gesture(sketch=True))
        if not d.gesture_only or not g.permitted() or d.trial is None:
            self.status.set_text(g.camera_problem())
            g.panel.control(d.end_gesture)
            return
        self.pending = True
        try:
            self.fence = ActionFence(watch_layout=True)
            self.status.set_text("Camera on · Point at the sketch. Check the webcam light and capture within 10 seconds.")
        except Exception:
            self.clear()

    def guard(self):
        if not self.pending and self.expires is None:
            return
        try:
            self.fence.check()
            if not self.private():
                self.clear()
            elif self.pending:
                d = self.g.desk
                if (not d.gesture_only or not self.g.permitted() or d.trial is None
                        or d.clock()>=d.trial):
                    self.clear()
                    return
                frame = d.camera.rgb
                self.take.set_sensitive(bool(frame and 0<=d.clock()-frame[1]<.25))
            elif time.monotonic() >= self.expires:
                self.clear()
        except Exception:
            self.clear()

    def capture(self):
        self.guard()
        if not self.pending or not self.take.get_sensitive():
            return
        g,d = self.g,self.g.desk
        try:
            g.panel.control(d.confirm)
            if not d.gesture_only or d.trial is not None or not g.permitted() or not self.private():
                return
            frame = d.camera.rgb
            if not frame or not 0<=d.clock()-frame[1]<.25:
                return
            tex = Gdk.MemoryTexture.new(640,480,Gdk.MemoryFormat.R8G8B8,GLib.Bytes.new(frame[2]),640*3)
        finally:
            self.clear()
        self.expires = time.monotonic()+15
        self.picture.set_paintable(tex)
        self.picture.set_visible(True)
        self.status.set_text("Local sketch · Camera closed. Auto-discard in 15 seconds. Excluded from exports.")

    def clear(self):
        if self.pending:
            self.pending = False
            self.g.panel.control(self.g.desk.end_gesture)
        self.expires = None
        self.take.set_sensitive(False)
        self.picture.set_visible(False)
        self.picture.set_paintable(None)
        self.status.set_text("")
