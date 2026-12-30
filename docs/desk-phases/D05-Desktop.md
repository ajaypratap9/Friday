# D05 · Live laptop control

[Master plan](../FRIDAY-Desk-Plan.md) · Requires D04 acceptance

**Outcome** — Hand motion and voice can operate supported Linux apps without competing with the mouse or the AI worker.

## Build

1. Route all physical desktop effects through one local input controller. Permit only one active controller at a time. Local keyboard and mouse override gestures and automation. Gestures can take over a paused AI task. Resume only after a fresh observation.
2. Use authorized Wayland RemoteDesktop input and accessible app controls. Verify the active app, surface revision, visible target, display and permission before each action. Avoid screen capture for pure hand pointing. Native pointer clicks must agree with the red overlay.
3. Integrate [focus protection](../../clients/linux/desktop/atspi.rs), [session handling](../../clients/linux/desktop/portal.rs) and [Stop](../../clients/linux/panel/stop.rs) with the running [PC agent](../../clients/linux/scripts/friday_pc_agent.py). Track held mouse buttons as well as keys and actively release them at the OS layer on cancellation.
4. Build a permission-aware app catalogue. Label capability per app, including launch, focus, scroll, save and verified window move. Offer “Friday, ye wali window left monitor pe bhejo.” Check the final monitor. Where movement is unavailable, show a shortcut or keep the preview inside FRIDAY.
5. Lock, password prompts, manual takeover, stale frames, missing permissions and focus loss stop native input. A gesture cannot serve as sole authorization for consequential actions. Do not grant the vision process unrestricted system privileges.

## Pass or recover

In a disposable editor and a test browser, select a link, scroll, drag, move a window, save a sample file and reopen it. Test a real mouse takeover, camera disconnect, cable pull, local Stop and network outage during drag. Verify the actual pointer releases, queued operations are cancelled and no input reaches a different window. If a permission is denied, retain the D04 viewer.
