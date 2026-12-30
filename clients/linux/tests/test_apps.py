"""D05. No real application is launched and no key or screenshot is requested."""
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch, ANY
from dataclasses import replace

sys.path.insert(0,str(Path(__file__).resolve().parents[1]/"scripts"))
from desk_input import DesktopFence, Held, Observation, Surface, owner, set_paused
from desk_safety import LocalStop, panel_stop
from desk_apps import catalogue, matches, resolve_app
from desk_controls import destination, verified
from friday_pc_agent import FridayPcAgent


def info(key,name,terminal=False):
    obj = Mock()
    obj.get_name.return_value = obj.get_display_name.return_value = name
    obj.get_id.return_value = key+".desktop"
    obj.get_string.return_value = None
    obj.get_categories.return_value = "WebBrowser;"
    obj.get_boolean.return_value = terminal
    obj.get_executable.return_value = "/bin/"+key
    obj.launch.return_value = obj.launch_uris.return_value = True
    return obj


class CatalogueTests(unittest.TestCase):
    def test_installed_only_and_ambiguity(self):
        a,b = info("org.lab.Photo","Photo"),info("studio","Photo")
        hidden = info("no","Secret")
        hidden.should_show.return_value = False
        apps = catalogue([a,b,hidden])
        self.assertEqual(len(apps),2)
        self.assertEqual(len(matches(apps,"phot")),2)
        for q in ("phot","Photo","Secret","/bin/studio","photo --flag",""):
            self.assertIsNone(resolve_app(apps,q))
        self.assertTrue(resolve_app(apps,"org.lab.Photo.desktop").launch())
        a.launch.assert_called_once_with([],ANY)
        b.launch.assert_not_called()

    def test_launch_policy_and_url(self):
        app = catalogue([info("example","Example Web")])[0]
        for u in ("file:///etc","https://user:pw@example.org/","javascript:alert(1)","x"):
            self.assertFalse(app.launch(u))
        self.assertTrue(app.launch("https://example.org/path"))
        app.info.launch_uris.assert_called_once_with(["https://example.org/path"],ANY)
        terminal = catalogue([info("local","Console",True)])[0]
        self.assertFalse(terminal.launch())
        self.assertTrue(terminal.launch(local=True))

    def test_same_window_only(self):
        screens = [dict(lx=x,ly=0,logical_w=1000,logical_h=600,connector=k,outputs=[k])
                   for k,x in (("one",0),("two",1000))]
        s = Surface(1,"/win","Editor","Test",(1100,20,400,250),())
        new = replace(s,box=(50,20,400,250))
        self.assertEqual(destination(screens,s,"left"),"one")
        self.assertIsNone(destination(screens,s,"right"))
        self.assertFalse(verified(s,s,screens,"one"))
        self.assertTrue(verified(s,new,screens,"one"))
        with self.assertRaises(LocalStop):
            verified(s,replace(new,path="/other"),screens,"one")


class ControlTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        env = patch.dict(os.environ,XDG_STATE_HOME=tmp.name,FRIDAY_PROFILE_DIR=tmp.name)
        env.start()
        self.addCleanup(env.stop)
        self.win = Surface(2,"/win","Editor","Notes",(1050,50,600,400),("/field",))
        self.screen = dict(lx=1000,ly=0,logical_w=800,logical_h=500)
        self.time = 10
        self.idle = 1000
        self.obs = Observation(lambda:self.win,lambda:self.idle,Mock(),lambda:self.time)
        self.obs.bind()

    def test_exclusive_ownership(self):
        with owner(),self.assertRaises(LocalStop),owner():
            self.fail()
        with owner():
            pass

    def test_takeover_resume_and_stop(self):
        old = DesktopFence()
        set_paused(True)
        with self.assertRaises(LocalStop):
            DesktopFence()
        set_paused(False)
        with self.assertRaises(LocalStop):
            old.check()
        fresh = DesktopFence()
        panel_stop()
        with self.assertRaises(LocalStop):
            fresh.check()

    def test_expired_frame_and_mouse_override(self):
        self.obs.check(self.screen,(.5,.5))
        self.time += .2
        self.idle = 10
        with self.assertRaisesRegex(LocalStop,"Local input"):
            self.obs.check(self.screen)
        self.obs.bind()
        self.time += 13
        with self.assertRaisesRegex(LocalStop,"Expired"):
            self.obs.check(self.screen)

    def test_window_focus_geometry_and_field(self):
        for bad in [(.01,.5),(1,.5),(float("nan"),.5),(.1,1.2)]:
            with self.assertRaises(LocalStop):
                self.obs.check(self.screen,bad)
        self.win = replace(self.win,focus=("/other",))
        with self.assertRaises(LocalStop):
            self.obs.check(self.screen)
        self.obs.check(self.screen,(.5,.5),after_click=True)
        self.win = replace(self.win,pid=3)
        with self.assertRaises(LocalStop):
            self.obs.check(self.screen,after_click=True)

    def test_visible_target_changed_even_in_same_window(self):
        self.win = replace(self.win,controls=(("button",100,200),))
        with self.assertRaises(LocalStop):
            self.obs.check(self.screen,(.5,.5),after_click=True)

    def test_release_even_after_send_failure_or_revocation(self):
        calls = []
        def send(kind,key,down):
            calls.append((kind,key,down))
            if key == 2 and down:
                raise OSError()
        held = Held(send)
        with self.assertRaises(OSError):
            held.chord("key",[1,2],Mock(),0)
        self.assertEqual(calls,[("key",1,True),("key",2,True),("key",2,False),("key",1,False)])
        with patch("desk_input.time.sleep",side_effect=LocalStop()):
            with self.assertRaises(LocalStop):
                held.chord("button",[272],Mock())
        self.assertEqual(calls[-1],("button",272,False))
        self.assertFalse(held.down)

    def test_worker_is_terminated_on_stop_or_failed_renewal(self):
        agent = FridayPcAgent.__new__(FridayPcAgent)
        agent.coord_url,agent.worker_id,agent.token,agent.running = "url","test","mock",True
        for stop in (True,False):
            proc = Mock()
            proc.poll.return_value = None
            fence = Mock()
            if stop:
                fence.check.side_effect = [None,LocalStop()]
            with (patch("friday_pc_agent.subprocess.Popen",return_value=proc),
                  patch("friday_pc_agent.api_json",return_value=(409,{})),
                  patch("friday_pc_agent.time.monotonic",side_effect=[0,27])):
                with self.assertRaises(LocalStop):
                    agent._run_claimed_task({"task_id":"test"},fence)
            proc.terminate.assert_called_once()
            proc.wait.assert_called_once()
