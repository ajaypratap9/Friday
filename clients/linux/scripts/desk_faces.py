#!/usr/bin/env python3
"""Local multi-role facial verification hint registry (privacy-safe).

Maps a camera face crop strictly locally to an enrolled desk member
(e.g. Ajay [admin], Dev Kumar [teammate], Akshay [teammate]) for personalized
greetings and role hints.

Security invariant:
  - Raw face photos are NEVER saved or uploaded to any server/LLM.
  - Stored vectors live locally in $XDG_STATE_HOME/friday-desk/face-hints.json (0600).
  - Face matches NEVER unlock the OS or bypass password/token authentication.
"""

import argparse
import json
import os
import time
from pathlib import Path
from typing import Any

import numpy as np

DEFAULT_SIZE = 32
DEFAULT_THRESHOLD = 0.84
ALLOWED_ROLES = ("admin", "teammate")


def default_registry_path() -> Path:
    base = Path(os.environ.get("XDG_STATE_HOME", str(Path.home() / ".local" / "state")))
    return base / "friday-desk" / "face-hints.json"


def _to_descriptor(frame: np.ndarray) -> np.ndarray:
    """Convert an RGB/BGR/gray numpy face crop into a unit-normalized feature vector."""
    arr = np.asarray(frame, dtype=np.float32)
    if arr.ndim == 3:
        arr = arr.mean(axis=2)
    if arr.ndim != 2 or arr.size == 0:
        raise ValueError("face crop must be a non-empty 2D or 3D image array")
    h, w = arr.shape
    if h < 4 or w < 4:
        raise ValueError("face crop too small")

    # Deterministic nearest-neighbor resize to 32x32 without requiring OpenCV.
    ys = np.linspace(0, h - 1, DEFAULT_SIZE).astype(np.int32)
    xs = np.linspace(0, w - 1, DEFAULT_SIZE).astype(np.int32)
    small = arr[np.ix_(ys, xs)]

    # Zero-mean unit-variance illumination normalization + cosine unit vector.
    flat = small.reshape(-1)
    flat = flat - float(flat.mean())
    std = float(flat.std())
    if std < 1e-5:
        raise ValueError("face crop has insufficient contrast")
    flat = flat / std
    norm = float(np.linalg.norm(flat))
    if norm < 1e-6:
        raise ValueError("face descriptor zero norm")
    return flat / norm


def _cosine(a: np.ndarray, b: np.ndarray) -> float:
    na = float(np.linalg.norm(a))
    nb = float(np.linalg.norm(b))
    if na < 1e-6 or nb < 1e-6:
        return 0.0
    return float(np.dot(a, b) / (na * nb))


class FaceRoleRegistry:
    def __init__(self, path: Path | None = None):
        self.path = path or default_registry_path()

    def _load(self) -> dict[str, Any]:
        if not self.path.is_file():
            return {"version": 1, "profiles": {}}
        try:
            data = json.loads(self.path.read_text(encoding="utf-8"))
            if isinstance(data, dict) and isinstance(data.get("profiles"), dict):
                return data
        except Exception:
            pass
        return {"version": 1, "profiles": {}}

    def _save(self, data: dict[str, Any]) -> None:
        self.path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        tmp = self.path.with_suffix(".tmp")
        tmp.write_text(json.dumps(data, separators=(",", ":")), encoding="utf-8")
        os.chmod(tmp, 0o600)
        os.replace(tmp, self.path)
        os.chmod(self.path, 0o600)

    def enroll_hint(self, username: str, display_name: str, role: str, crop: np.ndarray) -> dict[str, Any]:
        user = username.strip().lower()
        if not user:
            raise ValueError("username required")
        role_norm = role.strip().lower()
        if role_norm not in ALLOWED_ROLES:
            raise ValueError(f"role must be one of {ALLOWED_ROLES}")
        vec = _to_descriptor(crop)
        data = self._load()
        data["profiles"][user] = {
            "username": user,
            "display_name": display_name.strip() or user,
            "role": role_norm,
            "vector": [round(float(v), 6) for v in vec],
            "updated_utc": int(time.time() * 1000),
        }
        self._save(data)
        return {
            "username": user,
            "display_name": data["profiles"][user]["display_name"],
            "role": role_norm,
            "auth_bypass": False,
        }

    def list_hints(self) -> list[dict[str, Any]]:
        data = self._load()
        out = []
        for p in data["profiles"].values():
            out.append(
                {
                    "username": p.get("username", ""),
                    "display_name": p.get("display_name", ""),
                    "role": p.get("role", "teammate"),
                    "updated_utc": p.get("updated_utc", 0),
                }
            )
        return sorted(out, key=lambda x: x["username"])

    def forget_hint(self, username: str) -> bool:
        user = username.strip().lower()
        data = self._load()
        if user not in data["profiles"]:
            return False
        del data["profiles"][user]
        self._save(data)
        return True

    def identify(self, crop: np.ndarray, threshold: float = DEFAULT_THRESHOLD) -> dict[str, Any]:
        unknown = {
            "matched": False,
            "username": "",
            "display_name": "Guest",
            "role": "guest",
            "score": 0.0,
            "greeting": "Welcome back. Continue karein?",
            "auth_bypass": False,
        }
        try:
            probe = _to_descriptor(crop)
        except ValueError:
            return unknown
        data = self._load()
        best_score = -1.0
        best_profile: dict[str, Any] | None = None
        for profile in data["profiles"].values():
            vec_list = profile.get("vector")
            if not isinstance(vec_list, list) or len(vec_list) != probe.size:
                continue
            score = _cosine(probe, np.asarray(vec_list, dtype=np.float32))
            if score > best_score:
                best_score = score
                best_profile = profile
        if best_profile is None or best_score < threshold:
            unknown["score"] = round(max(0.0, best_score), 4)
            return unknown
        name = str(best_profile.get("display_name") or best_profile.get("username"))
        role = str(best_profile.get("role") or "teammate")
        greeting = (
            f"Welcome back {name}. System ready hai, continue karein?"
            if role == "admin"
            else f"Hi {name}, FRIDAY ready hai. Kaise help karu?"
        )
        return {
            "matched": True,
            "username": str(best_profile.get("username", "")),
            "display_name": name,
            "role": role,
            "score": round(best_score, 4),
            "greeting": greeting,
            "auth_bypass": False,
        }


def main() -> int:
    parser = argparse.ArgumentParser(description="Manage local FRIDAY facial greeting hints.")
    parser.add_argument("--list", action="store_true")
    parser.add_argument("--forget", default="")
    args = parser.parse_args()
    reg = FaceRoleRegistry()
    if args.forget:
        removed = reg.forget_hint(args.forget)
        print(json.dumps({"removed": removed, "username": args.forget}))
        return 0
    print(json.dumps({"profiles": reg.list_hints(), "auth_bypass": False}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
