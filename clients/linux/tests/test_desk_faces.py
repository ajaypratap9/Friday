import os
import stat
import sys
import tempfile
import unittest
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
import desk_faces  # noqa: E402


class TestDeskFaces(unittest.TestCase):
    def _synthetic_face(self, seed: int, brightness: float = 0.0) -> np.ndarray:
        rng = np.random.default_rng(seed)
        base = rng.normal(120.0, 28.0, (48, 48, 3)).astype(np.float32)
        return np.clip(base + brightness, 0, 255)

    def test_enroll_identify_role_and_forget(self):
        with tempfile.TemporaryDirectory() as td:
            reg_path = Path(td) / "face-hints.json"
            reg = desk_faces.FaceRoleRegistry(reg_path)

            ajay = self._synthetic_face(11)
            dev = self._synthetic_face(99)
            stranger = self._synthetic_face(555)

            e1 = reg.enroll_hint("ajaypratap", "Ajay", "admin", ajay)
            self.assertFalse(e1["auth_bypass"])
            reg.enroll_hint("devkumar", "Dev Kumar", "teammate", dev)

            # Verify strict 0600 local permissions.
            self.assertEqual(stat.S_IMODE(os.stat(reg_path).st_mode), 0o600)

            # Brightness shift should still recognize Ajay as admin without auth bypass.
            hit_ajay = reg.identify(self._synthetic_face(11, brightness=35.0))
            self.assertTrue(hit_ajay["matched"])
            self.assertEqual(hit_ajay["username"], "ajaypratap")
            self.assertEqual(hit_ajay["role"], "admin")
            self.assertFalse(hit_ajay["auth_bypass"])

            hit_dev = reg.identify(dev)
            self.assertTrue(hit_dev["matched"])
            self.assertEqual(hit_dev["role"], "teammate")

            miss = reg.identify(stranger)
            self.assertFalse(miss["matched"])
            self.assertEqual(miss["role"], "guest")

            self.assertTrue(reg.forget_hint("devkumar"))
            self.assertEqual(len(reg.list_hints()), 1)
            self.assertFalse(reg.identify(dev)["matched"])


if __name__ == "__main__":
    unittest.main()
