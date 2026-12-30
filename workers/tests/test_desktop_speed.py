"""Single-app fast path. Does not grant permissions or launch real apps."""
import os
import sys
from pathlib import Path
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from workers.jobs import vision_desktop_agent as worker


class LaunchTests(unittest.TestCase):
    def setUp(self):
        self.app = Mock(id="example.Writer.desktop", names={"writer"}, local_only=False)
        self.app.name = "Writer"
        self.backend = Mock()
        self.backend.guard.target.app = "Files"
        self.backend.guard.inspect.return_value.app = "Writer"
        self.events = []

    def run_command(self, cursor=0):
        def coord(_addr, _tok, _method, path, data):
            self.assertTrue(path.endswith("/checkpoint"))
            self.events.append(data["op"])
            return dict(state="running", cursor=cursor, history=["1. open_app example.Writer.desktop"] if cursor else [])
        with (patch.dict(os.environ, GEMINI_CHAT_KEY="", GEMINI_PLAN_KEY="", GEMINI_LIVE_KEY=""),
              patch.object(worker, "catalogue", return_value=[self.app]),
              patch.object(worker, "coord_request", side_effect=coord),
              patch.object(worker, "create_desktop_backend", return_value=self.backend),
              patch.object(worker, "ask_gemini_vision") as model):
            worker._run_active("", "", "fixture", "mere PC par Writer kholo")
            model.assert_not_called()
            self.backend.capture_frame.assert_not_called()

    def test_verified_launch(self):
        self.run_command()
        self.assertEqual(self.events, ["read","begin","commit","succeeded"])
        self.app.launch.assert_called_once()
        self.backend.check_target.assert_called()

    def test_recovery_rechecks_foreground_without_relaunch(self):
        self.run_command(1)
        self.app.launch.assert_not_called()
        self.assertEqual(self.events, ["read","succeeded"])

    def test_ambiguous_compound_and_private_are_never_fast_launched(self):
        with patch.object(worker, "catalogue", return_value=[self.app]):
            for text in ["Writer mat kholo", "open Writer and save", "open Writ", "open Writer;rm", "explain open Writer"]:
                self.assertIsNone(worker.direct_app(text))
            self.app.local_only = True
            self.assertIsNone(worker.direct_app("open Writer"))
