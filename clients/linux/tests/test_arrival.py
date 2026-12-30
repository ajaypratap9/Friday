"""Synthetic events, fake credentials and generated pixels only."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch, Mock
import io
import wave

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from desk_arrival import Arrival, quiet_reason, voice_lock, interruptions
from desk_presence import Detector, Owner, Visits
from desk_safety import panel_stop


class ArrivalTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        env = patch.dict(os.environ, XDG_STATE_HOME=tmp.name)
        env.start()
        self.addCleanup(env.stop)
        self.now = 0
        self.d = SimpleNamespace(clock=lambda: self.now, camera=SimpleNamespace(latest=None),
                                 key="test", mode=True, allowed=True, reason="", fault="",
                                 locked=False, trial=None, paused=False)
        self.detector = Mock()
        self.speech = Mock()
        self.speech.failed.return_value = False
        self.a = Arrival(self.d, self.detector, self.speech, policy=lambda: "")
        self.addCleanup(self.a.close)
        self.a.enable(True)

    def sample(self, count, owner=False, screen=True):
        self.now += 1/3
        self.d.camera.latest = (round(self.now*3), self.now, b"FAKE")
        self.detector.detect.return_value = count, owner, None
        self.a.tick(screen)
        if self.a.pending:
            self.a.pending[0].result(timeout=2)
            self.a.tick(screen)

    def test_twenty_returns(self):
        ids = set()
        for i in range(20):
            for _ in range(6):
                self.sample(1)
            ids.add(self.a.visits.visit)
            for _ in range(92):
                self.sample(0)
        self.assertNotIn("", ids)
        self.assertEqual(len(ids), 20)
        self.assertEqual(self.speech.play.call_count, 20)

    def test_thirty_minutes_and_restart(self):
        visits = Visits()
        results = []
        for i in range(5400):
            if i == 1200:
                visits = Visits()
            event = visits.observe(i/3, 1)
            if event:
                results.append(event)
        self.assertEqual(len(results), 1)

    def test_missing_camera_and_leaning_are_not_departures(self):
        for _ in range(6):
            self.sample(1)
        visit = self.a.visits.visit
        for _ in range(80):
            self.sample(0)
        self.d.camera.latest = None
        self.a.tick(True)
        self.now += 90
        for _ in range(60):
            self.sample(0)
        for _ in range(8):
            self.sample(1)
        self.assertEqual(self.a.visits.visit, visit)
        self.assertEqual(self.speech.play.call_count, 1)

    def test_fresh_frames_required(self):
        self.sample(1)
        self.now += 5
        self.a.tick(True)
        for _ in range(5):
            self.sample(1)
        self.speech.play.assert_not_called()
        self.sample(1)
        self.speech.play.assert_called_once_with("Welcome back. Continue karein?")

    def test_locked_owner_and_unlock_generic(self):
        self.d.locked = True
        for _ in range(6):
            self.sample(1, True)
        self.assertFalse(self.a.private)
        self.d.locked = False
        self.sample(1, True)
        self.speech.play.assert_called_once_with("Welcome back. Continue karein?")

    def test_multiple_and_uncertain_no_name(self):
        for n in [1, 1, 1, 2, 1, 1]:
            self.sample(n, True)
        self.speech.play.assert_called_once_with("Welcome back. Continue karein?")

    def test_name_hint_is_not_authorization(self):
        for _ in range(6):
            self.sample(1, True)
        self.speech.play.assert_called_once_with("Welcome back, Ajay. Continue karein?")
        self.sample(1, True, screen=False)
        self.assertFalse(self.a.private)
        self.a.request_brief()
        self.assertIsNone(self.a.fetch)

    def test_silent_no_late_replay(self):
        for args in [(0,True,False,False),(13,False,False,False),
                     (13,True,True,False),(13,True,False,True)]:
            self.assertTrue(quiet_reason(*args))
        self.assertFalse(quiet_reason(9,True,False,False))
        with voice_lock():
            self.assertEqual(interruptions(), "voice session")
        self.a.policy = lambda: "call"
        for _ in range(6):
            self.sample(1)
        self.a.policy = lambda: ""
        for _ in range(15):
            self.sample(1)
        self.speech.play.assert_not_called()
        self.assertIn("Silent", self.a.message)

    def test_brief_is_explicit_and_cleared_on_lock(self):
        with patch("desk_arrival.fetch_brief", return_value=("log","desk test","12 Dec, 14:00")) as fetch:
            for _ in range(7):
                self.sample(1)
            fetch.assert_not_called()
            self.a.request_brief()
            self.a.fetch.result(timeout=1)
            self.sample(1)
            self.assertEqual(self.a.brief, ("log","desk test","12 Dec, 14:00"))
            self.assertEqual(self.speech.play.call_count, 1)
            self.d.locked = True
            self.sample(1)
            self.assertIsNone(self.a.brief)
            self.a.speak_brief()
            self.assertIsNone(self.a.pending)

    def test_presentation_and_offline_voice(self):
        self.a.presentation = True
        for _ in range(7):
            self.sample(1)
        self.speech.play.assert_not_called()
        self.assertIn("presentation", self.a.message)
        self.a.presentation = False
        self.sample(1)
        self.speech.play.assert_not_called()
        with patch("desk_arrival.fetch_brief", side_effect=OSError("no route")):
            self.a.request_brief()
            self.a.worker.submit(lambda: None).result(timeout=1)
            self.sample(1)
        self.assertIsNone(self.a.brief)
        self.assertIn("offline", self.a.message)

    def test_resume_uses_selected_record_and_stops_on_lock(self):
        self.sample(1)
        self.a.brief = ("chosen", "last message", "today")
        self.a.deadline = self.now + 30
        with patch("desk_arrival.continue_voice") as launch:
            launch.return_value.poll.return_value = None
            self.a.resume()
            launch.assert_called_once_with("chosen")
            self.d.locked = True
            self.sample(1)
            launch.return_value.terminate.assert_called_once()
            self.assertIsNone(self.a.brief)

    def test_local_stop(self):
        for _ in range(7):
            self.sample(1)
        panel_stop()
        self.sample(1)
        self.speech.stop.assert_called()
        self.assertFalse(self.a.message)

    def test_encrypted_hint(self):
        import numpy as np
        from cryptography.fernet import Fernet
        vault = Mock(COLLECTION_DEFAULT="test")
        owner = Owner()
        with patch("desk_presence.secret_store", return_value=(vault, None, {})):
            ref = np.ones(512,dtype="<f4")
            owner.save(ref)
            key = vault.password_store_sync.call_args.args[4]
            blob = owner.path.read_bytes()
            self.assertNotIn(key.encode(), blob)
            self.assertNotIn(ref.tobytes(), blob)
            self.assertEqual(Fernet(key.encode()).decrypt(blob), ref.tobytes())
            service = vault.Service.get_sync.return_value
            item = Mock()
            item.get_locked.return_value = False
            item.get_secret.return_value.get_text.return_value = key
            service.search_sync.return_value = [item]
            restored = Owner()
            restored.load()
            self.assertTrue(np.array_equal(restored.reference, ref))
            owner.delete()
            self.assertIsNone(owner.reference)
            self.assertFalse(owner.path.exists())
            vault.password_clear_sync.assert_called_once()

    def test_generated_pixels(self):
        import numpy as np
        d = Detector()
        self.assertIsNone(d.detect(bytes(76800), False)[0])
        pixels = np.random.default_rng(12).integers(40,160,(240,320),dtype=np.uint8)
        self.assertEqual(d.detect(pixels.tobytes(),False)[0],0)
        v = d.feature(pixels,np.float32([0,0,96,96,30,35,70,35,50,50,0,0,0,0,.97]))
        self.assertEqual(v.shape,(512,))

    def test_offline_pcm_no_speaker(self):
        helper = Path(__file__).resolve().parents[1] / "scripts/desk_audio.py"
        data = subprocess.check_output([sys.executable,str(helper)],input=b"Welcome back. Continue karein?")
        with wave.open(io.BytesIO(data)) as wav:
            self.assertGreater(wav.getnframes(),wav.getframerate())
            self.assertTrue(any(wav.readframes(wav.getnframes())))

    def test_multi_role_teammate_face_greeting_without_auth_bypass(self):
        import numpy as np
        from desk_faces import FaceRoleRegistry
        img = np.random.default_rng(77).integers(30, 210, (240, 320), dtype=np.uint8)
        FaceRoleRegistry().enroll_hint("devkumar", "Dev Kumar", "teammate", img)
        self.a.detector = self.detector
        self.detector.detect.return_value = (1, False, None)
        for seq in range(1, 7):
            self.now += 0.35
            self.d.camera.latest = (seq, self.now, img.tobytes())
            self.a.tick(True)
        if self.a.pending:
            self.a.pending[0].result(timeout=2)
            self.a.tick(True)
        self.assertIsNotNone(self.a.recognized_person)
        self.assertEqual(self.a.recognized_person["username"], "devkumar")
        self.assertEqual(self.a.recognized_person["role"], "teammate")
        self.assertFalse(self.a.recognized_person["auth_bypass"])
        self.assertIn("Dev Kumar", self.a.message)
