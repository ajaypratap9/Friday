"""Use memory-backed settings, temporary preferences and generated camera data only."""
import os
from pathlib import Path
import struct
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from desk_camera import Camera, CameraError, OpenWatch, can_stream
from desk_mode import DeskMode
from desk_power import Awake, Session, power_issue
from desk_safety import ActionFence, LocalStop, stop_file
from gi.repository import Gio, GLib


class Sensor:
    pipe = latest = None
    path = "synthetic"
    fast = False
    starts = 0
    busy = False
    latency_ms = 10

    def start(self, fast=False):
        self.fast = fast
        self.starts += 1
        if self.busy:
            raise CameraError("Camera busy")
        self.pipe = True

    def poll(self):
        self.latest = (1, 0, b"NOT_FOR_STORAGE")

    def close(self):
        self.pipe = self.latest = None
        self.fast = False


class Host:
    issue = ""
    locked = False
    permission = True

    def status(self):
        return self.issue, self.locked, self.permission

    def close(self):
        pass


class TestDeskMode(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        env = patch.dict(os.environ, XDG_STATE_HOME=tmp.name, XDG_CONFIG_HOME=tmp.name,
                         FRIDAY_PROFILE_DIR=str(self.root / "profile"))
        env.start()
        self.addCleanup(env.stop)
        self.config = Gio.Settings.new_with_backend(
            "org.gnome.settings-daemon.plugins.power", Gio.memory_settings_backend_new())
        self.now = 0
        self.host = Host()
        self.device = "test_camera"
        self.restart()

    def restart(self):
        if hasattr(self, "desk"):
            self.desk.close()
        self.desk = DeskMode(Sensor(), Awake(self.config), self.host,
                             lambda: self.now, lambda: self.device)
        self.addCleanup(self.desk.close)
        self.desk.tick()

    def enable(self, locked=False):
        self.desk.configure(True, True, locked)
        self.desk.test_led()
        self.desk.tick()
        self.desk.confirm()
        self.assertEqual(self.desk.key, self.device)

    def test_no_implicit_camera_and_single_owner(self):
        self.assertFalse(self.desk.mode)
        self.desk.configure(True, False, False)
        self.assertEqual(self.desk.camera.starts, 0)
        self.assertTrue((self.root / "autostart/friday-desk.desktop").is_file())
        with self.assertRaises(BlockingIOError):
            DeskMode()
        self.desk.configure(False, False, False)
        self.assertFalse((self.root / "autostart/friday-desk.desktop").exists())

    def test_no_camera_if_session_unavailable(self):
        self.enable()
        with patch.object(self.host, "status", side_effect=OSError("no bus")):
            self.desk.refresh()
        self.assertFalse(self.desk.power.active)
        self.assertIsNone(self.desk.camera.latest)
        self.assertIn("logind", self.desk.status())
        with self.assertRaises(LocalStop):
            ActionFence()

    def test_ac_blank_idle_uses_no_input(self):
        self.enable()
        before = ActionFence()
        self.now = 7200
        self.desk.tick()
        self.assertTrue(self.desk.power.active)
        self.assertEqual(self.desk.camera.starts, 1)
        before.check()

    def test_led_timeout_and_restart(self):
        self.desk.configure(True, False, False)
        self.desk.test_led()
        self.desk.confirm()  # cannot confirm before a frame
        self.assertIsNone(self.desk.key)
        self.now = 11
        self.desk.tick()
        self.assertIsNone(self.desk.camera.pipe)
        self.restart()
        self.assertEqual(self.desk.camera.starts, 0)

    def test_off_persistent_and_frames_never_saved(self):
        self.enable()
        self.restart()
        self.assertIsNotNone(self.desk.camera.latest)
        self.desk.camera_off()
        self.assertIsNone(self.desk.camera.latest)
        self.restart()
        self.assertEqual(self.desk.camera.starts, 0)
        for path in self.root.rglob("*"):
            if path.is_file():
                self.assertNotIn(b"NOT_FOR_STORAGE", path.read_bytes())

    def test_call_busy_permission_and_hotplug(self):
        self.enable()
        c = self.desk.camera
        self.desk.pause_call()
        self.assertIsNone(c.latest)
        c.busy = True
        self.desk.retry()
        for _ in range(10):
            self.desk.refresh()
        self.assertEqual(c.starts, 2)
        self.assertIn("busy", self.desk.status())
        c.busy = False
        self.desk.retry()
        self.assertTrue(c.pipe)
        self.host.permission = False
        self.desk.refresh()
        self.assertIsNone(c.pipe)
        self.device = "replacement"
        self.host.permission = True
        self.desk.refresh()
        self.assertIsNone(c.pipe)
        self.assertIn("changed", self.desk.status())

    def test_stop_is_separate(self):
        self.enable()
        old = ActionFence()
        self.desk.stop()
        with self.assertRaises(LocalStop):
            old.check()
        self.assertTrue(self.desk.camera.pipe)
        newer = ActionFence()
        stop_file().parent.mkdir()
        stop_file().write_text('{"generation":2}')
        with self.assertRaises(LocalStop):
            newer.check()

    def test_lock_no_reopen_and_no_replay(self):
        self.enable(locked=True)
        job = ActionFence()
        self.host.locked = True
        self.desk.refresh()
        self.assertTrue(self.desk.camera.pipe)
        with self.assertRaises(LocalStop):
            ActionFence()
        self.desk.on_sleep(True)
        self.assertIsNone(self.desk.camera.latest)
        self.assertFalse(self.desk.power.active)
        self.desk.on_sleep(False)
        self.desk.tick()
        self.assertIsNone(self.desk.camera.pipe)
        self.host.locked = False
        self.desk.refresh()
        self.assertTrue(self.desk.camera.pipe)
        with self.assertRaises(LocalStop):
            job.check()
        self.assertEqual(self.desk.camera.starts, 2)

    def test_default_lock_unplug_critical_and_lid(self):
        self.enable()
        self.host.locked = True
        self.desk.refresh()
        self.assertIsNone(self.desk.camera.pipe)
        self.host.locked = False
        for reason in ("AC disconnected", "Critical battery", "Lid closed"):
            self.host.issue = reason
            self.desk.refresh()
            self.assertIsNone(self.desk.camera.pipe)
            self.assertFalse(self.desk.power.active)
            self.host.issue = ""
            self.desk.refresh()
            self.assertTrue(self.desk.power.active)
            self.assertTrue(self.desk.camera.pipe)

    def test_ac_restore_and_crash_recovery(self):
        awake = self.desk.power
        battery = "sleep-inactive-battery-timeout"
        self.config.set_int(battery, 222)
        awake.apply(True)
        self.assertEqual(self.config.get_int(awake.key), 0)
        Awake(self.config).apply(False)
        self.assertIsNone(self.config.get_user_value(awake.key))
        self.assertEqual(self.config.get_int(battery), 222)
        self.config.set_int(awake.key, 731)
        other = Awake(self.config)
        other.apply(True)
        Awake(self.config).apply(False)
        self.assertEqual(self.config.get_int(awake.key), 731)

    def test_user_change_wins(self):
        awake = self.desk.power
        awake.apply(True)
        self.config.set_int(awake.key, 333)
        awake.apply(True)
        awake.apply(False)
        self.assertEqual(self.config.get_int(awake.key), 333)

    def test_power_files(self):
        ac = self.root / "power_supply/AC"
        ac.mkdir(parents=True)
        (ac / "type").write_text("Mains")
        (ac / "online").write_text("1")
        lid = self.root / "lid/LID"
        lid.mkdir(parents=True)
        (lid / "state").write_text("state: open")
        check = lambda: power_issue(self.root, lid.parent)
        self.assertFalse(check())
        (lid / "state").write_text("state: closed")
        self.assertIn("Lid", check())
        (ac / "online").write_text("0")
        self.assertIn("AC", check())

    def test_sleep_delay_released_after_checkpoint(self):
        session = Session.__new__(Session)
        before = []
        session.delay, wr = os.pipe()
        self.addCleanup(os.close, wr)
        session.on_sleep = lambda active: before.append((active, session.delay is not None))
        session._prepare(None, "", "", "", "", GLib.Variant("(b)", (True,)))
        self.assertEqual(before, [(True, True)])
        self.assertIsNone(session.delay)

    def test_open_watch(self):
        path = self.root / "node"
        path.touch()
        watch = OpenWatch(path)
        self.addCleanup(watch.close)
        self.assertFalse(watch.changed())
        path.read_bytes()
        self.assertTrue(watch.changed())

    def test_metadata_sibling(self):
        caps = bytearray(104)
        struct.pack_into("=II", caps, 84, 0x84000001, 0x04800000)
        self.assertFalse(can_stream(caps))
        struct.pack_into("=I", caps, 88, 0x04000001)
        self.assertTrue(can_stream(caps))

    def test_temporary_tracking_from_fresh_install(self):
        d = self.desk
        d.begin_gesture()
        self.assertTrue(d.gesture_only and d.camera.fast)
        self.assertFalse(d.mode or d.power.active)
        d.confirm()
        self.assertTrue(d.gesture_pending)  # No frame yet.
        self.now += 3600
        d.tick()
        self.assertTrue(d.gesture_pending and d.camera.fast)
        self.assertIsNone(d.trial)
        d.tick()
        d.confirm()
        self.assertIsNone(d.trial)
        self.assertIsNone(d.key)
        self.assertFalse(d.gesture_pending)
        self.assertEqual(d.camera.starts, 1)
        d.end_gesture()
        self.assertIsNone(d.camera.pipe)
        self.assertIsNone(d.camera.latest)
        self.assertFalse(d.config.exists() or d.approval.exists())
        self.assertFalse((self.root / "autostart/friday-desk.desktop").exists())
        self.restart()
        self.assertEqual(self.desk.camera.starts, 0)

    def test_temporary_camera_timeout_busy_retry_and_replacement(self):
        d = self.desk
        d.camera.busy = True
        d.begin_gesture()
        self.assertIn("busy", d.fault)
        self.assertIsNone(d.camera.pipe)
        d.camera.busy = False
        d.begin_gesture(sketch=True)
        self.now += 11
        d.tick()
        self.assertIn("timed out", d.fault)
        self.assertIsNone(d.camera.pipe)
        d.begin_gesture()
        d.tick()
        self.device = "different"
        d.confirm()
        self.assertIsNone(d.camera.pipe)
        self.assertFalse(d.approval.exists())

    def test_temporary_tracking_respects_session_changes(self):
        d = self.desk
        for prop, value in (("permission",False),("locked",True),("issue","AC disconnected or unknown")):
            with self.subTest(prop=prop), patch.object(self.host,prop,value):
                d.begin_gesture()
                self.assertIsNone(d.camera.pipe)
            d.begin_gesture()
            d.tick()
            d.confirm()
            self.assertTrue(d.camera.fast)
            with patch.object(self.host,prop,value):
                self.now += 1
                d.tick()
                self.assertIsNone(d.camera.pipe)
            self.now += 1
            d.tick()
            self.assertIsNone(d.camera.pipe)
        d.begin_gesture()
        d.on_sleep(True)
        d.on_sleep(False)
        d.tick()
        self.assertIsNone(d.camera.pipe)

    def test_gesture_borrows_approved_camera_and_respects_call_pause(self):
        self.enable()
        d = self.desk
        d.begin_gesture()
        self.assertTrue(d.camera.fast)
        self.assertFalse(d.gesture_only)
        self.assertIsNone(d.trial)
        d.end_gesture()
        self.assertTrue(d.camera.pipe)
        self.assertFalse(d.camera.fast)
        self.assertEqual(d.approval.read_text(),self.device)
        d.pause_call()
        d.begin_gesture()
        self.assertIsNone(d.camera.pipe)

    def test_gesture_rate_respects_led_call_and_lock(self):
        d = self.desk
        camera = d.camera
        d.configure(True,False,True)
        d.test_led()
        d.gesture_rate(True)
        self.assertFalse(camera.fast)
        d.tick()
        d.confirm()
        d.gesture_rate(True)
        self.assertTrue(camera.fast)
        d.gesture_rate(False)
        self.assertFalse(camera.fast)
        self.assertTrue(camera.pipe)
        d.gesture_rate(True)
        self.host.locked = True
        d.gesture_rate(False)
        self.assertIsNone(camera.pipe)
        starts = camera.starts
        d.gesture_rate(True)
        self.assertEqual(camera.starts,starts)
        self.host.locked = False
        d.refresh()
        self.assertFalse(camera.fast)
        d.pause_call()
        d.gesture_rate(True)
        self.assertIsNone(camera.pipe)

    def test_generated_pipeline(self):
        camera = Camera()
        self.addCleanup(camera.close)
        camera._start(None)
        start = time.monotonic()
        while time.monotonic() - start < 2.5:
            camera.poll()
            time.sleep(0.05)
        self.assertTrue(5 <= camera.sequence <= 10, camera.sequence)
        self.assertEqual(len(camera.latest[2]), 320 * 240)
        camera.close()
        self.assertIsNone(camera.latest)
