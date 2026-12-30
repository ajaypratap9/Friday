# FRIDAY • One desk, two screens, one conversation

**Final build plan for Ajay · 28 December 2026 · Kali Linux / GNOME Wayland · No new hardware**

**First experience** — Tum desk par aate ho. Screen black hai, charger connected hai, laptop awake hai. Ek baar awaaz aati hai, “Welcome back. Wahi se continue karein?” Unlock ke baad left screen par Axe Animation ka preview aur right screen par last verified shot, pending change aur controls dikhte hain. Tum kehte ho “Friday, hands on.” Index finger se frame select karte ho, pinch se pause karte ho aur bolte ho “Is gear ko slow motion mein dikhao.” HDMI nikaalte hi controls laptop par aa jaate hain. Purana click repeat nahi hota.

This is a **planned demo**, not a report of installed features. No new sensors, lights, hub, projector, second PC or phone are required for the desk experience. Your existing VPS supports cloud work. The original [build requirements](../FRIDAY-Build-Plan/PRD.md), [code audit](FRIDAY-Office-Plan.md) and [36 feature ideas](FRIDAY-Flat-Lab.md) remain reference material. Follow the phase order below for the revised build.

## 1. What the desk has

| Observed | Design consequence |
|---|---|
| Kali Linux, GNOME on Wayland, approximately 8 GB RAM | Keep presence, gesture input, display mapping and Stop local. Run only one heavy local job at a time until benchmarked. |
| HP HD Camera listed under two video nodes on the same USB device | Probe capture capabilities at setup and select one image stream. Camera frames were not accessed during planning. |
| Two connected, enabled outputs, internal eDP and external HDMI | Discover active logical screens at startup and after each change. A mirrored pair is one workspace. |
| Saved GNOME profile places HDMI left at 1600×900, scale 100%, and the primary laptop right at 1920×1080, scale 125%, with a vertical offset | Use this layout as the first test fixture. The live compositor layout could not be queried from this workspace. Never hardcode screen numbers, connector spelling or geometry. |
| Linux selects s2idle for suspend | Real suspend freezes the local process. Camera-based arrival detection requires an awake laptop. |

## 2. What “always available” means

**Desk Mode** is an explicit local setting. Once enabled, it starts with the signed-in graphical session. Keep the lid open and use external power for unattended availability. Allow screen blanking and normal lock. Suppress only automatic idle suspend while this mode is active on AC. Do not block deliberate sleep, shutdown, critical battery protection or lid policy. Restore the previous power behaviour on exit. No synthetic mouse activity.

| Laptop state | Webcam and greeting | Computer control |
|---|---|---|
| Awake, unlocked | Lightweight local detection. Greet once per real return. | Gestures available when armed. Normal keyboard and mouse always win. |
| Display blank, laptop awake | Continue presence checks if the session permits. Greet through the speaker. Request display wake only through supported desktop behaviour. | Wait until screen visibility, unlock and target are verified. |
| Locked | Only local anonymous arrival detection if GNOME and camera policy permit. Otherwise wait for unlock. Generic greeting only. | No screen capture, input, private briefing or automatic unlock. |
| Manual sleep, suspend, hibernate or power off | Local vision and speech unavailable. VPS can continue eligible cloud tasks. | Resume checks reconnect the camera, rebuild display mapping and clear stale inputs. |
| Charger disconnected | Release the AC-only idle override. Normal battery sleep settings apply. | Reduce camera workload while awake. |
| Camera busy, covered, denied or muted | Display the reason. Voice and keyboard remain usable. | Stop gesture input and release held buttons. Never interrupt a call to reclaim the camera. |

The webcam is a local sensor. Use a visible activity indicator, a persistent Camera Off switch and a keyboard shortcut. An explicit off choice survives restarts. No default recording, cloud video or remote camera activation. The desk camera is independent of a phone's call camera and a browser's screen share.

## 3. Live gesture vocabulary

Start with a red pointer in preview mode. Calibrate comfortable reach, handedness and mirroring with five targets per screen. “Friday, hands on” or a local shortcut arms real input after unlock. A deliberate activation pose can be added after false-trigger testing. Each gesture has one meaning per visible mode.

| Gesture or command | Desktop | 3D or media viewer |
|---|---|---|
| Index finger points | Move red pointer within the selected screen | Highlight the component or timeline position |
| Thumb and index touch then release | Single click, once per pinch | Select the highlighted part or toggle the selected control |
| Pinch, hold and move | Drag with an obvious held indicator. Release to drop. | Scrub timeline or move selected part |
| Two fingers move vertically | Scroll | Adjust timeline scale |
| Two hands move apart or together | Disabled by default outside a supported view | Zoom the model |
| Pinch and rotate wrist | Disabled outside a supported view | Rotate selected model |
| Two-finger sideways sweep | Change active screen with a visible destination preview | Change preview screen |
| “Friday, move this left” | Move the selected window if supported. Verify its final location. | Send the selected model or clip to the other display |
| Open palm held | Pause input and release held buttons | Pause the preview and disarm input |
| “Friday, stop”, panel Stop or local shortcut | Cancel input and playback immediately, including queued actions | Same independent Stop path |

