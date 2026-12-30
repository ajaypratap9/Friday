# D00 · Know the desk

[Master plan](../FRIDAY-Desk-Plan.md) · Start here · No real input

**Outcome** — A diagnostics page answers “Friday, kitni screens aur kaunsa camera available hai?” without taking a screenshot or moving the mouse.

## Build

1. Compare the current Linux session with the [existing matrix](../device-matrix.md). Show AC/battery, idle, lock, sleep policy, camera permission, selected capture device, microphone/speaker availability and compositor access.
2. Enumerate physical outputs separately from enabled logical screens. Keep camera nodes grouped by physical device. Probe streaming only when camera setup is enabled.
3. Split monitor discovery from [the desktop worker](../../workers/jobs/vision_desktop_agent.py). Its current initialization can fall back to a guessed eDP mode, start screen streams and move the pointer. The read-only path must do none of those.
4. Add a baseline for CPU, resident memory, camera latency, browser action time and worker failures with all new features off. Use generated events and a mock clock. Do not require camera recordings.
5. Fence legacy gallery, contacts and third-party notification ingestion. Exclude passwords, login frames and sensitive field values from model requests before any live browser test. Use synthetic values to verify redaction.

## Pass or recover

- Report two enabled outputs on the observed hardware. Simulate mirror, unplug, no compositor and duplicate camera nodes. Unknown remains unknown.
- Failed probes show a specific remedy. Continue keyboard and voice use. No repeated permission dialogs.
- Keep the existing code and local user files intact. Record a reversible baseline before settings or schema changes.
