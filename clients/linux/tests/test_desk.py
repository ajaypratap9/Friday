import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from desk_probe import parse_layout, probe, describe
from desk_baseline import synthetic_drill, Timings


def fixture(mirror=False):
    a = ("HDMI-1", "test", "screen", "private-id")
    b = ("eDP-1", "test", "screen", "private-id")
    def display(spec, w, h):
        return spec, [(1, w, h, 60, 1, [], {"is-current": True})], {}
    logical = [(0, 0, 1, 0, True, [a, b], {})] if mirror else [
        (0, 0, 1, 0, False, [a], {}), (1600, 119, 1.25, 0, True, [b], {})]
    return 42, [display(a, 1600, 900), display(b, 1920, 1080)], logical, {}


class DeskTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)

    def check_desk(self, screens=None):
        with patch("subprocess.run", side_effect=AssertionError("unexpected command")):
            clock = iter([10, 10.125])
            return probe(self.root, self.root / "dev", lambda *args: None,
                         lambda: screens, clock.__next__, self.root / "pcm")

    def test_no_compositor(self):
        result = self.check_desk()
        self.assertIsNone(result["logical"])
        self.assertIsNone(result["physical"])
        self.assertIsNone(result["power"]["ac"])
        self.assertIsNone(result["locked"])
        self.assertIn("GNOME", describe(result))
        self.assertEqual(result["baseline"]["wall_ms"], 125)

    def test_session_policy_is_separate_from_current_state(self):
        settings = {"LockedHint": "no", "IdleHint": "yes", "idle-delay": "uint32 300",
                    "disable-camera": "true", "lock-enabled": "true"}
        def session(*args):
            if args[0] == "wpctl":
                return "default route"
            key = args[-2] if args[0] == "loginctl" else args[-1]
            return settings.get(key)
        result = probe(self.root, self.root / "dev", session, lambda: parse_layout(fixture()),
                       pcm=self.root / "pcm")
        self.assertEqual(result["locked"], "no")
        self.assertEqual(result["idle"], "yes")
        self.assertEqual(result["power"]["lock_enabled"], "true")
        self.assertEqual(result["power"]["idle_delay_s"], "300")
        self.assertEqual(result["camera_disabled"], "true")
        self.assertIsNone(result["capture_device"])
        self.assertEqual(result["audio"]["microphone"], "default route")
        self.assertEqual(result["compositor_access"], "available")

    def test_extended_rotation_and_scale(self):
        config = fixture()
        layout = parse_layout(config)
        self.assertEqual((layout[1]["lx"], layout[1]["ly"]), (1600, 119))
        self.assertEqual((layout[1]["logical_w"], layout[1]["logical_h"]), (1536, 864))
        self.assertNotIn("private-id", json.dumps(layout))
        config[2][1] = (*config[2][1][:3], 1, *config[2][1][4:])
        self.assertEqual(parse_layout(config)[1]["logical_w"], 864)

    def test_connected_but_disabled(self):
        for conn in ("eDP-1", "HDMI-A-1"):
            d = self.root / "drm" / ("card0-" + conn)
            d.mkdir(parents=True)
            (d / "status").write_text("connected")
            (d / "enabled").write_text("disabled")
        self.assertIn("2 connected   /   0 enabled outputs   /   unknown logical", describe(self.check_desk()))

    def test_mirror_and_unplug(self):
        for conn in ("eDP-1", "HDMI-A-1"):
            d = self.root / "drm" / ("card0-" + conn)
            d.mkdir(parents=True)
            (d / "status").write_text("connected")
            (d / "enabled").write_text("enabled")
        result = self.check_desk(parse_layout(fixture(True)))
        self.assertIn("2 enabled outputs   /   1 logical", describe(result))
        (d / "status").write_text("disconnected")
        (d / "enabled").write_text("disabled")
        result = self.check_desk(parse_layout(fixture())[1:])
        self.assertIn("1 enabled output   /   1 logical screen", describe(result))

    def test_no_guess_on_missing_mode(self):
        state = fixture()
        state[1].clear()
        with self.assertRaises(ValueError):
            parse_layout(state)

    def test_video_nodes_group_by_device_not_name(self):
        for i in range(3):
            node = self.root / "video4linux" / f"video{i}"
            node.mkdir(parents=True)
            (node / "name").write_text("HP HD Camera")
            (node / "index").write_text(str(i % 2))
            (node / "device").symlink_to(self.root / f"usb{i//2}")
        result = self.check_desk()
        self.assertEqual([len(c["nodes"]) for c in result["cameras"]], [2, 1])
        self.assertIsNone(result["capture_device"])
        self.assertIsNone(result["baseline"]["camera_first_frame_ms"])
        self.assertEqual(result["cameras"][0]["candidate"], "video0")

    def test_baseline(self):
        report = synthetic_drill()
        self.assertEqual(report["worker_failures"], 1)
        self.assertEqual(report["worker_results"], 30)
        self.assertEqual(report["camera_first_frame"]["p95_ms"], 48)
        self.assertEqual(report["browser_action"]["p50_ms"], 88)
        self.assertIsNone(Timings().report()["browser_action"]["p95_ms"])