Use smoothed pointer motion, pinch thresholds relative to palm size, separate press/release thresholds, and one action per full gesture. Drop late frames. Tracking loss, actual mouse movement, lock, focus change or a new monitor layout cancels active input. A new pinch must begin after recovery. No gesture alone authorizes a payment, deletion, outgoing message, permission change or deployment.

## 4. Adaptive screen layouts

| Activity | External screen, if extended | Laptop screen |
|---|---|---|
| Return | Red arrival animation after unlock | Private briefing and Resume |
| Development | Browser and responsive preview | Editor, test results and FRIDAY controls |
| Research | Evidence board, timeline and diagrams | Questions, citations and source viewer |
| Axe Animation | Large 3D model or video | Shot list, transport and render progress |
| Friends | Game, voting or shared demo | Host controls, personal details hidden from the shared surface |
| System review | Device overview and redacted service health | Approvals, task history and private details |

**One screen** uses a main canvas with a collapsible side panel. **Two mirrored screens** use one public-safe canvas. **Three or more** add an optional sources or monitoring view. **Unknown layout** uses the current FRIDAY window only and disables coordinate automation until verified. During a display change, stop input first, refresh geometry, restore visible panels, then re-arm. Never move an unrelated app just because a cable changed.

## 5. Build phases

Each phase has its own implementation brief, failure handling and acceptance checks. Follow the linked files in order. The first useful release is D04. D05 adds real system-wide control on supported surfaces.

| Phase | Deliverable | Release proof |
|---|---|---|
| [D00](desk-phases/D00-Probe.md) | Baseline, device probes and regression fixtures | Correct capabilities and an honest unavailable state |
| [D01](desk-phases/D01-Desk-Mode.md) | Local camera ownership, power and privacy | Blank screen while awake, true sleep respected |
| [D02](desk-phases/D02-Arrival.md) | Arrival, greetings and voice interruption | One greeting per return and zero private speech while locked |
| [D03](desk-phases/D03-Displays.md) | Dynamic monitor inventory and responsive layouts | Correct placement after unplug, replug, scaling and mirroring |
| [D04](desk-phases/D04-Gestures.md) | Real-time red pointer and gestures inside FRIDAY | Hands-free dual-screen demo, no native clicks yet |
| [D05](desk-phases/D05-Desktop.md) | OS control with focus checks and independent Stop | Select, scroll, drag and move a test window safely |
| [D06](desk-phases/D06-Brain.md) | Reliable tasks, voice, memory and fast browser | Resume after a crash, no false success or repeated effect |
| [D07](desk-phases/D07-Skills.md) | Skills, research, defensive analysis and creative studio | Sources lead to a verified model, report and editable slides |
| [D08](desk-phases/D08-Friends.md) | Companion apps, calls, dashboards and multiplayer | One answered call, private screens protected and sessions revocable |
| [D09](desk-phases/D09-Release.md) | Full desk pilot and performance tuning | Fault tests, overnight idle and seven-day pilot results |

## 6. Where all 36 features went

Numbers match the [original feature list](FRIDAY-Flat-Lab.md). Physical effects are adapted to the screens and speakers already present.

| Original ideas | One-desk implementation | Phases |
|---|---|---|
| 01–04 | Red greeting travelling across displays, one audio output, conversation handoff between windows, quiet mode | D02–D03 |
| 05–08 | Interactive desk model, saved layouts, guest view and offline controls | D03, D06, D08 |
| 09–12 | Throw to monitor, air controls, user-triggered webcam object view, exploded model on external display | D04–D05, D07 |
| 13–16 | On-screen control deck, keyboard shortcuts replacing NFC, screen-edge progress replacing LEDs, project rewind | D03–D06 |
| 17–20 | Evidence board, opposing research, public clip verification and tracked updates | D07 |
| 21–24 | Defensive incident replay, synthetic investigation game, isolated skill review, three comparable prototypes | D07–D08 |
| 25–28 | Sketch capture, animated mechanisms, Axe Animation workflow, six matching outputs | D07 |
| 29–30 | Ask selected documents, queue renders locally or use an authorized worker when available | D06–D08 |
| 31–36 | Mystery game, shared memories, build roulette, cinema border, recap and gesture-controlled multiplayer puzzle | D08 |

Actual multi-room audio, physical lighting, projection and extra computing capacity require their respective devices. The desk substitutes run on existing screens. The software is usable solo. Friends may optionally join from their own devices.

## 7. Reference checks

- [Linux suspend states](https://docs.kernel.org/admin-guide/pm/sleep-states.html), [GNOME automatic suspend](https://help.gnome.org/gnome-help/power-autosuspend.html) and [screen blanking](https://help.gnome.org/gnome-help/display-blank.html).
- [GDK monitor list](https://docs.gtk.org/gdk4/method.Display.get_monitors.html), [Mutter window movement](https://gnome.pages.gitlab.gnome.org/mutter/meta/method.Window.move_to_monitor.html) and [Wayland RemoteDesktop portal](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.RemoteDesktop.html).
- [MediaPipe face detection](https://ai.google.dev/edge/mediapipe/solutions/vision/face_detector/python) and [hand landmarks](https://ai.google.dev/edge/mediapipe/solutions/vision/hand_landmarker/python). Benchmark available runtimes on the actual laptop. Face detection alone cannot identify Ajay.
