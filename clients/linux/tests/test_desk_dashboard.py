import sys
import time
import unittest
from pathlib import Path
from types import SimpleNamespace as Obj

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from desk_dashboard import Dashboard, local_status


class DeskPrivacy(unittest.TestCase):
    def setUp(self):
        self.s = dict(outputs=["eDP"], connector="eDP", logical_w=1366, logical_h=768)
        self.layout = Obj(screens=[self.s], roles={"controls": "eDP"}, personal=lambda c: c == "eDP")
        self.p = Obj(screens=Obj(layout=self.layout, personal=lambda: True),
                     controller=Obj(mode=True, locked=False, reason="", camera=Obj(pipe=None)),
                     control_error=False, presenting=Obj(get_active=lambda: False))
        self.d = Dashboard(lambda: {"jobs": {}})
        self.d.server = Obj(server_port=5555)
        self.key = self.d.issue(self.p).split("#")[1]

    def test_private(self):
        self.assertFalse(self.d.read("bad"))
        self.assertEqual(self.d.read(self.key)["desk"]["camera"], "Off")
        self.d.heartbeat = time.monotonic() - 3
        self.assertFalse(self.d.read(self.key))
        self.p.controller.locked = True
        self.d.update(self.p)
        self.assertFalse(self.d.secret)

    def test_layout(self):
        self.layout.screens.append(dict(self.s, outputs=["HDMI"], connector="HDMI"))
        self.assertEqual(len(local_status(self.p)["screens"]), 2)
        self.d.update(self.p)
        self.assertFalse(self.d.read(self.key))
        self.s["outputs"].append("clone")
        self.assertFalse(self.d.issue(self.p))

    def test_present_during_fetch(self):
        def fetch():
            self.p.presenting.get_active = lambda: True
            self.d.update(self.p)
            return {"private": "canary"}
        self.d.fetch = fetch
        self.assertIsNone(self.d.read(self.key))
        page = (Path(__file__).resolve().parents[1] / "scripts/desk_friends.html").read_text()
        for forbidden in ("fetch(", "/v1/", "localStorage", "sessionStorage", "innerHTML", "WebSocket"):
            self.assertNotIn(forbidden, page)
