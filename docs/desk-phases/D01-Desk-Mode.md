# D01 · Camera and power

[Master plan](../FRIDAY-Desk-Plan.md) · Requires D00

**Outcome** — Charger laga ho toh display black ho sakta hai aur FRIDAY desk par arrival detect kar sakti hai, as long as Linux permits camera access.

## Build

1. Add one local camera owner in the signed-in graphical session. Use a supported camera interface with capture-capability detection. Share the newest frame in memory between presence and gesture inference. No background recording, face gallery, thumbnails, remote access or video uploads.
2. Make Desk Mode, Camera Off and Stop separate visible controls. Camera Off stops capture, drops pending frames and persists across crashes and restarts. Stop cancels current actions. A visible camera activity indication must remain meaningful with the screen blank, verify the laptop camera LED.
3. Offer an AC-only awake profile using supported GNOME power settings. Preserve the original settings, lock and display timeout. Never suppress explicit sleep. Prefer a session-scoped mechanism when it can distinguish automatic idle from manual suspend. If settings must change, restore only values FRIDAY changed and reconcile after a crash.
4. On unplug, critical battery, suspend or lid close, release the override and stop active input. Before suspend, close capture and checkpoint work. On resume, re-probe devices and reopen only when still enabled. Never replay input automatically.
5. Test idle detection at 2–4 frames per second on a small image. Increase only when needed. A video call gets camera priority. On camera-busy or access denial, release resources, explain status and wait for availability.

## Pass or recover

Run beyond the configured AC idle timeout with display blanking. Test lock and unlock separately. Confirm that manual suspend still works and that unplug restores battery behaviour. Verify Camera Off survives restart. Inspect redacted traffic and storage for zero presence images. If GNOME blocks locked-camera access, report it and wait for unlock. Never disable locking to make the test pass.
