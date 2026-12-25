#!/usr/bin/env bash
# Verifies Admin and Teammate Android builds are clean, free of bundled .env secrets, and records SHA-256 hashes.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
APK_ROOT="$REPO_ROOT/clients/android/app/build/outputs/apk"

python3 - "$REPO_ROOT/.env" "$APK_ROOT" <<'PY'
import hashlib, json, pathlib, sys, zipfile

env_path = pathlib.Path(sys.argv[1])
apk_root = pathlib.Path(sys.argv[2])

secrets = []
if env_path.exists():
    for line in env_path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        k, v = k.strip(), v.strip().strip('"').strip("'")
        if any(tok in k for tok in ("KEY", "TOKEN", "PASS", "SECRET")) and len(v) >= 4:
            secrets.append((k, v.encode("utf-8")))

apks = sorted(apk_root.rglob("*.apk"))
if not apks:
    raise SystemExit("No APKs found under " + str(apk_root))

manifest = []
for apk in apks:
    data = apk.read_bytes()
    sha = hashlib.sha256(data).hexdigest()
    with zipfile.ZipFile(apk) as zf:
        for name in zf.namelist():
            blob = zf.read(name)
            for k, vb in secrets:
                if vb in blob:
                    raise SystemExit(f"SECRET_LEAK: {k} matched inside {apk.name}:{name}")
    manifest.append({
        "apk": str(apk.relative_to(apk_root)),
        "bytes": len(data),
        "sha256": sha,
    })

print(json.dumps({"apks_verified": len(manifest), "secret_leaks": 0, "artifacts": manifest}, indent=2))
PY
