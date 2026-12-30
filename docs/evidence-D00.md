# D00 · Desk diagnostics

28 December 2026 · [Scope](desk-phases/D00-Probe.md) · [Previous inventory](device-matrix.md)

Local code and offline checks are ready. The signed-in GNOME session, rendered panel, Android runtime and live browser still need verification. No deployment took place.

## Read the desk

Run any one of these commands from the project root. The panel opens on the read-only inventory. **Refresh desk** repeats it in a background thread. The separate mic and screen buttons are active tests and are outside D00.

```sh
python3 clients/linux/scripts/panel_gtk4.py
python3 clients/linux/scripts/desk_probe.py
python3 clients/linux/scripts/desk_probe.py --json
python3 clients/linux/scripts/desk_baseline.py
```

The compiled client also supports `friday-linux desk --json`. For a source checkout, use `(cd clients/linux && cargo run --locked --offline -- desk --json)` when dependencies are cached.

## What the host reported

| Check | Observation | Interpretation |
| --- | --- | --- |
| Desktop | GNOME on Wayland | Matches the previous inventory |
| Physical outputs | eDP-1 and HDMI-A-1 connected. Three unused connectors reported disconnected. | Both connected outputs reported enabled together on the initial check. Later samples alternated between two and zero enabled while both remained connected. The reason is unverified. |
| Logical screens | Unknown | No access to the GNOME session bus here. The two connectors alone cannot distinguish mirror from extend. Refresh from the signed-in desktop. |
| Camera | One HP HD Camera with video0 and video1 | Matches the previous inventory. Index zero is a candidate. No capture device selected, nodes opened or streaming rights inferred. |
| Audio | ALSA capture and playback hardware detected | The previous inventory listed PipeWire routes. Current default routes were inaccessible. Check GNOME Sound locally. |
| Power | AC connected, battery charging at 97–98% across samples, kernel sleep mode s2idle | The selected kernel mode does not tell us the idle suspend timeout. |
| Lock, idle, GNOME power and camera policy | Unknown | The earlier inventory reported lock enabled and 300 seconds idle delay. Refresh locally to confirm current settings. Missing readings never inherit historical values. |

The read-only path never constructs the desktop worker, starts screen or camera streams, requests permissions, opens the mic or sends input. A failed probe displays recovery guidance. Screen layouts use Mutter's actual mode, scale, rotation and mirror groups. No guessed laptop resolution is used.

## Baseline

One local passive probe took **195.61 ms** wall time and **152.68 ms** process CPU time. Peak process RSS was **31,052 KiB**. These values describe the Python probe process. They exclude separate child processes and do not estimate continuous idle load.

| Generated events only | Samples | Median | p95 |
| --- | ---: | ---: | ---: |
| Mock first camera frame | 30 | 34 ms | 48 ms |
| Mock browser action | 30 | 88 ms | 116 ms |

The mock clock recorded one injected worker failure in 30 outcomes and no unfinished spans. These results verify measurement logic. Actual camera latency, browser performance and production failure rates remain unmeasured. The reported 15-second browser delay is still open.

## Privacy behaviour

- Android admin and teammate builds remove legacy gallery, contacts and third-party notification collection and views. FRIDAY's own call notifications and permission-gated location remain. The server filters mixed batches, validates allowed fields, hides old feed rows and returns HTTP 410 for retired feeds. It preserves stored rows.
- Browser observations mask editable controls and child frames, reduce URLs to origins and remove typed values from action history. Detected sign-in, credential forms, explicit credential assignments or failed frame inspection stop observation. Retry privately after clearing the sensitive content. This is conservative and may interrupt ordinary forms.
- The desktop worker omits clipboard previews, raw typed and copied history, field names for editable controls and window titles. It stops on detected sensitive windows, unidentified active applications and recognized active browsers. Use the masked browser worker for web tasks. Desktop accessibility metadata cannot classify every background window, custom widget or sensitive pixel. No live screen or browser was used to validate privacy.

## Verification

| Area | Result |
| --- | --- |
| Python | 8 desk tests and 3 desktop privacy tests passed. Includes mixed DPI, rotation, mirror, unplug, connected but disabled, missing compositor, duplicate nodes, policy and mock timing. GTK import and Python syntax passed. No GUI session was available for a visual check. |
| Linux | 28 Rust tests passed. Formatting and Clippy passed. A temporary package produced text and JSON outside the checkout, then uninstalled cleanly. |
| Server | Go vet passed. Tests passed in 15 packages with three loopback tests excluded. HTTP recorder tests cover rejected gallery requests, old rows, mixed batches and malformed payloads. |
| Workers | TypeScript typecheck and 9 selected Node tests passed. The Python syntax test ran directly. Real Chromium and coordinator integration were excluded. |
| Android | Main and unit-test Kotlin sources compiled for adminDebug and teammateDebug using cached Kotlin 2.2.10, JDK 21, Android 35 and existing generated resources. Gradle could not initialize its socket service. No unit-test execution, APK build or device install claimed. |

Reproduce the offline subset from the repository root with the required dependencies cached.

```sh
python3 -m unittest discover -s clients/linux/tests -p 'test_desk.py'
python3 -m unittest discover -s workers/tests -p 'test_desktop_privacy.py'
python3 -m py_compile workers/jobs/vision_desktop_agent.py
(cd clients/linux && cargo fmt --check && cargo test --locked --offline && cargo clippy --locked --offline --all-targets -- -D warnings)
go vet ./...
go test -skip 'TestHumanRelayCallsPerUserMemoryCogneeIsolationAndReminders|TestCogneeClientDatasetIsolationAndRoundTrip|TestP04_05_GroqMalformedChoicesAndErrorJSONDoNotCrashOrInventReply' ./...
(cd workers && npm run typecheck && node --experimental-strip-types --test --test-isolation=none --test-skip-pattern='parses cleanly' tests/desk_privacy.test.ts tests/live_browser_agent.test.ts tests/phase13.test.ts tests/phase15.test.ts)
```

The execution sandbox denied local sockets. On a normal development host, the remaining checks include full Go and worker suites and `(cd clients/android && ./gradlew testAdminDebugUnitTest testTeammateDebugUnitTest)`. Confirm panel refresh, logical layout, lock, idle, GNOME policies and default audio routes in the signed-in session. Keep camera streaming off until D01 setup.

## Change boundary

Tracked source baseline was clean at `f79919a`. Existing untracked planning files and user media were preserved. D00 changes are local and uncommitted. No live settings, user services, schemas or VPS data were changed. The package smoke test only used a temporary prefix. To roll back the code, review the D00 diff against that revision, revert only those hunks and remove only the new D00 source and test files. Preserve unrelated files and later edits. No database downgrade or power-settings restoration is required.
