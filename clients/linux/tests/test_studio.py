"""D07 offline fixtures. No real desktop, webcam or external sources."""
from math import hypot, pi
from pathlib import Path
from tempfile import TemporaryDirectory
import sys
import unittest
from unittest.mock import Mock, patch
import cairo
import gi
gi.require_version("Gtk","4.0")
sys.path.insert(0,str(Path(__file__).resolve().parents[1]/"scripts"))
from desk_lab import Sketch
from desk_studio import Study, Scene
from desk_gestures import Pointer, Hand
from desk_research import find_pages, manifest, compare, replay
from desk_export import export, validate


class StudioTest(unittest.TestCase):
    def test_cycle_and_paused_component_cutaway(self):
        scene = Scene()
        for i in range(3):
            scene.study = Study(i)
            r, length = scene.study.links
            for deg in range(361):
                x,y,t = scene.study.pose(deg*pi/180)
                self.assertAlmostEqual(hypot(x,y),r)
                self.assertAlmostEqual(hypot(t-x,y),length)
            self.assertEqual(scene.study.figures[-1][1],2*r)
        scene.running = False
        start = scene.phase
        scene.advance(.05)
        self.assertEqual(start,scene.phase)
        def snapshot():
            image = cairo.ImageSurface(cairo.FORMAT_RGB24,720,350)
            scene.paint(cairo.Context(image),720,350,1,.4)
            return bytes(image.get_data())
        a = snapshot()
        scene.part = 1
        b = snapshot()
        scene.cutaway = False
        self.assertNotEqual(a,b)
        self.assertNotEqual(b,snapshot())
        scene.study = Study(2,1)
        self.assertFalse(scene.study.supported)
        self.assertFalse(any(snapshot()))

    def test_pan_with_both_hands_rotates_not_zoom(self):
        p = Pointer(2,viewer=True)
        def frame(dx,t):
            p.feed([Hand("Right",(.6+dx,.5),(.7,.6),1),Hand("Left",(.3+dx,.5),(.3,.6),1)],t,t+.01,2)
        frame(0,1)
        self.assertEqual(p.other_tip,(.3,.5))
        p.toggle(1.02,2)
        frame(0,1.03)
        frame(.1,1.08)
        self.assertAlmostEqual(p.zoom,1)
        self.assertGreater(p.yaw,.4)
        yaw = p.yaw
        p.feed([],1.11,1.12,2)
        self.assertIsNone(p.other_tip)
        frame(.2,1.14)
        self.assertFalse(p.armed)
        self.assertEqual(p.yaw,yaw)

    def test_sketch_rejects_presence_and_discards_on_focus_loss(self):
        sketch = Sketch.__new__(Sketch)
        g = sketch.g = Mock(timer=None,full={})
        sketch.take,sketch.picture,sketch.status = Mock(),Mock(),Mock()
        sketch.pending = False
        g.desk.mode = True
        sketch.open()
        g.panel.control.assert_not_called()
        d = g.desk
        d.mode,d.camera.pipe = False,None
        d.clock.return_value = 10
        def start(*, sketch):
            self.assertTrue(sketch)
            d.camera.rgb = 1,9.95,bytes(640*480*3)
            d.gesture_only,d.trial = True,20
        def confirm():
            d.trial = None
        d.begin_gesture.side_effect = start
        d.confirm.side_effect = confirm
        g.panel.control.side_effect = lambda f:f()
        with patch("desk_lab.ActionFence"):
            sketch.open()
            sketch.capture()
        d.end_gesture.assert_called_once()
        self.assertIsNotNone(sketch.expires)
        sketch.picture.set_visible.assert_called_with(True)
        g.views.personal.return_value = False
        sketch.guard()
        sketch.picture.set_paintable.assert_called_with(None)
        self.assertIsNone(sketch.expires)

    def test_exports_pages_and_tamper_detection(self):
        with TemporaryDirectory() as tmp:
            study = Study(1)
            result = export(study,Path(tmp))
            self.assertEqual(len(list(result.iterdir())),6)
            pdf = result/"study.pdf"
            passages = find_pages([pdf],"piston stroke")[0]["passages"]
            self.assertTrue(passages[0]["link"].endswith("#page=1"))
            self.assertEqual(find_pages([pdf],"xyzzzz")[0]["passages"],[])
            doc = result/"study.md"
            doc.write_text(doc.read_text().replace("Piston stroke = 64","Piston stroke = 11"))
            with self.assertRaises(ValueError):
                validate(result,study)
            with patch("desk_export.validate",side_effect=ValueError):
                with self.assertRaises(ValueError):
                    export(Study(0,1),Path(tmp))
            self.assertEqual(list(Path(tmp).iterdir()),[result])

    def test_anonymous_results_and_incident_review(self):
        def branch(ms,passed=True):
            return {"fixture_sha256":"c"*64,"results":{"load":{"ms":ms,"passed":passed}}}
        scores = compare([branch(30),branch(20),branch(10,False)])
        self.assertEqual([row["branch"] for row in scores],["B","A","C"])
        with self.assertRaises(ValueError):
            compare([branch(20),branch(10),dict(branch(10),fixture_sha256="0"*64)])
        report = replay([dict(second=10,event="sign_in_ok"),dict(second=2,event="sign_in_failed")])
        self.assertEqual(report["timeline"][0]["second"],2)
        self.assertGreaterEqual(len(report["possible_causes"]),2)
        with self.assertRaises(ValueError):
            replay([dict(second=3,event="timeout",name="private")])

    def test_catalogue_rejects_scripts_and_links(self):
        with TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder/"SKILL.md").write_text("Fixture")
            args = folder,"https://github.com/example/fixture","a"*40,"MIT",folder
            self.assertEqual(set(manifest(*args)["file_sha256"]),{"SKILL.md"})
            (folder/"setup.py").write_text("raise Exception()")
            with self.assertRaises(ValueError):
                manifest(*args)
            (folder/"setup.py").unlink()
            (folder/"link.txt").symlink_to("SKILL.md")
            with self.assertRaises(ValueError):
                manifest(*args)
