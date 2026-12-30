"""Generated images and landmark sequences only. No real desktop or camera."""
from concurrent.futures import Future
import io
import math
from pathlib import Path
import sys
import time
import unittest
from unittest.mock import Mock, patch
import cairo
import numpy as np

sys.path.insert(0,str(Path(__file__).resolve().parents[1]/"scripts"))
from desk_camera import Camera
from desk_board import draw
from desk_gestures import Hand, OsPointerBridge, Practice, Pointer, Reach, REACH, decode
from desk_hands import Landmarker, FRAME, LocalHands, PREVIEW_SIZE, live_preview
from desk_practice import Gestures


def hand(x=.5,y=.5,pinch=.8,side="Right",wrist=(.5,.8),**kw):
    return Hand(side,(x,y),wrist,pinch,**kw)


def landmarks():
    p = [[.5,.60] for _ in range(21)]
    p[0],p[5],p[17] = [.5,.8],[.45,.6],[.55,.6]
    p[4],p[8] = [.48,.3],[.5,.3]
    return ["Left",.95,p]  # Raw model label for the physical right hand on this camera.


def pose(kind="point", x=.5, y=.5, side="Left"):
    """21 mirrored landmarks in hand coordinates, then translate by the palm centre."""
    pts = [(0,.27),(-.08,.21),(-.12,.13),(-.17,.08),(-.22,.03)]
    for i,dx in enumerate((-.078,0,.068,.125)):
        up = i==0 or kind=="palm" or (i==1 and kind=="two")
        ys = (0,-.125,-.22,-.30+i*.012) if up else (0,-.065,.01,.08)
        pts.extend((dx,z) for z in ys)
    if kind=="pinch":
        pts[4],pts[8] = (-.10,-.14),(-.078,-.14)
    return [side,.83,[[a+x,b+y] for a,b in pts]]


