#!/usr/bin/env python3
"""Verify both debug APKs, their identities, and the current voice implementation."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import zipfile

APK_DIR = Path(__file__).resolve().parents[2] / "clients/android/app/build/outputs/apk"
PACKAGES = {"admin": "com.ajay.friday", "teammate": "com.ajay.friday.teammate"}


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def command(*args):
    return subprocess.run(args, text=True, stdout=subprocess.PIPE, check=True).stdout


def signer(tools, apk):
    certs = command(tools / "apksigner", "verify", "--print-certs", apk)
    match = re.findall(r"Signer #\d+ certificate SHA-256 digest: ([a-fA-F0-9]+)", certs)
    require(len(match) == 1, f"Expected one signer on {apk.name}")
    return match[0]


def verify(tools, flavor, pkg, previous, polling):
    apk = APK_DIR / flavor / "debug" / f"app-{flavor}-debug.apk"
    signed_by = signer(tools, apk)
    command(tools / "zipalign", "-c", "4", apk)
    info = command(tools / "aapt", "dump", "badging", apk)
    found = re.search(r"package: name='([^']+)' versionCode='(\d+)' versionName='([^']+)'", info)
    require(found and found[1] == pkg, f"Unexpected package for {apk.name}")
    require("android.permission.RECORD_AUDIO" in info, "Missing microphone declaration")
    if previous:
        prior = previous / apk.name
        require(signer(tools, prior) == signed_by, "Signing key changed")
        old = command(tools / "aapt", "dump", "badging", prior)
        old_code = re.search(r"versionCode='(\d+)'", old)
        require(old_code and int(found[2]) > int(old_code[1]), "Version code must increase")
    markers = {b"mic_first_ms", b"first_upload_ms", b"ready_ms", b"reply_audio_ms",
               b"X-Friday-Media", b"getRawQuery", b"socketTarget", b"call_id=",
               b"FridayMic", b"FridayPlayback", b"Lcom/ajay/friday/call/VoiceFrames;"}
    with zipfile.ZipFile(apk) as bundle:
        require(bundle.testzip() is None, "Corrupt APK")
        manifest = bundle.read("AndroidManifest.xml")
        receiver = "FridayMessagingService"
        has_push = receiver.encode("utf-16-le") in manifest or receiver.encode() in manifest
        require(has_push != polling, "Unexpected push receiver configuration")
        for item in bundle.namelist():
            if re.fullmatch(r"classes\d*\.dex", item):
                data = bundle.read(item)
                markers = {m for m in markers if m not in data}
    require(not markers, f"Missing voice implementation in {apk.name}: {markers}")
    return dict(apk=apk.name, package=pkg, version=found[3], code=int(found[2]),
                bytes=apk.stat().st_size, push_receiver=has_push, signer=signed_by,
                sha256=hashlib.sha256(apk.read_bytes()).hexdigest())


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--previous", type=Path, help="directory holding the two previous debug APKs")
    ap.add_argument("--polling-only", action="store_true")
    ap.add_argument("--tools", type=Path, help="Android SDK build-tools version directory")
    args = ap.parse_args()
    sdk = Path(os.getenv("ANDROID_HOME") or os.getenv("ANDROID_SDK_ROOT") or Path.home() / ".local/android-sdk")
    tools = args.tools or sdk / "build-tools/35.0.0"
    builds = [verify(tools, f, p, args.previous, args.polling_only) for f, p in PACKAGES.items()]
    require(len({(b["version"], b["code"]) for b in builds}) == 1, "Mismatched package versions")
    print(json.dumps(builds, indent=2))


if __name__ == "__main__":
    main()
