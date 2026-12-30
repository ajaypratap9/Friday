# D03 · Screen awareness

[Master plan](../FRIDAY-Desk-Plan.md) · Requires D00, integrate with D02

**Outcome** — “Preview left pe rakho, controls mere laptop par” continues working after monitor changes.

## Build

1. Watch GDK monitor changes and compositor state. Maintain a layout revision, logical rectangles, hardware outputs, scale, rotation, mirror group, primary display, connector and user-defined role. Query the actual desktop every time the layout changes.
2. Use the saved first fixture. Left is 1600×900 at (0,0). Right is 1920×1080 at 125%, approximately 1536×864 logical at (1600,119). The combined rectangle contains empty areas. Clamp to real screen rectangles. Map normalized hand positions to the chosen logical display and apply scale once for capture coordinates. Verify the compositor's actual rounding.
3. Use a read-only monitor map without desktop capture. Keep the [existing monitor worker](../../workers/jobs/vision_desktop_agent.py) as an adapter. Replace hardcoded connector guesses and startup cursor movement. Re-probe when waking, changing scale, rotating or hot-plugging.
4. Show an Identify Screens action. Let Ajay swap roles without changing Linux's primary monitor. Store per-layout preferences. Support an overlay, progress border, main canvas, compact sidecar and presentation-safe view.
5. For precise Wayland placement, verify compositor support. Use a narrow compatible GNOME integration for required window moves. Otherwise provide a manual placement hint and keep the layout inside FRIDAY.

## Pass or recover

Test built-in only, HDMI only, dual extended, mirrored, left/right reversed, portrait, 125% scale, simulated third display and unplug mid-drag. Redraw only after a stable layout. No off-screen controls, unrequested window moves, private data on mirrored output or click from an earlier revision.
