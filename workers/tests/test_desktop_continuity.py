"""Drive the real vision loop without a portal, key, network, or input device."""
import os
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from workers.jobs import vision_desktop_agent as worker


class DesktopContinuity(unittest.TestCase):
    def test_resume_without_repeating_inputs(self):
        class Restart(BaseException):
            pass

        backend = Mock()
        backend.capture_frame.return_value = (b"generated", 40, 40)
        saved = []
        receipts = []
        pending = None

        def request(_url, _token, method, path, data=None):
            nonlocal pending
            if path.endswith("checkpoint"):
                if data["op"] == "begin":
                    self.assertIsNone(pending)
                    pending = data["index"]
                    self.assertEqual(pending, len(saved) + 1)
                if data["op"] == "commit":
                    self.assertEqual(pending, data["index"])
                    saved.append(data["action"])
                    pending = None
                    if len(saved) == 17:
                        raise Restart()
                return {"state": "running", "cursor": len(saved), "history": saved.copy()}
            if path.endswith("worker-status"):
                receipts.append(data)
            return {"state": "automated"}

        def model(*args):
            step = args[5]
            if step == 36:
                return {"action": "done", "summary": "35 keys"}
            if step > 36:
                raise Restart()
            return {"action": "key", "key": str(step)}

        with (patch.dict(os.environ, GEMINI_CHAT_KEY="fake"),
              patch.object(worker, "_ensure_display_env"),
              patch.object(worker, "check_local_stop"),
              patch.object(worker, "_push_frame_async"),
              patch.object(worker.time, "sleep"),
              patch.object(worker, "coord_request", side_effect=request),
              patch.object(worker, "create_desktop_backend", return_value=backend),
              patch.object(worker, "collect_atspi_context", return_value=("mock", [])),
              patch.object(worker, "ask_gemini_vision", side_effect=model),
              patch.object(worker, "verify_desktop_goal", return_value=(True, "35 visible"))):
            with self.assertRaises(Restart):
                worker._run_active("", "", "synthetic", "test")
            worker._run_active("", "", "synthetic", "test")
        self.assertEqual([c.args[0] for c in backend.press_key.call_args_list],
                         [str(i) for i in range(1, 36)])
        self.assertEqual(len(receipts), 1)
        self.assertEqual(receipts[0]["state"], "succeeded")
        self.assertEqual(receipts[0]["evidence"], "35 visible")
        self.assertEqual(backend.close.call_count, 2)
