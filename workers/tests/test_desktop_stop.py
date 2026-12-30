"""Local Stop races tested without a desktop, a model, or a coordinator."""
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from clients.linux.scripts.desk_safety import checkpoint
from workers.jobs import vision_desktop_agent as worker


class LocalStopTest(unittest.TestCase):
    def test_cancel_during_model_request(self):
        def late_response(*args):
            checkpoint("Suspending", True)
            checkpoint("Session ready", False)
            return {"action": "click", "x": 10, "y": 20}

        backend = Mock()
        backend.capture_frame.return_value = (b"generated", 20, 20)
        with (tempfile.TemporaryDirectory() as tmp,
              patch.dict(os.environ, XDG_STATE_HOME=tmp, FRIDAY_PROFILE_DIR=tmp, GEMINI_CHAT_KEY="fake"),
              patch.object(worker, "_ensure_display_env"),
              patch.object(worker, "_push_frame_async"),
              patch.object(worker, "coord_request", side_effect=lambda *a: {"state": "running"} if a[3].endswith("checkpoint") else {"state": "automated"}) as status,
              patch.object(worker, "create_desktop_backend", return_value=backend),
              patch.object(worker, "collect_atspi_context", return_value=("mock", [])),
              patch.object(worker, "ask_gemini_vision", side_effect=late_response)):
            worker.run_agent("", "", "synthetic", "test")
            backend.click_norm.assert_not_called()
            backend.close.assert_called_once()
            self.assertEqual(status.call_args.args[-1]["state"], "cancelled")


    def test_layout_replaced_before_click(self):
        controller = worker.MutterDesktopController.__new__(worker.MutterDesktopController)
        controller.display_config = Mock()
        controller.display_serial = 10
        controller.display_config.GetCurrentState.return_value = (11, [], [], {})
        controller.move_norm = Mock()
        controller.held = Mock()
        with self.assertRaises(worker.LocalStop):
            controller.click_norm(.1, .9)
        controller.held.chord.assert_not_called()

    def test_unavailable_compositor_does_not_fall_back_to_virtual_input(self):
        with patch.object(worker,"MutterDesktopController",side_effect=RuntimeError("unavailable")):
            with self.assertRaises(worker.LocalStop):
                worker.create_desktop_backend()
        self.assertFalse(hasattr(worker,"VirtualDesktopInput"))

    def test_missing_monitor_stream_cannot_wait_forever(self):
        # The new portal obtains stream IDs from a bounded Request.Response.
        portal = worker.Portal.__new__(worker.Portal)
        portal.bus = Mock()
        portal.bus.get_unique_name.return_value = ":1.12"
        portal.dispatch = Mock()
        method = Mock(return_value="/org/freedesktop/portal/desktop/request/1_12/fridayabc")
        with patch("secrets.token_hex",return_value="abc"),patch("time.monotonic",side_effect=[0,61]):
            with self.assertRaisesRegex(worker.LocalStop,"timeout"):
                portal._request(method)
        portal.bus.get_object.return_value.Close.assert_called_once()
        portal.bus.add_signal_receiver.return_value.remove.assert_called_once()
