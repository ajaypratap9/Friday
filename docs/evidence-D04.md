# D04 · Gesture practice

29 December 2026 · [Phase brief](desk-phases/D04-Gestures.md) · [Camera setup](evidence-D01.md) · [Screens](evidence-D03.md)

Implemented in the local checkout. Physical acceptance remains open. The red pointer and every gesture action stay inside FRIDAY. The gesture code never sends an OS click or keystroke.

![Generated practice board with a simulated index point and a 40-pixel target](D04-practice.png)

## Start

From the repository root, run the panel in an unlocked GNOME session.

```sh
python3 clients/linux/scripts/panel_gtk4.py --gestures
```

Open **Gestures**. Keyboard practice works without a camera or model. Use the arrow keys to move ten logical pixels, Enter to select and N to cycle through logical screens. Keyboard scores are separate. Reset clears both scores.

For hand tracking, run the optional setup once on a networked laptop.

```sh
bash clients/linux/scripts/friday-setup-hands
```

The script uses Python 3.12 with venv or uv, pip, and curl. It installs the [MediaPipe Python runtime](https://pypi.org/project/mediapipe/0.10.21/) in a dedicated environment and fetches Google's [Hand Landmarker task](https://storage.googleapis.com/mediapipe-models/hand_landmarker/hand_landmarker/float16/1/hand_landmarker.task). Files live under `$XDG_DATA_HOME/friday/hands`, normally `~/.local/share/friday/hands`. Setup ends with 60 timed blank frames after five warmup frames. The [inference helper](../clients/linux/scripts/desk_hands.py) uses the [video interface](https://developers.google.com/edge/mediapipe/solutions/vision/hand_landmarker?tab=Python) in a separate local process. No camera is opened by the setup command. Starting the panel does not install anything.

## Practice with the webcam

1. Connect the charger, open the lid and turn off Presentation. Choose the pointing hand and press **Start tracking**. The camera opens for local passive tracking even with Desk Mode off. If prompted, check the physical webcam light and click **LED is on** before arming. If the light stays off, press **Camera Off**. This check lasts only for this run. It never enables Desk Mode or login startup. A previously approved Desk stream skips this prompt. Show your whole hand and look for **Right hand tracked** or **Left hand tracked** and a red pointer.
2. **Swap L/R** starts enabled for this camera. Turn it off if another camera reports reversed labels. Changing hands, swapping labels or toggling the two-hand viewer keeps the camera session open and clears pending gestures. **Mirror preview** starts enabled and can be switched off. The 352 × 264 image shows the 21 joints of each detected hand on its own inference frame, the thumb–index line, side score, fingertip gap in 640 × 480 camera pixels, action and result rate. The camera image is limited to the focused, unmirrored laptop panel assigned to Controls. The practice canvases display only graphics. **All screens** asks GNOME to show one canvas per logical screen. If placement fails, use the embedded panel.
3. Press **C** once to start, then point comfortably at markers 1 through 5 and press C at each marker. Gold shows raw position and red shows the smoothed result. Use **N** to repeat on another screen. Calibration is in memory per hand and display and clears on layout changes.
4. Press **G** or **Enable / pause** to arm. If the hand is missing the board waits for it. Confirm **ARMED** on the board. Keep the other fingers curled and separate thumb and index, then touch and release once to select. Hold for 250 ms and move to drag, then release to drop the gold marker. Move the extended index and middle fingers vertically to scroll the target and rail or sideways to switch between connected screens. Lower the middle finger to end a scroll or sweep. An open palm pauses the board after the adjustable delay.
5. For the [D07 motion model](evidence-D07.md), select **Two-hand model viewer** and start tracking again. Show both index fingers. Once the red and mint dots appear, press **G**. Spread or close the gap to zoom. Move both hands sideways together to rotate. Selecting the viewer resets the practice round.
6. **G** pauses. **Esc** ends tracking. **End tracking** releases the temporary webcam or returns a previously approved Desk camera to low-rate monitoring. **Camera Off** or **Ctrl+Shift+K** releases the webcam and clears any saved approval.

## Timing and cancellation

- A single GStreamer stream requests 640 × 480 RGB at up to 30 fps. The arrival detector only runs with its own Desk approval. There is one outstanding hand inference. Frames arriving while busy are replaced by the newest frame.
- Single-hand tracking is the default. Sustained slow inference halves each input dimension. Eight seconds without a tracked hand reduces inference frequency. There is no hand-absence or foreground LED countdown. The next visible hand restores passive pointing automatically. Use G to re-arm after a loss. A hung detector is restarted with a bounded retry delay while camera and focus checks remain valid.
- A brief missing result holds the last drawn point for up to 250 ms from the last good frame and clears pending actions immediately. A sudden wrist jump, an old layout, mouse override, focus loss and results at least 250 ms old interrupt gestures. Re-arm with G after recovery. Stop and camera loss discard pending work. Neither camera frames nor landmark sequences are saved by this feature.
- Live indicators include recent result frequency, inference duration and rolling p95 time from the GStreamer frame timestamp to drawing the pointer. This software measurement excludes camera exposure and final screen presentation.

## Verification

| Check | Result |
| --- | --- |
| Automated tests | 76 Linux client tests, including 21 focused gesture tests, and 7 desktop worker tests passed. |
| Generated motion | 50 scripted target selections across two simulated boards scored 50 hits without duplicates. 36,000 passive samples representing 30 minutes at 20 fps triggered zero actions. |
| Generated video | A four-second sample after one second of warmup produced 80 RGB frames and 13 arrival updates. Capture-to-poll p95 was about 18.5 ms. This excludes model inference and display latency. |
| Failure paths | Tested stale and out-of-order results, layout changes, hand loss, pause, missing camera, focus loss, pre-arm results, slow inference fallback, locked session, call pause and mirror suppression. |
| Packaging | Temporary install, import without the optional runtime, executable check, uninstall, shell syntax and diff checks passed. |

```sh
python3 -m unittest discover -s clients/linux/tests -p 'test_*.py'
python3 -m unittest discover -s workers/tests -p 'test_desktop*.py'
```

### Still open before D05

The workspace could not download MediaPipe or the model. There was no webcam, usable graphical display or GNOME session bus. The actual hand model, live GTK windows and hardware latency remain unverified. The image above was rendered off-screen from synthetic coordinates.

On the laptop, check at least 45 correct selections in 50 real attempts across both displays, no duplicate selections and p95 physical motion-to-pointer time below 150 ms. Check 30 minutes of ordinary talking, typing and drinking while unarmed for zero actions. Repeat with HDMI unplug during drag, a covered lens, lock and resume, presentation mode, mouse takeover, Stop and Camera Off. Keep the gesture pointer inside the practice board until those checks pass.
