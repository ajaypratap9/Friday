"""Synthetic checks only. No display, clipboard or desktop backend."""
import sys
from pathlib import Path
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from workers.jobs.vision_desktop_agent import check_window, field_label, PrivateDesktop, public_goal


class DesktopPrivacyTest(unittest.TestCase):
    def test_no_private_desktop_frames(self):
        for app, title in [("", ""), ("Firefox", "Example"), ("Brave Browser", "Page"),
                           ("Settings", "Sign in"), ("Keyring", "Enter password")]:
            with self.assertRaises(PrivateDesktop):
                check_window(app, title)
        check_window("Calculator", "Calculator")

    def test_credentials(self):
        with self.assertRaises(PrivateDesktop):
            public_goal("password is CANARY")
        self.assertNotIn("CANARY", public_goal("open https://example.org/?token=CANARY"))

    def test_fields(self):
        for role, name in [("password text", "CANARY"), ("entry", "OTP"), ("text", "API Key")]:
            with self.assertRaises(PrivateDesktop):
                field_label(role, name, True)
        self.assertEqual(field_label("entry", "CANARY", False), "field")
        self.assertEqual(field_label("custom widget", "CANARY", True), "field")
        self.assertEqual(field_label("push button", "OK", False), "OK")
