# D01 · Local camera and power

28 December 2026 · [Phase scope](desk-phases/D01-Desk-Mode.md) · [D00 inventory](evidence-D00.md)

**Status** — Local implementation and offline tests passed. The real GNOME session and physical camera still need acceptance checks. This run left the host camera, login configuration, power settings, deployed agents and VPS untouched.

## First local setup

From the repository root in the signed-in GNOME desktop, open the panel.

```sh
python3 clients/linux/scripts/panel_gtk4.py
```

1. Connect the charger and open the lid. Enable **Desk Mode · start at login**. This adds a per-user login launcher. The panel must stay open during use. Minimizing it is fine. Closing it ends the current session and releases the AC override.
2. Choose **Test camera · 10s**. Confirm **LED is on · Enable** only after seeing the physical camera light. If the LED is missing or unreliable, press **Camera Off**. Unconfirmed tests expire. A camera model or port change requires another check.
3. **Stay awake on AC** is optional. It temporarily sets the GNOME AC inactivity timeout to zero. Screen blanking, lock policy, battery timeout, lid policy and manual sleep remain under system control. Unplugging, reported critical battery, a closed lid or missing session status pauses camera use and releases the override.
4. Locking pauses the camera by default. **Keep active camera while locked** allows an already approved stream to continue while the active session and privacy policy permit it. No new stream starts while locked. Input stays blocked. True suspend ends capture. After resume, FRIDAY rechecks the session and device before reopening.
5. **Pause for call** releases the camera. Choose **Retry / Resume** after the call. A competing open of the same device also triggers release after the stream is ready. This is best effort. Some camera clients may need another attempt, and a call that never opens that device cannot be detected this way.

| Panel control | Effect |
| --- | --- |
| Camera Off · Ctrl+Shift+K | Revoke saved camera approval and drop the current frame. Desk Mode can stay enabled. |
| Stop · Ctrl+Shift+Escape | Cancel pending local desktop actions and signal the PC agent to close its managed voice card. Camera preference remains unchanged. |
| Disable Desk Mode | Stop capture, clear approval, restore the owned AC setting and remove the desk login launcher. |

Shortcuts are local to the focused panel. The updated agent and desktop worker must run as the same Linux user with the same state directories for local cancellation to propagate. In-flight operations cannot be undone. The worker checks cancellation between actions and before applying delayed model replies. It releases held keys and buttons. A power transition records a local cancellation boundary, not a resumable copy of the task. Job orchestration and greetings belong to later phases.

## Data and recovery

- [Camera](../clients/linux/scripts/desk_camera.py) verifies a streaming V4L2 capture node, skips metadata devices and uses a bounded GStreamer appsink. The newest 320×240 grayscale frame is available in memory at a target of 3 fps. There is no camera upload, preview file, recording or identification model. Setup currently expects one webcam and raw video support.
- [Desk controller](../clients/linux/scripts/desk_mode.py) uses a per-user owner lock. [Power](../clients/linux/scripts/desk_power.py) uses the local logind session and a short sleep delay for cleanup. The AC override uses the installed GNOME power schema. A second screen can go blank normally.
- State lives under `$XDG_STATE_HOME/friday-desk`, normally `~/.local/state/friday-desk`. Preferences, the camera model/port approval hash, the cancellation boundary and the AC recovery journal contain no frames. The opt-in launcher lives under `$XDG_CONFIG_HOME/autostart/friday-desk.desktop`.
- The profile records the original AC timeout and whether it was explicitly set before writing. Restoration preserves later nonzero user changes. After an abrupt process kill the timeout may remain overridden until the next panel launch. Reopen the panel and turn off **Stay awake on AC**. If recovery is unavailable, retain `original-ac.json` and check GNOME Power before removing state.
- [Cancellation checks](../clients/linux/scripts/desk_safety.py) invalidate pending desktop work on Stop, lock, unplug and sleep. No stored input is replayed on wake.

## Verification record

| Check | Result |
| --- | --- |
| Linux desk tests | 24 passed, including the 8 D00 tests. Covered LED timeout, single owner, persistent Off, session loss, mock idle, unplug, lid, critical battery, lock, resume, camera conflict, permission denial, replacement hardware, settings rollback and crash recovery. |
| Real GStreamer processing, generated video | 6 frames over approximately 2 seconds, 76,800 bytes per grayscale frame. The automated duration test also passed. Actual webcam latency is unknown. |
| Desktop worker tests | 4 passed. The mock model returned a click after simulated suspend and resume. The worker cancelled it and closed the backend. |
| Rust | 28 passed. Formatting and Clippy passed. The packaged Stop command worked outside the checkout. |
| Package | Installed and uninstalled in both a temporary prefix and a disposable home. The owned autostart entry was removed. GTK imports passed. |
| Privacy checks | Generated frame canary absent from temporary state files. Camera source and sink run locally. Live network and storage inspection remains pending. |

```sh
python3 -m unittest discover -s clients/linux/tests -p 'test_desk*.py' -v
python3 -m unittest discover -s workers/tests -p 'test_desktop*.py' -v
(cd clients/linux && cargo fmt --check && cargo test --locked --offline && cargo clippy --locked --offline --all-targets -- -D warnings)
```

## Physical acceptance still open

The workspace could read the Linux power and camera inventory. It had no mapped camera node and could not connect to logind, dconf or a GUI display. Xvfb also failed to bind its sockets. No host sleep, actual camera access or device input was attempted.

- Check the rendered panel and physical LED during setup, blanking and Camera Off. Verify loss of approval after restarting the panel.
- Test idle beyond the original AC timeout. Check display blanking, normal lock, explicit suspend, unplug and lid close separately. Confirm restoration in GNOME Power and zero repeated input after resume.
- Test an actual video call, a denied camera and a busy camera. Verify camera release, inspect redacted traffic and check disk writes without storing any images.
- Check Stop with the updated local agent and voice card. Confirm the panel starts at the next sign-in only after opt-in.

The actual greeting and visit detection are [D02](desk-phases/D02-Arrival.md). Live gestures are [D04](desk-phases/D04-Gestures.md).
