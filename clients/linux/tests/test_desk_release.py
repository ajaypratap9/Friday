import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
import desk_release as release


class ReleaseTest(unittest.TestCase):
    def test_voice_aggregates_only_allowlisted_counters(self):
        rows = [f"I/FridayVoice( 42): mic_first_ms={n}" for n in range(1, 21)]
        rows.extend(["I/FridayVoice: transcript=private", "E/Other: first_upload_ms=10",
                     "I/FridayVoice: reply_audio_ms=-1", "ready_ms=125",
                     "I/FridayVoice: upload_drops=0"])
        stats = release.voice_log(rows)
        self.assertEqual(stats["mic_first_ms"], dict(n=20, p50=10, p95=19))
        self.assertEqual(set(stats), {"mic_first_ms", "ready_ms", "upload_drops"})
        self.assertNotIn("private", json.dumps(stats))

    def test_counter_gaps_and_reused_pid_do_not_pass_silently(self):
        with patch.object(release, "proc_counters", side_effect=[(8, 2, 10), (8, 3, 22), (19, 5, 32)]), \
             patch.object(release, "battery_watts", return_value=None), \
             patch.object(release.time, "sleep"), \
             patch.object(release.time, "monotonic", side_effect=[0, 0, 0, 4, 4, 4, 5, 5]):
            observed = release.watch(1, 10, 1)
        self.assertEqual(observed["outcome"], "pid_replaced")
        self.assertEqual(observed["gaps"], 1)
        self.assertEqual(observed["peak_rss_kib"], 22)
        self.assertEqual(observed["cpu_percent_one_core"]["p50"], 25)
        self.assertEqual(observed["battery_discharge_w"]["n"], 0)

    def test_power_measurement_requires_discharge(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            battery = root / "BAT0"
            battery.mkdir()
            (battery / "power_now").write_text("12300000")
            (battery / "status").write_text("Charging")
            self.assertIsNone(release.battery_watts(root))
            (battery / "status").write_text("Discharging")
            self.assertEqual(release.battery_watts(root), 12.3)

    def test_anonymous_layout(self):
        screen = dict(logical_w=1280, logical_h=720, outputs=["private", "other"], scale=1,
                      primary=True, connector="private")
        with patch.object(release, "probe", return_value={
                "logical": [screen], "camera_disabled": None, "session": "wayland",
                "cameras": [{"address": "private"}], "baseline": {}}):
            report = release.inventory()
        self.assertEqual(report["layout"][0]["outputs"], 2)
        self.assertNotIn("private", json.dumps(report))
        self.assertEqual(report["cameras_visible"], 1)
