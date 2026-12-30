#!/usr/bin/env python3
"""Refresh a short-lived Google OAuth2 access token for FCM HTTP v1.

Reads a Firebase service account JSON strictly on the VPS, signs a JWT via
openssl (zero third-party Python packages required), exchanges it at Google's
OAuth2 token endpoint, and atomically writes the raw access token (mode 0600)
to FRIDAY_FCM_ACCESS_FILE without printing secrets.
"""

import argparse
import base64
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

FCM_SCOPE = "https://www.googleapis.com/auth/firebase.messaging"
DEFAULT_TOKEN_URL = "https://oauth2.googleapis.com/token"


def _b64url(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode("ascii")


def build_signed_jwt(sa: dict, now: int | None = None, token_url: str = DEFAULT_TOKEN_URL) -> str:
    ts = int(time.time()) if now is None else int(now)
    header = _b64url(json.dumps({"alg": "RS256", "typ": "JWT"}, separators=(",", ":")).encode("utf-8"))
    claims = _b64url(
        json.dumps(
            {
                "iss": sa["client_email"],
                "scope": FCM_SCOPE,
                "aud": token_url,
                "iat": ts,
                "exp": ts + 3600,
            },
            separators=(",", ":"),
        ).encode("utf-8")
    )
    signing_input = f"{header}.{claims}".encode("ascii")

    fd, key_path = tempfile.mkstemp(prefix="fcm-key-", suffix=".pem")
    try:
        os.chmod(key_path, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as kf:
            kf.write(sa["private_key"])
        proc = subprocess.run(
            ["openssl", "dgst", "-sha256", "-sign", key_path],
            input=signing_input,
            capture_output=True,
            check=True,
        )
        return f"{header}.{claims}.{_b64url(proc.stdout)}"
    finally:
        try:
            os.unlink(key_path)
        except OSError:
            pass


def exchange_jwt_for_token(jwt_assertion: str, token_url: str = DEFAULT_TOKEN_URL, timeout: int = 15) -> tuple[str, int]:
    body = urllib.parse.urlencode(
        {
            "grant_type": "urn:ietf:params:oauth:grant-type:jwt-bearer",
            "assertion": jwt_assertion,
        }
    ).encode("utf-8")
    req = urllib.request.Request(
        token_url,
        data=body,
        headers={"Content-Type": "application/x-www-form-urlencoded"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        payload = json.loads(resp.read().decode("utf-8"))
    token = str(payload.get("access_token", "")).strip()
    expires_in = int(payload.get("expires_in", 3600))
    if not token or len(token) > 8192:
        raise RuntimeError("OAuth response missing valid access_token")
    return token, expires_in


def write_token_atomic(out_path: Path, token: str) -> None:
    out_path.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp_name = tempfile.mkstemp(prefix=".fcm-tok-", dir=str(out_path.parent))
    try:
        os.chmod(tmp_name, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as tf:
            tf.write(token.strip() + "\n")
            tf.flush()
            os.fsync(tf.fileno())
        os.replace(tmp_name, out_path)
        os.chmod(out_path, 0o600)
    except Exception:
        try:
            os.unlink(tmp_name)
        except OSError:
            pass
        raise


def main() -> int:
    parser = argparse.ArgumentParser(description="Refresh FCM HTTP v1 OAuth2 access token file.")
    parser.add_argument("--sa-file", default=os.environ.get("FRIDAY_FCM_SA_FILE", "/etc/friday/fcm-sa.json"))
    parser.add_argument("--out-file", default=os.environ.get("FRIDAY_FCM_ACCESS_FILE", "/etc/friday/fcm-access-token"))
    args = parser.parse_args()

    sa_path = Path(args.sa_file)
    if not sa_path.is_file():
        print(f"error: service account file missing: {sa_path}", file=sys.stderr)
        return 1

    sa = json.loads(sa_path.read_text(encoding="utf-8"))
    token_url = sa.get("token_uri") or DEFAULT_TOKEN_URL
    assertion = build_signed_jwt(sa, token_url=token_url)
    try:
        access_token, expires_in = exchange_jwt_for_token(assertion, token_url=token_url)
    except urllib.error.HTTPError as exc:
        print(f"error: OAuth exchange failed with HTTP {exc.code}", file=sys.stderr)
        return 2
    write_token_atomic(Path(args.out_file), access_token)
    print(json.dumps({"refreshed": True, "expires_in": expires_in, "out_file": str(args.out_file)}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