class TrackingTest(unittest.TestCase):
    def setUp(self):
        self.p = Pointer(5)
        self.t = 0
        self.feed(hand())
        self.p.toggle(self.t,5)
        self.feed(hand())

    def feed(self,*hands,dt=.05):
        self.t += dt
        return self.p.feed(hands,self.t,self.t+.01,5)

    def test_pinching_then_releasing_into_two_fingers_clicks_once(self):
        self.feed(hand(.52))
        saved = self.p.point
        self.feed(hand(.54,pinch=.34))
        self.assertEqual(self.feed(hand(.54,two=True)),("select",saved))
        self.feed(hand())
        self.feed(hand(pinch=.28))
        self.assertIsNone(self.feed(hand(),dt=.02))

    def test_scroll_locks_axis_then_resets_for_horizontal_switch(self):
        self.feed(hand(.3,two=True,palm_y=.6))
        kind,dy = self.feed(hand(.3,two=True,palm_y=.54))
        self.assertEqual(kind,"scroll")
        self.assertLess(dy,0)
        self.assertIsNone(self.feed(hand(.6,two=True,palm_y=.54)))
        board = Practice(1)
        old = board.target
        board.scroll(dy)
        self.assertLess(board.target[1],old[1])
        board.select(0,board.target,(800,480))
        self.assertEqual(board.hits,1)
        self.feed(hand())
        self.feed(hand(.3,two=True))
        self.assertEqual(self.feed(hand(.52,two=True)),("switch",1))

    def test_overlay_mirrors_pixels_once_and_annotates_both_hands(self):
        data = np.zeros((480,640,3),np.uint8)
        data[:,0:20,0] = 250
        records = [pose("point",.28),pose("two",.73,side="Right")]
        image = live_preview(data.tobytes(),records,True,"Right","Move",24)
        w,h = PREVIEW_SIZE
        self.assertEqual(image.shape,(h,w,3))
        self.assertEqual(image[h//2,w-3,0],250)
        self.assertEqual(image[h//2,3,0],0)
        for record,tone in zip(records,[(255,75,93),(83,235,205)]):
            x,y = record[2][8]
            self.assertEqual(tuple(image[round(y*(h-1)),round(x*(w-1))]),tone)

    def test_anatomical_labels_leave_pointer_coordinates_alone(self):
        row = landmarks()
        row[2][8] = [.38,.41]
        for original, corrected in [("Left","Right"),("Right","Left")]:
            row[0] = original
            raw, mapped = decode(row),decode(row,swap=True)
            self.assertEqual((raw.side,mapped.side),(original,corrected))
            self.assertEqual(raw.tip,mapped.tip)
            self.assertEqual(raw.pinch,mapped.pinch)

    def test_palm_relative_pinch_quality_and_aspect(self):
        sample = landmarks()
        self.assertAlmostEqual(decode(sample).pinch,.20)
        sample[2][4] = [.5,.34]
        self.assertAlmostEqual(decode(sample).pinch,.30)
        sample[2][4][0] = math.nan
        self.assertIsNone(decode(sample))
        self.assertIsNone(decode(["Left",.2,landmarks()[2]]))

    def test_passive_30_minutes(self):
        p = Pointer(3)
        for i in range(30*60*20):
            h = hand((i%20)/20,pinch=.15 if i%2 else .7,two=i%9==0,palm=i%17==0)
            self.assertIsNone(p.feed([h],i/20,i/20+.02,3))
        self.assertFalse(p.armed)

    def test_50_selections_over_two_boards(self):
        b = Practice(2)
        screens = set()
        for n in range(50):
            screen = n%2
            screens.add(screen)
            for _ in range(6):
                self.assertIsNone(self.feed(hand(*b.target)))
            for ratio in [.23,.31,.4,.27,.51]:
                self.assertIsNone(self.feed(hand(*b.target,pinch=ratio)))
            kind,point = self.feed(hand(*b.target))
            self.assertEqual(kind,"select")
            b.select(screen,point,(1600,900))
            self.assertIsNone(self.feed(hand(*b.target)))
        self.assertEqual((b.attempts,b.hits),(50,50))
        self.assertEqual(screens,{0,1})

    def test_release_required_after_arming(self):
        p = Pointer(5)
        self.p = p
        self.feed(hand(pinch=.1))
        p.toggle(self.t,5)
        self.feed(hand(pinch=.1))
        self.assertIsNone(self.feed(hand()))
        self.assertIsNone(self.feed(hand(pinch=.22)))
        self.assertEqual(self.feed(hand())[0],"select")

    def test_drag_hold_move_and_drop(self):
        self.feed(hand(pinch=.2))
        for i in range(4):
            self.feed(hand(.65,pinch=.2))
            self.assertFalse(self.p.dragging)
        self.feed(hand(.67,pinch=.2),dt=.09)
        self.assertTrue(self.p.dragging)
        self.assertEqual(self.feed(hand(.68))[0],"drop")
        self.assertIsNone(self.feed(hand(.68)))

    def test_stale_release_and_out_of_order(self):
        self.feed(hand(pinch=.1))
        self.assertIsNone(self.p.feed([hand()],self.t-.01,self.t,5))
        self.assertTrue(self.p.down)
        self.assertIsNone(self.feed(hand(),dt=.25))
        self.assertFalse(self.p.armed)
        self.assertFalse(self.p.down)
        self.assertIsNone(self.feed(hand()))
        self.p.toggle(self.t,5)
        self.assertIsNone(self.p.feed([hand()],self.t+.1,self.t+.4,5))
        self.assertFalse(self.p.armed)

    def test_lost_hand_wrist_jump_duplicate_and_layout_change(self):
        for other in ([],[hand(side="Left")],[hand(),hand()],[hand(wrist=(0,.1))]):
            self.feed(hand())
            if not self.p.armed:
                self.p.toggle(self.t,5)
                self.feed(hand())
            self.feed(hand(pinch=.2))
            self.assertIsNone(self.feed(*other))
            self.assertFalse(self.p.armed)
            self.assertIsNone(self.p.down)
        self.feed(hand())
        self.p.toggle(self.t,5)
        self.feed(hand())
        self.feed(hand(pinch=.1))
        self.assertIsNone(self.p.feed([hand()],self.t+.04,self.t+.05,6))
        self.assertFalse(self.p.armed)

    def test_open_palm_cancels_and_pauses(self):
        self.p.pause_delay = .4
        self.feed(hand(pinch=.2))
        for i in range(10):
            self.assertIsNone(self.feed(hand(palm=True)))
        self.assertFalse(self.p.armed)

    def test_screen_sweep_latched(self):
        self.feed(hand(.2,two=True))
        self.assertEqual(self.feed(hand(.44,two=True)),("switch",1))
        self.assertIsNone(self.feed(hand(.70,two=True)))
        self.feed(hand())
        self.feed(hand(.70,two=True))
        self.assertEqual(self.feed(hand(.4,two=True)),("switch",-1))

    def test_zoom_exclusive_to_viewer(self):
        other = hand(.8,side="Left")
        self.feed(hand(.4),other)
        self.assertEqual(self.p.zoom,1)
        self.p = Pointer(5,"Right",True)
        self.feed(hand(.6),other)
        self.p.toggle(self.t,5)
        self.feed(hand(.6),other)
        self.feed(hand(.4),other)
        self.assertAlmostEqual(self.p.zoom,2)
        self.feed(hand())
        self.assertFalse(self.p.armed)

    def test_reach_and_smoothing(self):
        r = Reach([(.2,.25),(.8,.25),(.8,.75),(.2,.75),(.45,.48)])
        self.assertEqual(r.map((.45,.48)),(.5,.5))
        self.assertAlmostEqual(r.map((.2,.25))[0],REACH[0][0])
        self.assertEqual(r.map((1,1)),(1,1))
        with self.assertRaises(ValueError):
            Reach([(.5,.5)]*5)
        self.feed(hand(.506))
        self.assertLess(self.p.point[0],self.p.raw[0])
        self.feed(hand(.8))
        self.assertGreater(self.p.point[0],.78)

    def test_keyboard_scores_and_40px_diameter(self):
        b = Practice(2)
        x,y = b.target
        b.select(0,(x,y),(1000,800),True)
        self.assertEqual((b.attempts,b.hits,b.keys,b.key_hits),(0,0,1,1))
        b.select(1,b.position(1),(1000,800),True)
        self.assertEqual((b.attempts,b.hits,b.keys,b.key_hits),(0,0,2,2))
        b.select(0,(x+.019,y),(1000,800))
        x,y = b.target
        b.select(1,(x+.021,y),(1000,800))
        self.assertEqual((b.attempts,b.hits),(2,1))

    def test_canvas_frames(self):
        board = Practice(2)
        for mode in ("board","calibrate","model","other","keyboard"):
            frame = cairo.ImageSurface(cairo.FORMAT_RGB24,900,420)
            self.p.viewer = mode == "model"
            draw(cairo.Context(frame),900,420,self.p,board,int(mode=="other"),0,
                 [] if mode == "calibrate" else None,mode == "keyboard")
            self.assertGreater(len(set(bytes(frame.get_data()))),32)


class PipelineTest(unittest.TestCase):
    def practice_panel(self):
        from collections import deque
        g = Gestures.__new__(Gestures)
        g.desk = Mock(mode=False, key=None, allowed=True, locked=False, reason="",
                      trial=None, fault="", paused=False, gesture_only=False)
        g.desk.camera.pipe = None
        def start():
            g.desk.gesture_only = g.desk.camera.fast = True
            g.desk.camera.pipe = True
            g.desk.gesture_pending = True
        def confirm():
            g.desk.gesture_pending = False
        g.desk.begin_gesture.side_effect = start
        g.desk.confirm.side_effect = confirm
        g.panel = Mock(control_error=False)
        g.panel.is_active.return_value = True
        g.panel.control.side_effect = lambda f: f()
        g.panel.pages.get_visible_child_name.return_value = "gestures"
        g.panel.presenting.get_active.return_value = False
        g.layout = Mock(screens=[],revision=1)
        g.pointer,g.board = Pointer(1),Practice(1)
        g.active,g.full,g.reaches = 0,{},{}
        g.ages,g.results = deque(),deque()
        g.samples = g.worker = g.future = g.timer = None
        for name in ("views","info","metrics","start","confirm","delay","pool",
                     "image","selector","preview","redraw"):
            setattr(g,name,Mock())
        g.mirror = Mock()
        g.selector.get_selected.return_value = 0
        g.pool.submit.side_effect = lambda *_: Future()
        return g

    @patch("desk_practice.ActionFence")
    @patch("desk_practice.LocalHands")
    @patch("desk_practice.time.monotonic")
    def test_start_tracks_in_panel_then_confirms_and_releases(self, clock, model, fence):
        g = self.practice_panel()
        self.addCleanup(g.stop)
        clock.return_value = 10
        g.begin()
        g.desk.begin_gesture.assert_called_once()
        g.confirm.set_visible.assert_called_with(True)
        g.desk.camera.rgb = (1,10.03,b"rgb")
        clock.return_value = 10.04
        g.future.set_result({"ready":True})
        self.assertTrue(g.tick())
        g.confirm.set_sensitive.assert_called_with(True)
        clock.return_value = 10.06
        g.future.set_result({"hands":[landmarks()],"width":640,"ms":15})
        self.assertTrue(g.tick())
        self.assertEqual(g.pointer.point,(.5,.3))
        self.assertIn("Right hand tracked",g.metrics.set_text.call_args.args[0])
        g.arm()
        self.assertFalse(g.pointer.armed)
        g.confirm_camera()
        self.assertFalse(g.checking_led)
        g.arm()
        self.assertTrue(g.pointer.armed)
        opposite = landmarks()
        opposite[0] = "Right"
        g.stamp = 10.08
        g.consume({"hands":[opposite],"width":640,"ms":16},10.10)
        self.assertIn("Left hand detected",g.metrics.set_text.call_args.args[0])
        self.assertIsNone(g.pointer.point)
        g.begin()
        g.desk.end_gesture.assert_called_once()
        model.return_value.close.assert_called_once()
        self.assertIsNone(g.timer)

    @patch("desk_practice.ActionFence")
    @patch("desk_practice.LocalHands",side_effect=FileNotFoundError)
    def test_start_blocked_by_presentation_or_missing_model(self, model, fence):
        g = self.practice_panel()
        g.panel.presenting.get_active.return_value = True
        g.begin()
        g.desk.begin_gesture.assert_not_called()
        g.panel.presenting.get_active.return_value = False
        g.begin()
        g.desk.end_gesture.assert_called_once()
        self.assertIsNone(g.timer)
        self.assertIn("friday-setup-hands",g.info.set_text.call_args.args[0])

    @patch("desk_practice.ActionFence")
    @patch("desk_practice.LocalHands")
    @patch("desk_practice.time.monotonic")
    def test_idle_session_reacquires_and_can_switch_sides(self,clock,model,fence):
        g = self.practice_panel()
        self.addCleanup(g.stop)
        clock.return_value = 10
        g.begin()
        g.desk.camera.rgb = (1,10.03,b"rgb")
        clock.return_value = 10.04
        g.future.set_result({"ready":True})
        self.assertTrue(g.tick())
        clock.return_value = 3610
        g.desk.camera.rgb = (2,3609.98,b"rgb")
        g.future.set_result({"hands":[],"width":640,"ms":15})
        self.assertTrue(g.tick())
        self.assertTrue(g.checking_led)
        g.confirm_camera()
        self.assertFalse(g.checking_led)
        clock.return_value = 3610.02
        g.future.set_result({"hands":[landmarks()],"width":640,"ms":15})
        self.assertTrue(g.tick())
        self.assertEqual(g.pointer.point,(.5,.3))
        g.swap = Mock()
        g.swap.get_active.return_value = True
        g.selector.get_selected.return_value = 1
        g.hand_changed()
        self.assertEqual(g.pointer.side,"Left")
        self.assertIsNone(g.pointer.point)
        self.assertIsNotNone(g.timer)
        g.desk.end_gesture.assert_not_called()
        model.assert_called_once()

    @patch("desk_practice.ActionFence")
    @patch("desk_practice.LocalHands")
    @patch("desk_practice.time.monotonic")
    def test_hung_inference_restarts_helper_without_reopening_camera(self,clock,model,fence):
        g = self.practice_panel()
        self.addCleanup(g.stop)
        clock.return_value = 1
        g.begin()
        g.desk.camera.rgb = (1,1.03,b"rgb")
        g.future.set_result({"ready":True})
        clock.return_value = 1.04
        self.assertTrue(g.tick())
        g.confirm_camera()
        g.pointer.armed = True
        clock.return_value = 8
        self.assertTrue(g.tick())
        self.assertFalse(g.pointer.armed)
        self.assertIsNone(g.worker)
        clock.return_value = 9
        self.assertTrue(g.tick())
        self.assertEqual(model.call_count,2)
        self.assertIsNotNone(g.worker)
        g.desk.begin_gesture.assert_called_once()
        g.desk.end_gesture.assert_not_called()
        g.stop()
        self.assertIsNone(g.retry_at)

    @patch("desk_practice.ActionFence")
    @patch("desk_practice.LocalHands")
    def test_switch_to_two_hand_viewer_keeps_session(self,model,fence):
        g = self.practice_panel()
        self.addCleanup(g.stop)
        g.studio,g.viewer = Mock(),Mock()
        g.viewer.get_active.return_value = True
        g.begin()
        timer = g.timer
        g.change_viewer()
        self.assertEqual(g.timer,timer)
        self.assertTrue(g.checking_led)
        self.assertTrue(g.pointer.viewer)
        self.assertFalse(g.pointer.armed)
        model.assert_called_with(True)
        g.desk.begin_gesture.assert_called_once()
        g.desk.end_gesture.assert_not_called()

    def test_pipeline_gap_holds_drawing_and_cancels_unfinished_pinch(self):
        g = self.practice_panel()
        g.keyboard,g.accept_after,g.stamp = False,0,1
        g.delay.get_value.return_value = .7
        g.size = lambda:(720,360)
        def sample(*rows):
            g.stamp += .04
            g.consume({"hands":list(rows),"width":640,"ms":22},g.stamp+.02)
        sample(pose())
        g.pointer.toggle(g.stamp+.02,1)
        sample(pose())
        sample(pose("pinch"))
        self.assertIsNotNone(g.pointer.down)
        previous = g.pointer.point
        sample()
        self.assertTrue(g.pointer.armed)
        self.assertEqual(g.pointer.point,previous)
        uncertain = pose(side="Right")
        uncertain[1] = .53
        sample(uncertain)
        self.assertEqual(g.pointer.point,previous)
        self.assertTrue(g.pointer.armed)
        sample(pose())
        self.assertEqual(g.board.attempts,0)
        sample(pose("pinch"))
        sample(pose())
        self.assertEqual(g.board.attempts,1)
        sample(pose("two"))
        sample(pose("two",y=.43))
        self.assertLess(g.board.offset,0)
        for _ in range(8):
            sample()
        self.assertFalse(g.pointer.armed)
        self.assertIsNone(g.pointer.point)

    def test_early_g_uses_next_hand_and_preview_matches_input(self):
        g = self.practice_panel()
        g.worker = Mock()
        g.delay.get_value.return_value = .7
        g.keyboard = False
        with patch("desk_practice.time.monotonic",return_value=3):
            g.arm()
        self.assertTrue(g.waiting_arm)
        g.stamp = 3.04
        frame = (5,g.stamp,b"matching")
        g.pending_preview = frame
        g.desk.camera.rgb = (6,3.06,b"later")
        records = [pose()]
        g.consume({"hands":records,"width":640,"ms":15},3.07)
        self.assertTrue(g.pointer.armed)
        self.assertIsNone(g.pending_preview)
        self.assertEqual(g.preview.call_args.args[:2],(frame,records))
        g.interrupt("Mouse override")
        self.assertFalse(g.pointer.armed)
        self.assertFalse(g.waiting_arm)

    def test_generated_rgb_and_arrival_share_stream(self):
        c = Camera()
        self.addCleanup(c.close)
        c._start(None,True)
        start = time.monotonic()
        frames = set()
        while time.monotonic()-start < 1.25:
            c.poll()
            if c.latest:
                frames.add(c.latest[0])
            time.sleep(.01)
        self.assertGreater(c.sequence,5)
        self.assertTrue(1 <= len(frames) <= 5)
        self.assertEqual(len(c.rgb[2]),FRAME)
        self.assertEqual(len(c.latest[2]),320*240)
        c.close()
        self.assertFalse(c.fast)
        self.assertIsNone(c.rgb)

    def test_adapter_mirrors_and_reduces_resolution_when_slow(self):
        detector = Landmarker.__new__(Landmarker)
        detector.mp = Mock()
        detector.model = Mock()
        detector.model.detect_for_video.return_value.handedness = []
        detector.model.detect_for_video.return_value.hand_landmarks = []
        detector.np, detector.last, detector.small, detector.slow = np,-1,False,0
        rgb = bytearray(FRAME)
        rgb[639*3] = 99
        with patch("desk_hands.time.monotonic",side_effect=[0,.08]*7):
            for i in range(7):
                result = detector.detect(rgb,1)
        self.assertEqual(result["width"],320)
        self.assertEqual(detector.mp.Image.call_args.kwargs["data"][0,0,0],99)
        self.assertEqual(detector.last,1006)

    def test_wire_format_and_short_frame(self):
        client = LocalHands.__new__(LocalHands)
        client.proc = Mock(stdin=io.BytesIO(),stdout=io.BytesIO(b'{"hands":[]}\n'))
        self.assertEqual(client.detect((7,2.5,bytes(FRAME)))["hands"],[])
        self.assertEqual(client.proc.stdin.getvalue(),b"2.5\n"+bytes(FRAME))
        with self.assertRaises(ValueError):
            client.detect((8,2.6,b"short"))

    def test_only_latest_frame_can_be_submitted(self):
        g = Gestures.__new__(Gestures)
        g.fence = Mock()
        g.permitted = Mock(return_value=True)
        g.views,g.mirror,g.full = Mock(),Mock(),{}
        g.pointer = Pointer(1)
        g.layout = Mock(revision=1)
        g.future = Future()
        g.desk = Mock()
        g.worker,g.pool,g.preview,g.consume = Mock(),Mock(),Mock(),Mock()
        g.started = g.last_seen = 10
        g.last_sequence = g.next_frame = 0
        g.stamp = 9.99
        with patch("desk_practice.time.monotonic",return_value=10.1):
            for n in range(3):
                g.desk.camera.rgb = (n+1,10.06,b"rgb")
                self.assertTrue(g.tick())
                g.pool.submit.assert_not_called()
            g.future.set_result({"hands":[]})
            self.assertTrue(g.tick())
            g.pool.submit.assert_called_once_with(g.worker.detect,(3,10.06,b"rgb"))

    def test_stop_focus_and_camera_loss_discard_pending(self):
        for condition in ("stop","focus","camera"):
            g = Gestures.__new__(Gestures)
            g.worker,g.fence,g.desk,g.panel = Mock(),Mock(),Mock(),Mock()
            g.desk.camera.fast = False
            g.pointer = Pointer(1)
            g.layout = Mock(revision=1)
            g.timer = None
            g.future = Future()
            g.started = time.monotonic()
            g.stamp = g.started
            g.stop = Mock()
            g.permitted = Mock(return_value=condition!="focus")
            if condition == "stop":
                g.fence.check.side_effect = RuntimeError()
            self.assertFalse(g.tick())
            g.stop.assert_called_once()

    def test_result_before_arm_never_replayed(self):
        g = Gestures.__new__(Gestures)
        g.accept_after = 3
        g.stamp = 2.99
        g.pointer = Mock()
        g.consume({"hands":[landmarks()]},3.04)
        g.pointer.feed.assert_not_called()

    def test_preview_only_on_unmirrored_personal_panel(self):
        g = Gestures.__new__(Gestures)
        g.image,g.views,g.mirror,g.selector = Mock(),Mock(),Mock(),Mock()
        g.full = {}
        rgb = bytearray(FRAME)
        rgb[-3:] = b"rgb"
        frame = 1,time.monotonic(),rgb
        g.views.personal.return_value = False
        g.preview(frame)
        g.image.set_paintable.assert_called_once_with(None)
        g.views.personal.return_value = True
        g.preview(frame)
        self.assertEqual(g.image.set_paintable.call_args.args[0].get_width(),PREVIEW_SIZE[0])
        g.full = {0:(Mock(),Mock())}
        g.preview(frame)
        g.image.set_paintable.assert_called_with(None)

    def test_rolling_draw_latency_once_per_displayed_result(self):
        from collections import deque
        g = Gestures.__new__(Gestures)
        g.pointer = Pointer(1)
        g.board = Practice(2)
        g.active,g.keyboard,g.drawn,g.samples = 0,False,None,None
        g.delay,g.metrics,g.redraw = Mock(),Mock(),Mock()
        g.layout = Mock(revision=1)
        g.ages,g.results = deque(),deque()
        g.full = {0:(Mock(),Mock())}
        g.accept_after,g.stamp = 1,2
        g.consume({"hands":[landmarks()],"width":640,"ms":15},2.02)
        frame = cairo.ImageSurface(cairo.FORMAT_RGB24,720,350)
        ctx = cairo.Context(frame)
        with patch("desk_practice.time.monotonic",return_value=2.06):
            g.paint(ctx,720,350,0,False)
            g.paint(ctx,720,350,1)
            self.assertFalse(g.ages)
            g.paint(ctx,720,350,0)
            g.paint(ctx,720,350,0)
        self.assertEqual(len(g.ages),1)
        self.assertAlmostEqual(g.ages[0],60)

    def test_os_pointer_bridge_moves_clicks_drags_and_releases_on_close(self):
        portal = Mock()
        portal.open.return_value = {"eDP-1": {"stream_path": 77, "logical_w": 1536, "logical_h": 864}}
        bridge = OsPointerBridge(portal_factory=lambda _check: portal)
        bridge.open([{"connector": "eDP-1", "logical_w": 1536, "logical_h": 864}], lambda: None)
        bridge.move("eDP-1", (0.5, 0.25))
        stream, mx, my = portal.move.call_args.args
        self.assertEqual(stream, 77)
        self.assertAlmostEqual(mx, 0.5 * 1535)
        self.assertAlmostEqual(my, 0.25 * 863)
        bridge.set_drag(True)
        portal.send.assert_called_with("button", OsPointerBridge.BTN_LEFT, True)
        bridge.scroll(0.03)
        portal.scroll.assert_called_with(1)
        bridge.close()
        portal.send.assert_called_with("button", OsPointerBridge.BTN_LEFT, False)
        portal.close.assert_called_once()
        self.assertFalse(bridge.active)

    def test_auto_rearms_after_brief_hand_loss_but_not_after_palm_pause(self):
        g = self.practice_panel()
        g.worker = Mock()
        g.timer = 1
        g.keyboard = False
        g.delay.get_value.return_value = .7
        g.layout.screens = []
        g.stamp = 5.0
        with patch("desk_practice.time.monotonic", return_value=5.0):
            g.accept_after = 0
            g.arm()
        g.stamp = 5.02
        g.consume({"hands": [pose()], "width": 640, "ms": 15}, 5.03)
        self.assertTrue(g.pointer.armed)
        # Brief loss disarms safely for zero stale clicks, then auto-rearms when hand returns.
        g.stamp = 5.40
        g.consume({"hands": [], "width": 640, "ms": 15}, 5.45)
        self.assertFalse(g.pointer.armed)
        self.assertTrue(g.waiting_arm)
        g.stamp = 5.50
        g.consume({"hands": [pose()], "width": 640, "ms": 15}, 5.52)
        self.assertTrue(g.pointer.armed)
        # Deliberate open palm pause keeps gestures paused instead of auto-rearming.
        for dt in range(10):
            g.stamp += .10
            g.consume({"hands": [pose("palm")], "width": 640, "ms": 15}, g.stamp + .02)
        self.assertFalse(g.pointer.armed)
        self.assertFalse(g.user_armed)
        self.assertFalse(g.waiting_arm)
