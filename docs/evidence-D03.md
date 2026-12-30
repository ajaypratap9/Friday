# D03 · Screen awareness

29 December 2026 · [Phase requirements](desk-phases/D03-Displays.md) · [Arrival and conversation](evidence-D02.md)

Implemented in the checkout. Physical GNOME placement, live voice and unplug tests remain open. No changes were made to the installed client, the VPS or the Linux display settings.

## Try the panel

From the project root in a signed-in GNOME desktop session, run `python3 clients/linux/scripts/panel_gtk4.py`. The map needs GTK4, PyGObject with Cairo support, and the Mutter display service. It reads monitor metadata without starting screen capture or requiring the camera.

1. Select **Screens** and wait for the layout to settle. **Identify screens** requests a numbered overlay with a three-second countdown border on each logical display. Escape closes the views.
2. Pick **Preview** and **Controls**, then **Save roles**. **Swap roles** immediately saves the reverse of the current assignments. Linux's primary monitor stays unchanged. Each layout has separate preferences in `$XDG_STATE_HOME/friday-desk/display-roles.json` (normally under `~/.local/state`).
3. **Open main canvas** requests the public map on the preview display. **Compact controls** opens Camera Off, Stop and Close views. Drag that window to the indicated display. If GNOME cannot confirm the fullscreen target, FRIDAY closes the extra views and keeps the map in the panel.
4. With the updated coordinator and voice card, try “Preview left pe rakho, controls mere laptop par” during an authorized admin desk session. The panel must be open, unlocked, in Desk Mode and outside presentation mode. The request changes the FRIDAY roles temporarily and retargets an already open canvas. Check **Screens** and save to keep the change. A request receipt does not confirm placement.

## Saved dual-screen example

![Rendered test layout with preview on the left and controls on the laptop](D03-screen-map.png)

This is an off-screen render from the test fixture. The left monitor starts at (0, 0). The 1920 × 1080 laptop at 125% starts at (1600, 119) and occupies 1536 × 864 logical pixels. The empty strips above and below the real display edges are excluded from pointer targets.

## Changes and recovery

- [Geometry](../clients/linux/scripts/desk_displays.py) reconciles Mutter and GDK, allowing one pixel of rounding variation. Two matching observations at least 240 ms apart publish a map. Mirrored hardware shares a logical screen. Window assignment uses overlap and leaves ties unresolved.
- [Panel views](../clients/linux/scripts/desk_screens.py) invalidate pending queries on display changes. A change dismisses old views and clears pending drag state. A private arrival card requires the active Desk tab entirely on the primary, unmirrored, internal controls display in addition to D02 checks.
- [Desktop worker](../workers/jobs/vision_desktop_agent.py) checks the compositor revision before capture and click. Switching displays no longer moves the cursor to the centre. Waiting for all PipeWire stream IDs is limited to 1.6 seconds. An incomplete configuration or unavailable Mutter backend cancels the task. Automatic fallback to raw virtual input is disabled.
- [Voice requests](../internal/httpapi/desk_views.go) allow only screen selectors and apply to FRIDAY views. They cannot launch the panel or arrange other applications. The new geometry helpers support the upcoming gesture preview. D03 itself produces no hand input.

## Verification

| Check | Result |
| --- | --- |
| Linux client | 54 tests passed, including 15 display tests. Fixtures covered internal only, HDMI only, extended, mirrored, reversed, portrait, fractional scaling, a third monitor and simulated unplug during a drag. |
| Desktop worker | 7 tests passed, including a stale click, missing stream and unavailable compositor. A separate local GLib loop exercise with simulated node IDs verified both timeout and success. |
| Go | 15 packages passed with the same three local-socket tests excluded as in [D00](evidence-D00.md). Go vet and git diff checks passed. |
| Packaging | Temporary installation with the existing debug binary, panel and voice-card imports in separate processes, mocked voice action payload and uninstall passed. |

```sh
python3 -m unittest discover -s clients/linux/tests -p 'test_*.py'
python3 -m unittest discover -s workers/tests -p 'test_desktop*.py'
go test ./internal/httpapi -run TestDesk -v
```

The workspace had no usable graphical display or GNOME session bus. On the laptop, compare the reported logical edges at 125% with GNOME, verify both numbered overlays, then unplug HDMI with the canvas open. Check that the old views close and the panel remains reachable. Reconnect, swap roles, rotate, mirror, suspend and resume. Verify that mirrored output never displays the personal card. Test live voice separately after both components are updated.
