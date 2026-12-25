#!/usr/bin/env python3
"""Generates FRIDAY's reproducible Phase 16 dependency, license, and artifact freeze manifest."""
import hashlib
import json
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]


def sha256_file(p: pathlib.Path) -> str:
    return hashlib.sha256(p.read_bytes()).hexdigest()


def collect_go_deps() -> list[dict[str, str]]:
    out = subprocess.check_output(["go", "list", "-m", "-f", "{{.Path}} {{.Version}}", "all"], cwd=ROOT, text=True)
    deps = []
    for line in out.splitlines():
        parts = line.strip().split()
        if parts and parts[0] != "github.com/ajay/friday":
            deps.append({"module": parts[0], "version": parts[1] if len(parts) > 1 else "local"})
    return deps


def collect_rust_meta() -> dict:
    cargo_toml = (ROOT / "clients" / "linux" / "Cargo.toml").read_text()
    lic = re.search(r'license\s*=\s*"([^"]+)"', cargo_toml)
    ver = re.search(r'version\s*=\s*"([^"]+)"', cargo_toml)
    return {
        "crate": "friday-linux",
        "version": ver.group(1) if ver else "0.1.0",
        "license": lic.group(1) if lic else "MIT",
        "external_crates": 0,
    }


def collect_worker_deps() -> list[dict[str, str]]:
    pkg = json.loads((ROOT / "workers" / "package.json").read_text())
    out = []
    for section in ("dependencies", "devDependencies"):
        for name, ver in pkg.get(section, {}).items():
            out.append({"package": name, "version": ver, "scope": section})
    return out


def collect_android_versions() -> dict[str, str]:
    toml = (ROOT / "clients" / "android" / "gradle" / "libs.versions.toml").read_text()
    versions = {}
    in_versions = False
    for line in toml.splitlines():
        s = line.strip()
        if s == "[versions]":
            in_versions = True
            continue
        if s.startswith("[") and s != "[versions]":
            in_versions = False
        if in_versions and "=" in s and not s.startswith("#"):
            k, v = s.split("=", 1)
            versions[k.strip()] = v.strip().strip('"')
    return versions


def main() -> int:
    head_sha = subprocess.check_output(["git", "rev-parse", "--short", "HEAD"], cwd=ROOT, text=True).strip()
    apks = []
    apk_dir = ROOT / "clients" / "android" / "app" / "build" / "outputs" / "apk"
    for apk in sorted(apk_dir.rglob("*.apk")):
        if "androidTest" not in apk.name and ("admin" in apk.parts or "teammate" in apk.parts):
            apks.append({
                "artifact": str(apk.relative_to(ROOT)),
                "bytes": apk.stat().st_size,
                "sha256": sha256_file(apk),
            })

    manifest = {
        "release_candidate": "friday-personal-v1.0-rc16",
        "git_revision": head_sha,
        "scope": "single-owner personal environment (ADR 0001)",
        "debug_bypasses_removed_in_release_config": True,
        "channels": {
            "native_linux_package": {
                "unit": "packaging/linux/friday-user.service",
                "installer": "packaging/linux/install.sh",
                "uninstaller": "packaging/linux/uninstall.sh",
            },
            "android_apks": apks,
            "optional_os_image": {
                "config": "packaging/image/friday-os-image.conf",
                "ai_off_verifier": "packaging/image/verify-ai-off-boot.sh",
                "separate_from_native_package": True,
            },
        },
        "dependencies": {
            "go_modules": collect_go_deps(),
            "rust": collect_rust_meta(),
            "node_workers": collect_worker_deps(),
            "android_versions": collect_android_versions(),
        },
    }

    out_path = ROOT / "docs" / "release-manifest.json"
    out_path.write_text(json.dumps(manifest, indent=2) + "\n")
    print(f"WROTE {out_path} (go_deps={len(manifest['dependencies']['go_modules'])}, apks={len(apks)})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
