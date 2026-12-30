"""D03 synthetic layouts, simulated input and off-screen rendering only."""
import math
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch
from concurrent.futures import Future
import cairo

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from desk_displays import Layout, clamp_point, containing_window, mapped_point, reconcile, resolve
from desk_probe import parse_layout
from desk_map import paint
from desk_screens import Screens
from desk_safety import ActionFence, LocalStop, atomic_write, state_dir


def saved():
    a = ("HDMI-A-1", "test", "screen", "private")
    b = ("eDP-1", "test", "screen", "private")
    modes = [(a, [(1,1600,900,60,1,[],{"is-current":True})], {}),
             (b, [(1,1920,1080,60,1,[],{"is-current":True})], {"is-builtin":True})]
    return parse_layout((1,modes,[(0,0,1,0,False,[a],{}),
                                  (1600,119,1.25,0,True,[b],{})],{}))


def gdk(screens):
    return {s["connector"]:(s["lx"],s["ly"],s["logical_w"],s["logical_h"]) for s in screens}


class ScreensTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = patch.dict(os.environ,XDG_STATE_HOME=directory.name,FRIDAY_PROFILE_DIR=directory.name)
        env.start()
        self.addCleanup(env.stop)
        self.file = state_dir() / "test.json"
        self.layout = Layout(self.file,atomic_write)
        self.a,self.b = saved()

    def settle(self,screens,serial=1):
        view = reconcile(screens,gdk(screens))
        self.layout.sample(serial,view,0)
        self.assertFalse(self.layout.screens)
        self.assertFalse(self.layout.sample(serial,view,.05))
        self.assertTrue(self.layout.sample(serial,view,.25))
        self.assertEqual(len(self.layout.screens),len(screens))

    def test_saved_layout_gap_and_edges(self):
        self.settle([self.b,self.a])
        l=self.layout
        self.assertEqual(l.roles,{"preview":"HDMI-A-1","controls":"eDP-1"})
        self.assertTrue(l.personal("eDP-1"))
        self.assertEqual(clamp_point(l.screens,1610,0),(1599,0))
        self.assertEqual(clamp_point(l.screens,2650,30),(2650,119))
        self.assertEqual(clamp_point(l.screens,1550,950),(1600,950))
        self.assertEqual(clamp_point(l.screens,1548,950),(1548,899))
        self.assertEqual(mapped_point(self.b,.5,.5),((2368,551),(960,540)))
        self.assertEqual(mapped_point(self.b,5,-2),((3135,119),(1919,0)))
        self.assertEqual(mapped_point(self.b,1,1,(1024,576))[1],(1023,575))
        with self.assertRaises(ValueError):
            mapped_point(self.b,math.nan,0)

    def test_builtin_only_and_hdmi_only(self):
        for screen in (self.b,self.a):
            self.settle([dict(screen,lx=0,ly=0,primary=True)])
            self.assertEqual(self.layout.roles["preview"],screen["connector"])
            self.assertEqual(self.layout.personal(screen["connector"]),screen["builtin"])

    def test_mirror_never_personal(self):
        mirror=dict(self.b,outputs=["eDP-1","HDMI-A-1"],lx=0,ly=0)
        self.settle([mirror])
        self.assertFalse(self.layout.personal("eDP-1"))
        boxes=gdk([mirror])
        boxes["HDMI-A-1"]=boxes["eDP-1"]
        self.assertEqual(len(reconcile([mirror],boxes)),1)
        boxes["HDMI-A-1"]=(100,0,1200,800)
        self.assertFalse(reconcile([mirror],boxes))

    def test_roles_saved_per_layout_and_reversed(self):
        self.settle(saved())
        l=self.layout
        l.assign("laptop","external",l.revision)
        self.assertTrue(self.b["primary"])
        self.assertFalse(l.personal("eDP-1"))
        self.assertNotIn("private", self.file.read_text())
        self.layout=Layout(self.file,atomic_write)
        self.settle(saved())
        self.assertEqual(self.layout.roles,l.roles)
        self.settle([dict(self.b,lx=-1536),self.a],2)
        self.assertEqual(resolve(self.layout.screens,"left"),"eDP-1")
        self.assertEqual(resolve(self.layout.screens,"right"),"HDMI-A-1")
        self.assertEqual(self.layout.roles["controls"],"eDP-1")
        with self.assertRaises(ValueError):
            self.layout.assign("unknown","left",self.layout.revision)

    def test_three_including_portrait(self):
        portrait=dict(self.a,connector="DP-3",outputs=["DP-3"],lx=-900,ly=-200,
                      transform=1,logical_w=900,logical_h=1600,phys_w=900,phys_h=1600)
        self.settle([self.a,self.b,portrait])
        self.assertEqual(resolve(self.layout.screens,"left"),"DP-3")
        self.assertEqual(mapped_point(portrait,.5,.5),((-450,600),(450,800)))
        with self.assertRaises(ValueError):
            resolve(self.layout.screens,"external")

    def test_actual_rounding_or_conflicting_snapshot(self):
        boxes=gdk(saved())
        boxes["eDP-1"]=(1600,119,1535,865)
        self.assertEqual(reconcile(saved(),boxes)[1]["logical_w"],1535)
        boxes["eDP-1"]=(1600,119,1200,800)
        self.assertFalse(reconcile(saved(),boxes))
        self.assertFalse(reconcile(saved(),gdk([self.b])))
        self.assertFalse(reconcile(None,boxes))

    def test_unplug_mid_drag_no_replay(self):
        self.settle(saved())
        l=self.layout
        revision=l.revision
        l.start_drag("left")
        self.assertTrue(l.drag_point(revision,.5,.5))
        l.sample(2,[self.b],.5)
        self.assertIsNone(l.drag_point(revision,.7,.9,release=True))
        self.assertFalse(l.personal("eDP-1"))
        l.sample(2,[self.b],1)
        l.start_drag("laptop")
        self.assertIsNone(l.drag_point(revision,.5,.5,release=True))
        self.assertTrue(l.drag_point(l.revision,.5,.5,release=True))
        self.assertIsNone(l.drag_point(l.revision,.5,.5,release=True))
        with self.assertRaises(ValueError):
            l.assign("left","right",revision)

    def test_same_geometry_new_serial_and_missing_compositor(self):
        self.settle(saved())
        l=self.layout
        revision=l.revision
        self.assertFalse(l.sample(1,saved(),.5))
        self.assertTrue(l.sample(2,saved(),.6))
        self.assertGreater(l.revision,revision)
        self.assertFalse(l.screens)
        l.sample(None,[],1)
        self.assertFalse(l.sample(2,saved(),1.5))
        self.assertFalse(l.screens)

    def test_window_by_overlap_not_resolution(self):
        self.assertEqual(containing_window((1700,140,300,500),saved()),"eDP-1")
        self.assertEqual(containing_window((10,20,300,500),saved()),"HDMI-A-1")
        self.assertEqual(containing_window((1500,200,200,100),saved()),"")
        self.assertEqual(containing_window((1610,10,40,40),saved()),"")

    def test_only_desktop_work_expires_on_layout_change(self):
        desktop=ActionFence(watch_layout=True)
        voice=ActionFence()
        atomic_write(state_dir() / "layout-revision","2")
        voice.check()
        with self.assertRaises(LocalStop):
            desktop.check()

    def test_stale_query_cannot_publish_after_hotplug(self):
        view = Screens.__new__(Screens)
        view.closed = False
        view.generation, view.submitted = 8, 7
        view.future = Future()
        view.future.set_result((1, saved()))
        view.layout = self.layout
        view.geometry = Mock(return_value=gdk(saved()))
        view.poll_at = float("inf")
        view.poll()
        view.geometry.assert_not_called()
        self.assertFalse(view.layout.screens)

    def test_temporary_voice_roles_are_not_saved(self):
        self.settle(saved())
        view = Screens.__new__(Screens)
        view.layout = self.layout
        view.form_revision = self.layout.revision
        view.main_canvas = None
        view.panel = Mock()
        view.render, view.revoked, view.hint = Mock(), Mock(), Mock()
        view.voice("left", "laptop")
        self.assertEqual(view.layout.roles, {"preview":"HDMI-A-1","controls":"eDP-1"})
        self.assertFalse(self.file.exists())
        view.panel.pages.set_visible_child_name.assert_called_once_with("screens")
        view.voice("left", "arbitrary")
        view.revoked.assert_called_once()

    def test_one_monitor_required_for_personal_card(self):
        self.settle(saved())
        view = Screens.__new__(Screens)
        view.panel, view.layout = Mock(), self.layout
        laptop, external = Mock(), Mock()
        laptop.get_connector.return_value = "eDP-1"
        view.entered = {laptop}
        self.assertTrue(view.personal())
        view.enter(None, external)
        self.assertFalse(view.personal())
        view.panel.hide_private.assert_called_once()
        view.leave(None, laptop)
        self.assertFalse(view.personal())

    def test_placement_denial_reverts_to_map(self):
        self.settle(saved())
        view = Screens.__new__(Screens)
        view.layout, view.devices = self.layout, {"HDMI-A-1":Mock()}
        view.hint = Mock()
        window = Mock()
        window.is_fullscreen.return_value = False
        view.windows = [window]
        view.window = Mock(return_value=window)
        view.sources = set()
        view.after = lambda interval,fn: fn()
        with patch("desk_screens.Gtk.DrawingArea"):
            view.show_canvas(0)
        window.destroy.assert_called_once()
        self.assertFalse(view.windows)
        self.assertIn("manually", view.hint.set_text.call_args.args[0])

    def test_public_map_and_id_render_without_gtk(self):
        self.settle(saved())
        for number in (None,0,1):
            surface=cairo.ImageSurface(cairo.FORMAT_RGB24,845,330)
            paint(cairo.Context(surface),845,330,self.layout,number,.6)
            self.assertGreater(len(set(bytes(surface.get_data()))),32)


if __name__ == "__main__":
    unittest.main()
