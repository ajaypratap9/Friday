# D09 · Release and call latency checks

30 December 2026 · [Release plan](desk-phases/D09-Release.md) · [Phone setup](evidence-D08.md)

**Result** — Admin and Team Android debug APKs built and verified. On-device latency and the long-duration desk trial remain unverified. No VPS or app-store deployment was made.

## Android 0.9.4 · version code 7

| Build | Package | Bytes | SHA-256 |
| --- | --- | ---: | --- |
| [app-admin-debug.apk](../clients/android/app/build/outputs/apk/admin/debug/app-admin-debug.apk) | com.ajay.friday | 17879691 | ad2660436d20dd697c91aba9bb3b3be4ad6456c1a04d04247ddb5d3e41c12a56 |
| [app-teammate-debug.apk](../clients/android/app/build/outputs/apk/teammate/debug/app-teammate-debug.apk) | com.ajay.friday.teammate | 17879703 | b9ade4a31ca3e72435b9532e9d9fcbacac51fdc98f5e511d792bf11fbc2d1884 |

Both signatures match the previous local 0.9.3 debug builds. The APKs passed signature, alignment, package, version, mic declaration, call path and DEX checks. The existing packaging check found no matches for its configured secret values. Install over a build with the same signing certificate. Do not remove an installation with a different signer without preserving its data.

The supplied builds use authenticated polling. Firebase Messaging 24.1.2 and Core-Telecom 1.0.0 were absent from the offline dependency cache and Google Maven was unreachable here. Keep the app or its sync service running for incoming offers. Closed-app push requires the separate native build and provider setup. The call-audio implementation is common to both variants.

## Voice path

- Outgoing calls start microphone capture alongside connection setup. Incoming calls wait for microphone permission and a winning claim. The Android upgrade request now includes the encoded call ID and sends the media ticket in its own header.
- Capture, socket upload and playback run independently. PCM16 mono uses 640 bytes per 20 ms at 16 kHz. Before readiness the client keeps ten frames of leading quiet audio, then at most 150 frames including speech in RAM. Startup longer than three seconds can lose older speech. Once drained, live upload queues at most eight frames. Mute and Stop invalidate unsent frames. No microphone samples are written to disk by the queue.
- The client sends each masked WebSocket frame in one write. The server overlaps connection and memory retrieval. Graph lookup has 150 ms and the full recall wait has 350 ms. Slow optional memory can be missing from a call. Incoming greeting instructions are queued before the server sends ready. Server changes take effect after deploying the updated coordinator.
- Hanging up ends the current invite or session. It no longer cancels an unrelated task from the top of the task list.

### Phone measurement

Use one phone at a time. Grant microphone permission, sign in and start or answer a real call. Speak a short phrase immediately, try normal and speakerphone routes, interrupt a spoken reply, then mute and hang up. Check whether the first word is transcribed and that the microphone indicator turns off. Repeat on Wi-Fi and mobile data. Capture only the numeric events below during the test. Stop logcat with Ctrl+C.

```sh
adb logcat -v raw -T 1 -s FridayVoice:I
```

For aggregate p50 and p95 over the matching events still present in the device log, run from the repository root.

```sh
adb logcat -d -v raw -s FridayVoice:I | python3 clients/linux/scripts/desk_release.py --voice-log
```

| Event | Timing origin |
| --- | --- |
| claim_ms | Answer tap to successful server claim, incoming only |
| mic_first_ms | Audio client start to first successful recorder read |
| upgrade_ms | Audio client start to WebSocket upgrade |
| ready_ms | Audio client start to model readiness |
| first_upload_ms | Audio client start to the first socket write of mic audio |
| reply_audio_ms | Audio client start to the first received audio packet, including a proactive greeting |
| upload_drops | Count of dropped audio buffers at Stop |

Incoming tap-to-mic time is claim time plus client startup and mic initialization. A first buffer can be silent. First reply audio is not a measure of transcription accuracy or end-of-speech latency.

## Automated record

Base revision f79919ab8c1c8f49ed4720cad834271ea047566f with workspace changes. Linux x86_64 kernel 7.2.15+kali-amd64, Python 3.14.6, JDK 21 and Gradle 9.8.2. Wayland was reported, but the logical display layout and camera permission were unavailable. No private recordings or images are included.

| Input and expected result | Observed |
| --- | --- |
| Slow simulated graph sidecar, local sockets, claimed invite, fake model and synthetic frame. Setup should continue before the 1.2 s sidecar finishes. | 10/10 passes. Setup p50 152.96 ms, p95 158.15 ms. First intact frame at the fake model p50 153.66 ms, p95 160.71 ms. These exclude actual Android, VPS and model latency. |
| Kotlin startup queue, mute, hangup, reused capture buffer, slow uploader and encoded invite URL | 5 JUnit tests passed using the cached Kotlin compiler. |
| Full Go test suite and focused go vet | 15 packages passed with tests. Vet passed. |
| Linux simulated lock, battery, permission denial, screen changes, drag release, arrival, offline Stop and recovery | 117 Python tests and 30 Rust tests passed. |
| Browser private view and guest game with synthetic devices | Chromium smoke test passed. |
| D00 passive probe comparison | D09 wall 281.25 ms, CPU 148.29 ms, peak RSS 31504 KiB. D00 wall 195.61 ms, CPU 152.68 ms, peak RSS 31052 KiB. Single runs under different loads cannot establish a performance trend. |

## Reproduction

```sh
go test -count=1 ./...
go test ./internal/httpapi -run '^TestVoiceStartWithSlowRecall$' -count=10 -v
python3 clients/linux/scripts/desk_release.py --check
cargo test --locked --offline --manifest-path clients/linux/Cargo.toml
python3 clients/linux/tests/smoke_friends.py
(cd clients/android && ./gradlew -PFRIDAY_POLL_ONLY=true :app:assembleAdminDebug :app:assembleTeammateDebug)
python3 packaging/android/verify-voice.py --polling-only
bash packaging/android/verify-release.sh
```

## Outstanding physical gates and rollback

The 24-hour idle observation and seven-day supervised pilot were not run. For each mode use the actual desk PID, and separately record greeting errors, stale clicks, camera light, dropped frames, input delays and recovery. The sampler reports the target process only. It never changes camera, lock or power settings. A completed observation is not a hardware pass.

```sh
python3 clients/linux/scripts/desk_release.py --pid "$DESK_PID" --mode idle --seconds 86400 --interval 30
```

Repeat for presence, gestures and rendering. Check real lock and unlock, HDMI disconnection during drag, a cloud job across suspend, an offline Stop, a busy camera and repeated permission denial. Verify the private screen stays hidden, local input releases and results reconcile exactly once. Establish live hardware baselines before changing inference resolution. No live power draw or gesture throughput is inferred from simulations.

For recovery, disarm native input, return to gesture preview and choose End tracking. Select Camera Off and disable the AC override. Restore the known working desktop agent while preserving task evidence and revocations. Do not roll back the coordinator database to undo a client change.
