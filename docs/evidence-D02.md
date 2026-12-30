# D02 · Arrival and conversation

28 December 2026 · [Phase requirements](desk-phases/D02-Arrival.md) · [Camera setup](evidence-D01.md)

Implemented in the checkout. The camera, application, coordinator and login settings on the host were left unchanged. No deployment or live microphone test was performed.

## Use at the desk

1. Run `python3 clients/linux/scripts/panel_gtk4.py` from the repository root. Follow D01 setup on AC power. Confirm the camera LED only when it is visibly on.
2. Select **Arrival greetings**. This setting is optional. The camera LED trial alone never starts arrival detection. A returning person gets “Welcome back. Continue karein?” through offline speech when the session allows interruptions.
3. For a personalized name, bring the panel to the unmirrored primary laptop display after normal unlock. Choose **Save my face hint** while alone and look at the camera for about two seconds. **Forget face hint** removes the encrypted reference and requests removal of its key. Check the keyring if removal reports a problem.
4. **Presentation · silent** silences automatic speech. The default quiet window is 23:00–07:00 in the laptop's local timezone. The software also checks GNOME notification banners, idle inhibitors, the local voice card and active recording streams reported by PulseAudio/PipeWire. These checks can miss a muted call or screen share. Use the manual control in meetings. Unknown policy status queues a silent card. No deferred greeting plays when the interruption ends.
5. **Last conversation** requests the newest eligible desk voice topic for the current authenticated admin and device. **Read aloud** speaks it on request. **Continue by voice · mic** starts the existing voice card and opens its live microphone session. A camera arrival alone never opens the mic or a network session. The existing wake-word feature is independent.
6. **Stop** cancels local speech and pending card actions. **Camera Off** releases the camera. Neither action deletes the separately approved reference.

## Behaviour and limits

- [Presence](../clients/linux/scripts/desk_presence.py) uses D01's latest grayscale frame. A candidate must stay present for 1.5 seconds. Re-arming requires 30 seconds of sustained absence. Stale frames, interrupted capture, very dark or nearly uniform images and uncertain detections reset the candidate timer. The current random visit ID survives a restart. It is written before speech. An interrupted greeting may be missed to prevent repeats.
- [Arrival controls](../clients/linux/scripts/desk_arrival.py) keep automatic speech generic while locked or uncertain and with multiple detected faces. Enrollment uses six aligned gradient descriptors with a consistency check. The local name hint requires repeated agreement. It is experimental, can be confused by another person or a photo and has no liveness check. It never unlocks a session or grants access. No guest references or camera images are written by the greeting code.
- The optional reference is encrypted with Fernet in `$XDG_STATE_HOME/friday-desk/owner.enc` and its key is stored separately in the default Secret Service collection. Without an accessible keyring the fallback is generic. The visit marker and opt-in setting live in the same state directory, which defaults to `~/.local/state/friday-desk`.
- The private card requires an active, unlocked panel on the unmirrored primary internal display and one detected face. Changing focus, lock, missing frames or additional faces can dismiss it. The preview expires after 30 seconds unless a voice session is open. These are privacy precautions. The signed-in Linux session and coordinator authentication provide access control.
- [Briefing API](../internal/httpapi/desk_briefing.go) uses the last eligible user utterance from a completed desk voice session within seven days, omits common sign-offs and rejects selected sensitive patterns. This is a short topic reminder. It does not reconstruct full chat history, infer completed tasks or replay commands. The selected record is checked again at voice handoff. A changed or unavailable record requires refreshing. The existing coordinator still handles and stores live voice transcripts under its own policy.
- Briefing and voice continuation require a matching updated coordinator, the existing authenticated PC configuration with `FRIDAY_COORDINATOR_URL` over HTTPS and `FRIDAY_DEV_TOKEN`, and at least one completed session tagged by the new card. Untagged calls and other devices are excluded. The offline greeting does not require these settings.
- Runtime dependencies include GTK4 for the panel, GTK3 for the voice card, OpenCV with FaceDetectorYN, NumPy, eSpeak NG's shared library, pw-play, pactl and GNOME session services. The optional name hint uses Python cryptography and libsecret. The packaged [YuNet detector](../clients/linux/scripts/models/face_detection_yunet_2023mar.onnx) was copied from a local cache with its [MIT license](../clients/linux/scripts/models/LICENSE-yunet). Its SHA-256 matches the cached OpenCV Zoo manifest at `8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4`.

## Verification

| Check | Result |
| --- | --- |
| Simulated visits | 20 returns produced 20 distinct greeting IDs and 20 speech requests. |
| Continuous visit | 5,400 simulated observations at 3 fps over 30 minutes, including a restart, produced one greeting. |
| Camera loss, brief absence, lock and groups | No duplicate on reconnect or unlock. Multiple people and locked visits received generic text. |
| Audio | Local synthesis generated 49,161 non-silent PCM samples at 22,050 Hz for the generic line. No speaker playback was attempted. |
| Vision and storage | Real YuNet model loaded and ran on generated blank and noise inputs. Synthetic descriptors passed encryption, reload and deletion with a mock keyring. |
| Automated suites | 39 Linux Python tests including 15 arrival tests and 4 separate desktop worker tests passed. Go vet passed. Tests in 15 Go packages passed with the three local socket tests listed in [D00](evidence-D00.md) excluded. |
| Package and context | Temporary install, imports, model loading, mocked WebSocket handshake and uninstall passed. The API rejected stale continuation and excluded unrelated, expired and sensitive records. |

Run the focused checks from the project root.

```sh
python3 -m unittest discover -s clients/linux/tests -p 'test_*.py' -v
python3 -m unittest discover -s workers/tests -p 'test_desktop*.py' -v
go test ./internal/httpapi -run TestDesk -v
```

## Still open on the physical laptop

The workspace did not expose the webcam node, GUI, GNOME session bus, keyring or live audio. Test 20 real approaches split between normal and dim lighting. Aim for at least 18 correct greetings and no repeats while seated for 30 minutes. Check a friend entering, a face on another screen, a covered lens, a camera conflict, DND, lock, suspend, speaker Stop and reconnect. Confirm the live card never shows private content before unlock. Verify voice continuation against the updated VPS separately. The simulated outcomes do not measure real recognition accuracy.
