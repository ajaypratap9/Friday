"""In-memory portal and input adapter checks. No live D-Bus calls."""
import sys
from pathlib import Path
import unittest
from unittest.mock import Mock,patch

sys.path.insert(0,str(Path(__file__).resolve().parents[2]))
from clients.linux.scripts.desk_portal import match_streams, Portal
from clients.linux.scripts.desk_safety import LocalStop
from workers.jobs.vision_desktop_agent import MutterDesktopController, safe_launch_app, check_window, PrivateDesktop


class PortalTests(unittest.TestCase):
    def setUp(self):
        self.s = dict(connector="inside",outputs=["inside"],lx=1600,ly=119,logical_w=1536,logical_h=864)
        self.props = {"position":(1600,119),"size":(1536,864),"source_type":1,"pipewire-serial":302}
        self.portal = Portal.__new__(Portal)
        self.portal.closed = False
        self.portal.signal = None
        self.portal.bus = Mock()
        self.portal.check = Mock()
        self.portal.session = "/session"
        self.portal.context = Mock()
        self.portal.context.pending.return_value = False

    def test_only_authorized_source_matches(self):
        granted = match_streams([(3,self.props)],[self.s])
        self.assertEqual(granted["inside"]["stream_path"],3)
        self.assertEqual(granted["inside"]["serial"],302)
        for streams in ([],[(3,{})],[(3,dict(self.props,source_type=2))],
                        [(3,dict(self.props,position=(1600,0)))],[(3,self.props),(4,self.props)]):
            with self.assertRaises(LocalStop):
                match_streams(streams,[self.s])
        with self.assertRaises(LocalStop):
            match_streams([(3,self.props)],[dict(self.s,outputs=["first","second"])])

    def test_partial_device_grant_fails(self):
        p = self.portal
        p.dbus,p.rd,p.sc = Mock(),Mock(),Mock()
        p._request = Mock(side_effect=[{"session_handle":"/session"},{},{},{"devices":1,"streams":[(3,self.props)]}])
        with self.assertRaisesRegex(LocalStop,"not granted"):
            p.open([self.s])
        p.sc.OpenPipeWireRemote.assert_not_called()

    def test_explicit_denial_and_revocation(self):
        p = self.portal
        p.bus.get_unique_name.return_value = ":1.5"
        def respond(*args,**kwargs):
            args[0](1,{})
            return Mock()
        p.bus.add_signal_receiver.side_effect = respond
        with patch("secrets.token_hex",return_value="abc"),self.assertRaisesRegex(LocalStop,"declined"):
            p._request(Mock(return_value="/org/freedesktop/portal/desktop/request/1_5/fridayabc"))
        p._closed()
        with self.assertRaises(LocalStop):
            p.dispatch()

    def test_portal_coordinates_are_logical_and_clamped(self):
        c = MutterDesktopController.__new__(MutterDesktopController)
        c.logical_w,c.logical_h,c.stream_path = 1536,864,3
        c.frame_w,c.frame_h = 1920,1080
        c.portal,c.guard,c.check_target = Mock(),Mock(),Mock()
        c.move_norm(.5,.5)
        c.portal.move.assert_called_with(3,768,432)
        c.move_norm(1,1)
        c.portal.move.assert_called_with(3,1535,863)
        c.check_target.side_effect = LocalStop()
        with self.assertRaises(LocalStop):
            c.move_norm(.1,.1)
        self.assertEqual(c.portal.move.call_count,2)

    def test_unknown_launch_never_falls_back_to_shell(self):
        with patch("workers.jobs.vision_desktop_agent.catalogue",return_value=[]),patch("subprocess.Popen") as run:
            self.assertFalse(safe_launch_app("imaginary --option"))
            run.assert_not_called()
        with self.assertRaises(PrivateDesktop):
            check_window("Terminal","Shell")

    def test_failed_release_still_closes_portal(self):
        c = MutterDesktopController.__new__(MutterDesktopController)
        c.portal,c.held = Mock(),Mock()
        c.held.release.side_effect = LocalStop()
        c.close()
        c.portal.close.assert_called_once()
