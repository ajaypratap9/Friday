"""Tests for cross-OS friday_agent.py and friday_pc_agent.py command & task protocols."""
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT / "internal" / "httpapi" / "agent_dist"))
sys.path.insert(0, str(ROOT / "clients" / "linux" / "scripts"))

import friday_agent  # noqa: E402
import friday_pc_agent  # noqa: E402


class CrossOSAgentTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.agent = friday_agent.FridayAgent(
            "https://43.204.217.190:18443",
            "tok",
            "linux-testbox",
            "Test Box",
            Path(self.tmp.name),
        )

    def test_open_app_rejects_shell_metacharacters(self):
        ok, msg = friday_agent.open_application("firefox; rm -rf /")
        self.assertFalse(ok)
        self.assertIn("invalid", msg)
        ok_pc, _ = friday_pc_agent._safe_open_app("bad | cmd")
        self.assertFalse(ok_pc)

    def test_poll_tasks_uses_exact_claim_and_receipt_schema(self):
        calls = []

        def fake_api(method, path, body=None, timeout=10):
            calls.append((method, path, body))
            if path == "/v1/steps/claim":
                return 200, {
                    "task_id": "tsk-123",
                    "step": "execute",
                    "generation": 4,
                    "operation_key": "opk-9",
                    "operation": "open_url",
                    "payload": '{"prompt":"open https://example.com"}',
                }
            return 200, {"status": "recorded"}

        self.agent.api_json = fake_api
        with patch("friday_agent.webbrowser.open") as wb:
            ran = self.agent.poll_tasks_once()
        self.assertEqual(ran, 1)
        wb.assert_called_once_with("https://example.com")
        claim_method, claim_path, claim_body = calls[0]
        self.assertEqual((claim_method, claim_path), ("POST", "/v1/steps/claim"))
        self.assertEqual(claim_body["worker"], "linux-testbox")
        self.assertEqual(claim_body["target"], "linux-testbox")

        rec_method, rec_path, rec_body = calls[1]
        self.assertEqual((rec_method, rec_path), ("POST", "/v1/steps/tsk-123/execute/receipt"))
        self.assertEqual(rec_body["generation"], 4)
        self.assertEqual(rec_body["operation_key"], "opk-9")
        self.assertEqual(rec_body["result"], "succeeded")

    def test_commands_and_summary(self):
        self.agent.api_json = lambda *a, **kw: (200, {})
        st, res = self.agent.handle_command({"command": "wake_word_off"})
        self.assertEqual((st, res["wake_enabled"]), ("succeeded", False))
        st, res = self.agent.handle_command({"command": "wake_word_toggle"})
        self.assertEqual((st, res["wake_enabled"]), ("succeeded", True))
        st, _ = self.agent.handle_command({"command": "open_url", "args": {"url": "javascript:alert(1)"}})
        self.assertEqual(st, "failed")
        summary = friday_pc_agent._pc_summary(True, False)
        self.assertEqual(summary["os"], "linux")
        self.assertIn("agent_version", summary)


if __name__ == "__main__":
    unittest.main()
