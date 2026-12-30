# D09 · Release gates

[Master plan](../FRIDAY-Desk-Plan.md) · D00–D07 for solo release. D08 for companion release.

[30 December test record and Android builds](../evidence-D09.md)

**Outcome** — The setup can be left on a desk overnight and used for a week with a clear recovery path.

## Test the full sequence

1. Connect AC, enable Desk Mode and wait beyond the normal idle interval. Leave the display blank and locked. Walk back. Record whether the camera was permitted, whether the greeting played once and whether the screen woke. Unlock normally. No private speech before unlock.
2. Resume a real saved project on two displays. Arm the red cursor, select a model, zoom, scroll a document, unplug HDMI during a drag, then reconnect with a different scale. Check for zero stale clicks.
3. Start a cloud research job and deliberately suspend Linux. Verify local camera processing stops. Wake, unlock and confirm that the new results reconcile once. Try Camera Off, battery operation and an active video call.
4. Interrupt a slow task by voice while the network is unavailable. Verify that the local Stop path releases keyboard, pointer and audio. Test a camera crash and repeated permission denial. No restart loop.
5. Measure RAM, CPU, power draw where available, task delay, greeting errors, camera usage, input latency and dropped frames. Compare idle, presence, active gestures and rendering against D00. Reduce inference resolution or pause heavy work if the laptop becomes sluggish. Keep Stop responsive.

## Acceptance record

Record revision, actual execution environment, display layout, test input, expected and observed result, timing percentiles, failures and next fix. Exclude private images and recordings. Separate simulated passes from hardware passes. Run a 24-hour idle trial and a seven-day supervised pilot. Targets in D02 and D04 are provisional until measured.

**Rollback order** — Disable native gesture input first, return to the preview canvas, release camera and power overrides, then restore the prior desktop agent if necessary. Keep task evidence and revocations intact. A failed companion platform must never prevent the local desk from starting.
