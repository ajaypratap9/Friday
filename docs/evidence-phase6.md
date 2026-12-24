# FRIDAY • Verification Record — Phase 6

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 6 (`R02`, `R08`, `R09`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 6 (Linux desktop, terminal and system actions) · `R02`, `R08`, `R09` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Kali GNU/Linux Rolling 2026.3 (`x86_64`), `rustc`/`cargo 1.100.1`, GNOME Wayland, `org.a11y.Bus` AT-SPI, `xdg-desktop-portal` RemoteDesktop v2, `nmcli`, `bluetoothctl`, `pkexec` |
| Real hardware, emulator or fixture | Mixed: real Linux `desktop-probe` (`nmcli`, `bluetoothctl`, `/usr/share/applications/org.gnome.TextEditor.desktop`, live AT-SPI focused window, RemoteDesktop portal) + isolated Rust acceptance suite (`MockAtspiInspector`, `MockPortalController`, real isolated `run_bounded_project_command`, `FakeClock` polkit digest verification) |
| Precondition and starting permission | Graphical GNOME Wayland session; `FRIDAY_RELAY_ENABLED=0` default in user systemd units; `polkit` policy template non-installed on host (`/usr/share/polkit-1/actions` untouched) |
| Exact steps and inputs, redacted | 1) `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test --locked`; 2) `cargo run --locked -- desktop-probe`; 3) `cargo run --locked -- desktop-drill --profile-dir /tmp/friday-p6-drill`; 4) `go test -count=1 -race ./...` |
| Expected outcome | `desktop-probe` detects active uplink, BT state, `.desktop` entry, RemoteDesktop EIS portal, and live AT-SPI focus; Assist aborts immediately on focus switch releasing held keys (`P06-01`); denied portal degrades Guide to text with 0 alternate capture (`P06-02`); isolated bounded `project.test` redacts secret env/output (`P06-03`); altered polkit grant fails `DigestMismatch` (`P06-04`) |
| Actual result and evidence link | **PASS (live `desktop-probe`, all 22 Rust tests, `desktop-drill`, bounded isolated runner)** / **UNVERIFIED (interactive live EIS typing & host `pkexec` root install)** — see table below |
| Failure classification and repair | Initial edit to `main.rs` failed string match due to rustfmt line wrap; re-read lines and applied clean edit |
| Repeat result after repair | `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, 22 Rust tests, `desktop-probe`, `desktop-drill`, and 27 Go tests all passed |
| p50/p95, sample count and units | `desktop-drill` + 22 Rust tests executed cleanly within `~2.5s` |
| Disk, memory, worker hours and API usage | Isolated project copies created in `/tmp` and cleaned up; `0` host files modified outside repo; `0` cloud API calls |
| Permission cleanup and rollback tested | Temporary drill dir deleted; `ops/systemd/` and `ops/polkit/` kept as uninstalled templates so host boot/session remains clean; synthetic input disabled when focus verification fails |
| Residual risk and owner decision | Live interactive `ConnectToEIS` synthetic key injection across two physical GNOME windows and privileged `pkexec` installation of [io.github.ajay.friday.helper.policy](../ops/polkit/io.github.ajay.friday.helper.policy) remain `UNVERIFIED` until owner explicitly installs and tests on a disposable account |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P06-01` | Focus switch between two windows mid-typing (`p06_01_focus_switch_between_two_windows_stops_typing_and_releases_keys` + `desktop-drill`) | `PASS` (fixture) | Typed chunk 1 into `Notes A`, aborted on focus switch to `Notes B` (`chunks_typed=1`, `held_keys_released=1`), zero chars sent to `Notes B`. Live AT-SPI focus reading verified on host via `desktop-probe`. |
| `P06-02` | Denied portal screenshot (`p06_02_denied_portal_degrades_guide_to_text_without_alternate_capture` + `desktop-drill`) | `PASS` (fixture) | Degraded cleanly to `GuideDegradedToText` with `alternate_capture_started=false`; screen lock also cleared active portal session and held keys. |
| `P06-03` | Failing project test fixture (`p06_03_bounded_project_test_runs_in_isolated_copy_and_sanitizes_secrets` + `desktop-drill`) | `PASS` (real isolated subprocess) | Ran `python3 run_test.py` inside isolated temp copy with `env_clear()`, captured failure exit `1`, stripped env keys, and redacted `Bearer` / `AIza` output lines. |
| `P06-04` | Stale/altered admin package request (`p06_04_stale_or_altered_polkit_admin_request_refused_before_host_change` + `desktop-drill`) | `PASS` (unit/drill) | Changing `package_name` after digest binding rejected with `HelperError::DigestMismatch`; mismatched UID and expired approval also fail closed. |
| Live EIS typing & root `pkexec` install | Real `ConnectToEIS` input injection & root polkit helper execution | `UNVERIFIED` | Kept uninstalled/template-only until owner performs disposable-account hardware test. |
