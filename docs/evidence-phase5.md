# FRIDAY • Verification Record — Phase 5

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 5 (`R01`, `R02`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 5 (Local Friday wake and interruption) · `R01`, `R02` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Kali GNU/Linux Rolling 2026.3 (`x86_64`), `rustc`/`cargo 1.100.1`, PipeWire `1.6.6` (`pw-record`/`pw-play`/`wpctl`), On-Package HD Audio Digital Microphone + Stereo Microphone; `sherpa-onnx` weights absent on host |
| Real hardware, emulator or fixture | Mixed: real Linux PipeWire source/mute check & GNOME shortcut conflict check (`wake-status`) + deterministic `ScriptedWakeDetector`, `MockAudioBackend`, and `StopController` tests (`phase5_acceptance.rs`, `wake-drill`) |
| Precondition and starting permission | `sherpa-onnx` Zipformer model absent -> falls back to manual panel and `<Super><Shift>f` emergency shortcut; network simulated offline in `wake-drill` |
| Exact steps and inputs, redacted | 1) `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, `cargo test --locked`; 2) `cargo run --locked -- wake-status`; 3) `cargo run --locked -- wake-drill --profile-dir /tmp/friday-p5-drill`; 4) `cargo run --locked -- stop --profile-dir /tmp/friday-p5-drill --json`; 5) `HoldoutCsvBuilder` schema verified against `FRIDAY-Build-Plan/tools/score_wake.py` |
| Expected outcome | Single 16 kHz mono capture graph; `PrivacyOff`/physical mute blocks capture while keeping manual controls active; offline wake activates once; `Stop Friday` and `<Super><Shift>f` cancel playback, release held keys, block stale generations, and suppress trailing-frame self-retrigger; missing `sherpa-onnx` model falls back cleanly |
| Actual result and evidence link | **PASS (Rust architecture, PipeWire/GNOME status, scripted `P05-01`..`P05-04`, offline drill)** / **UNVERIFIED (real microphone 100x3 + 72h sherpa-onnx holdout calibration)** |
| Failure classification and repair | Initial build fixed `{hours}` Rust format specifier, derived `Default` on `KeywordProfile`, and imported `Clock`/`WakeDetector` traits; re-ran cleanly |
| Repeat result after repair | `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, all 17 Rust tests (`5` unit + `7` Phase 1 + `5` Phase 5), `wake-status`, `wake-drill`, and `stop` all passed |
| p50/p95, sample count and units | `wake-drill` (`n=1` synthetic): voice detection `164 us`, voice local cutoff `1 us`, keyboard shortcut local cutoff `0 us` (both well under `150 ms` local cutoff target) |
| Disk, memory, worker hours and API usage | Local-only processing; `0` cloud API calls; `0` raw audio files written to disk |
| Permission cleanup and rollback tested | Temporary drill profile removed; `PrivacyOff` default leaves microphone uncaptured and falls back to manual panel/shortcut when `sherpa-onnx` weights are absent |
| Residual risk and owner decision | Physical hardware calibration (100x quiet/fan/far utterances, 100 stop trials with 50 during playback, >=72h negative weekday/media holdout scored via `score_wake.py` with local `sherpa-onnx` assets) remains `UNVERIFIED`; wake listener remains disabled in production until hardware calibration passes |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P05-01` | Offline laptop wake + local/queued command (`p05_01_offline_laptop_friday_wake_triggers_one_indicator_and_honest_offline_state`) | `PASS` (scripted) | Network offline; single `FRIDAY` hit triggers `indicator_activations=1` and queues/handles command offline honestly. |
| `P05-02` | Active speaker playback + `Stop Friday` (`p05_02_stop_friday_during_playback_cancels_audio_and_blocks_stale_actions` + `wake-drill`) | `PASS` (scripted) | Playback cancelled (`playback_cancels=1`), held keys flushed (`held_keys_released=1`), stale generation rejected, trailing frames suppressed. |
| `P05-03` | Weekday negative material + `Hey Friday` profile (`p05_03_weekday_negative_material_and_noisy_hey_friday_profile`) | `PASS` (scripted) | `0` false wakes on benign conversation; `HoldoutCsvBuilder` emits valid `score_wake.py` CSV format. |
| `P05-04` | Physical mute blocks capture while manual controls stay usable (`p05_04_physical_mute_blocks_capture_while_manual_controls_remain_usable`) | `PASS` (scripted) | `capture_start_attempts=0`, `is_capturing()=false`, manual activation & stop remain functional. |
| Real mic `sherpa-onnx` calibration | 100x quiet/fan/far + 100x stop + 72h negative holdout on physical microphone | `UNVERIFIED` | `sherpa-onnx` model files not downloaded yet; hardware benchmark pending owner microphone run per [wake.md](../FRIDAY-Build-Plan/reference/wake.md). |
