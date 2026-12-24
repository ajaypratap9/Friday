# FRIDAY • Verification Record — Phase 1

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 1 (`R01`, `R08`, `R09`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 1 (Hardware baseline and first reversible action) · `R01`, `R08`, `R09` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Kali GNU/Linux Rolling 2026.3 (`x86_64`, Linux `7.2.15+kali-amd64`), GNOME Wayland, `rustc`/`cargo 1.100.1`, PipeWire `1.6.6` (On-Package HD Audio Digital Microphone + Stereo Microphone), `HP HD Camera` V4L2, `adb 1.0.41` (no physical device attached; Android SDK/Gradle unavailable) |
| Real hardware, emulator or fixture | Mixed: real Linux desktop (`probe`, `open-sample`, `probe-mic`, `probe-screen`) + isolated Rust test harness & disposable profile (`FakeClock`, `FakeProbeBackend`, `CountingOpener`, `StubVerifier`, synthetic fixtures) |
| Precondition and starting permission | Graphical GNOME Wayland session active; `org.gnome.Shell.Introspect` access denied; `toolkit-accessibility=false`; `PermissionStore` empty for `io.github.ajay.friday`; no Android device attached |
| Exact steps and inputs, redacted | 1) `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test --locked`; 2) `./target/release/friday-linux probe --json` with RSS measurement; 3) `./target/release/friday-linux drill --profile-dir /tmp/friday-p1-disposable`; 4) `./target/release/friday-linux open-sample --profile-dir /tmp/friday-p1-live --request-id p01-real-001 --json` (and replay); 5) `install-launcher` / `uninstall-launcher` rollback in disposable XDG dir |
| Expected outcome | Passive probe emits 4-state capability report with 0 interactive prompts; `open-sample` verifies fixture SHA-256, launches default viewer, deduplicates repeated `request_id`, and honestly reports display visibility (`Launched, display unverified` when AT-SPI/Shell cannot confirm); `P01-01`..`P01-04` and negative tests pass; rollback removes launcher cleanly |
| Actual result and evidence link | **PASS (Linux core & drills)** / **UNVERIFIED (Android physical notification check)** — see per-case breakdown below and [device-matrix.md](device-matrix.md) |
| Failure classification and repair | Initial build caught 4 Clippy lints (`needless_range_loop`, unused import, `field_reassign_with_default`) and added a 1.5s AT-SPI poll loop after `gio open` |
| Repeat result after repair | Re-ran `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test --locked` (12/12 passed: 5 unit + 7 integration), live `open-sample`, `drill`, and launcher rollback — all passed |
| p50/p95, sample count and units | Single `probe` cold run latency: `78.0 ms` (`n=1` release binary) |
| Disk, memory, worker hours and API usage | Release binary size `687 KiB`; `probe` max child RSS `12408 KiB` (~12.1 MiB); host disk `41 GiB` free; API usage `0` (no AI calls in Phase 1) |
| Permission cleanup and rollback tested | Tested `install-launcher` -> `uninstall-launcher` in disposable XDG dir (launcher removed cleanly, directory empty); original `fixtures/sample.txt` SHA-256 unchanged (`1569ca305f04189e504574f868409ddf8e765341cb13ef5137c49e336537dacb`) |
| Residual risk and owner decision | Physical Android notification verification (`android` SDK/device not connected) and GTK4 window interactive button click (`panel_gtk4.py` syntax-checked, not interactively clicked by human operator) remain `UNVERIFIED` until owner tests on physical desktop/phone; `gnome-text-editor` window visibility on GNOME Wayland reports `Launched, display unverified` while `toolkit-accessibility=false` |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P01-01` | Test profile `open-sample` once + replay idempotency (Rust test + live `gio open` on GNOME) | `PASS` (fixture/launch) | Live run verified SHA-256 (`1569ca30...`) and launched `org.gnome.TextEditor.desktop`; honestly reported `"Launched, display unverified (matching window not exposed on AT-SPI within 1.5s)"`. |
| `P01-02` | Denied portal (`FakeProbeBackend` + `PermissionStore` lookup path) | `PASS` (fixture) | Repeated `run_diagnostics` and `run_explicit_screen_probe` report `denied` with `interactive_prompts_triggered=0`. Hardware GNOME PermissionStore denial prompt not interactively clicked. |
| `P01-03` | Missing/denied microphone (`FakeProbeBackend`) | `PASS` (fixture) | `manual_controls_available=true` and `workspace.open_sample` succeed with explicit `disabled_explanation`. |
| `P01-04` | Different desktop session (`FakeProbeBackend` GNOME/wayland vs KDE/x11) | `PASS` (fixture) | `session_signature` updates and capabilities rediscover fresh without reusing cached denials. |
| Android notification baseline | Physical Android phone / test profile notification check | `UNVERIFIED` | No ADB device attached and Android SDK/Gradle not yet installed. |
| Interactive GTK4 panel click | `clients/linux/scripts/panel_gtk4.py` | `UNVERIFIED` (syntax OK) | `py_compile` passed; interactive GUI click awaiting owner check via `cargo run -- panel`. |
