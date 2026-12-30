# D05 · Local app controls and desktop takeover

29 December 2026 · [Phase brief](desk-phases/D05-Desktop.md) · [D04 practice and acceptance](evidence-D04.md)

**Status** — Implemented in the checkout with hardware acceptance open. No deployment, permanent installation, portal grant or real keyboard or pointer action was performed. Hand gestures remain inside the FRIDAY viewer. The controls below apply to the local panel and the existing desktop task worker.

## Try the Apps tab

From the project root in a signed-in GNOME Wayland session, start the panel with `python3 clients/linux/scripts/panel_gtk4.py`. For read-only discovery, run `python3 clients/linux/scripts/desk_apps.py`.

1. Open **Apps**, search for the installed application and select its desktop entry. **Open locally** uses the system launcher. FRIDAY requests a launch once and checks whether the selected application comes into focus. It leaves ambiguous matches unresolved.
2. Focus, scroll and save indicators reflect the last matching accessible window observed in this panel session. An exposed Save button or scroll area does not establish that a particular edit or scroll succeeded. **Refresh apps** clears those observations.
3. With two extended screens, select the application, choose **Check left move** or **Check right move** and focus that window within eight seconds. Wait for the configured GNOME shortcut or manual drag hint. The panel watches the same process, accessible window path and title for up to twelve seconds. It reports success only after observing the destination by window overlap. Loss of identity or a layout change invalidates the check.
4. With the matching coordinator and client, an authorized desktop admin voice session can request “Friday, ye wali window left monitor pe bhejo.” Keep the target focused. This sends a local guidance request. The user moves the window and the panel checks the result. No arbitrary window move is injected.
5. **Take over** cancels desktop work and prevents fresh task claims. **Allow new tasks** permits fresh observations and leaves cancelled work cancelled. **Stop** invalidates the active operation independently of the coordinator. Camera Off and gesture preview remain separate.

## What changed

- [Installed apps](../clients/linux/scripts/desk_apps.py) uses GIO desktop entries and the launcher registry. The read-only scan here returned 266 visible entries, with 221 classified as local only and 45 eligible for worker launch. These counts depend on the desktop environment. Terminal, Kali menu, Security and RemoteAccess entries stay local. Names including Files, VSCode, Calculator, Text Editor, Brave and Firefox resolved locally. The scan did not open them.
- [Portal session](../clients/linux/scripts/desk_portal.py) requests a nonpersistent [XDG RemoteDesktop](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.RemoteDesktop.html) and [ScreenCast](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.ScreenCast.html) grant. The [worker](../workers/jobs/vision_desktop_agent.py) uses only monitor streams that match compositor geometry. It rejects mirrored or ambiguous assignments, partial grants and revocations. The former private capture and raw virtual input fallback paths are removed.
- **Sharing scope** — Desktop vision tasks process pixels from selected monitors and can send frames to the configured coordinator and vision model. Use a disposable workspace with private material removed. Foreground checks do not redact unrelated background pixels. Recognized browsers, terminal windows and private controls are blocked in desktop vision. Use the separate browser worker for web tasks. Gesture practice itself never requests screen sharing.
- [Input checks](../clients/linux/scripts/desk_input.py) bind work to one controller, an unlocked local session, the screen layout and foreground window. The worker checks visibility, focus, accessible control positions and idle activity before input. Observations expire after 12 seconds. GNOME idle time is an activity signal and cannot reliably distinguish simultaneous system-generated and physical events. Use **Take over** for explicit control.
- [PC agent](../clients/linux/scripts/friday_pc_agent.py) checks cancellation between lease renewals at 120 ms intervals. A lost renewal or local Stop terminates the child. Pending keys and buttons receive release requests in reverse order. Grant loss also ends the session. Release timing on a real compositor remains unmeasured.
- Rust Assist uses the same local focus inspector, rejects mid-burst changes and clears its input records on errors. The Rust CLI Stop file is observed by the Python worker. The PC service still requires the matching repository worker at its configured project root. Use the matching coordinator for the new initial takeover-state query and voice guidance.

## Verification

| Check | Result |
| --- | --- |
| Linux Python | 86 passed including app resolution, ownership, focus, idle change, visibility, stale actions, move verification and lease cancellation. |
| Desktop worker | 13 passed including portal denial, timeout, revocation, partial grants, monitor mismatch and scaled coordinates. |
| Rust | 30 passed offline, including same-title window replacement and portal reselection. |
| Go | 15 packages passed with the three socket-dependent tests listed in [D00](evidence-D00.md) excluded. Go vet passed. |
| Packaging | Temporary install and uninstall, packaged imports, mocked voice action routing, actual Rust Stop file invalidating a Python fence in a temporary profile, and diff checks passed. |

## Remaining acceptance

No graphical session bus or webcam was available here. The D04 physical accuracy and latency checks are still open. In a disposable editor, test selecting, scrolling, saving, closing and reopening a sample file. Check the portal prompt, denial and revocation. Try mouse and keyboard takeover, suspend, network failure and monitor removal while a key or button is held. Verify the actual OS release and absence of stale actions. Check the guided move both ways and exercise the separate test browser. Native gesture clicks, desktop drag and automatic third-party window placement remain unavailable. No claim of laptop acceptance is made.
