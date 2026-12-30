# D08 · Friends, calls and companion devices

The desk and guest canvas work without a phone. The coordinator needs the new migration before any D08 client is used. Back up the database before rollout. Migration 015 removes previously stored location rows without a sharing deadline. New coordinates disappear on Stop, expiry, revocation or 60 seconds without a current fix. A phone offline during Stop cannot send the cancellation until it reconnects.

## Linux desk

Run from the repository root in a signed-in GNOME session.

```sh
python3 clients/linux/scripts/panel_gtk4.py
```

Turn on **Desk Mode** to enable its existing sign-in entry. The panel starts a loopback web service on a random port. Click **Admin web** on the private built-in primary display. The browser receives a random session key in a fragment and clears the fragment immediately. The signed-in PC agent handles the coordinator credential. The dashboard requests only the read-only admin projection. Opening another session invalidates the previous link.

Camera mode and screen geometry come from the desk panel. Device presence and reported capabilities, work counts, pending approvals, calls and active location fixes come from the coordinator. The north-up relative plot uses an approximate grid, with no street tiles or third-party requests. Camera frames never enter this dashboard. The web page clears on hide and after a failed refresh. Locking, mirroring, topology changes, disabling Desk Mode, and Presentation invalidate access. Switch on Presentation and wait for the private page to clear before sharing the screen. An unavailable coordinator is shown as offline.

**Friends · local play** enables Presentation and opens a separate offline page. Direct launch is also possible on an already public display.

```sh
xdg-open clients/linux/scripts/desk_friends.html
```

Pass the keyboard between players. In Signal, use 1–9 to toggle the numbered cell and its four immediate neighbours. Solve Mystery by revealing the three statements. Spin a build challenge or add room memories. C toggles cinema bars. Reload clears the session. No QR, remote desktop input, saved memories or personal account is needed.

## Phone setup

Use an HTTPS coordinator. Protect the database and backups, which contain provider registration tokens. The call dispatcher runs in fridayd independently of the local PC worker. The reminder loop also starts without a development worker and processes enrolled accounts with proactive permission.

| Setting | Where it belongs |
| --- | --- |
| FRIDAY_FCM_PROJECT | Coordinator environment, Firebase project ID |
| FRIDAY_FCM_ACCESS_FILE | Coordinator environment, path to a secret file containing only a current OAuth access token. Use a credential manager to refresh it before expiry. The sender rereads this file for each send. |
| FRIDAY_APNS_BUNDLE | Coordinator environment, production iOS app bundle ID without the VoIP suffix |
| FRIDAY_APNS_CERT, FRIDAY_APNS_KEY | Coordinator environment, paths to the production VoIP certificate and private key |
| GEMINI_LIVE_KEY | Coordinator environment for the existing duplex voice service |

For Android, register both application IDs in the same Firebase project. Supply the four Android client values below in local Gradle properties, once for each prefix. Never bundle service-account credentials or OAuth tokens.

| Prefix | Application ID | Suffixes |
| --- | --- | --- |
| FRIDAY_ADMIN_ | com.ajay.friday | GOOGLE_APP_ID, GOOGLE_API_KEY, GCM_DEFAULTSENDERID, PROJECT_ID |
| FRIDAY_TEAMMATE_ | com.ajay.friday.teammate | GOOGLE_APP_ID, GOOGLE_API_KEY, GCM_DEFAULTSENDERID, PROJECT_ID |

```sh
cd clients/android
./gradlew :app:assembleAdminDebug :app:assembleTeammateDebug
```

The default source set includes Firebase Messaging, Core-Telecom and CallStyle. The optional offline diagnostic build uses `-PFRIDAY_POLL_ONLY=true`. It omits FCM and Telecom and cannot test closed-app delivery. Sign in, allow notifications and microphone access, and enable calls and proactive notifications for the account. Location sharing starts only from the separate Chat action. Permission alone does not grant a lease. A location ping can request a fix during a lease. Background fixes depend on OS permissions and availability.

The iOS implementation in `clients/ios` is a Swift package. The host app must retain FridayCalls at launch on the main queue, supply a signed-in admin or teammate session, configure Push Notifications and VoIP background mode, provide microphone usage text and permission, and implement the audio callbacks. Use the winning ticket as the X-Friday-Media header on the existing duplex WebSocket with the matching call_id. Call signOut before clearing the login. A signed iPhone app and its audio host remain to be built and tested. Production APNs only.

## Delivery and recovery

1. An invite and its relay question are committed together. Android data messages and Apple VoIP pushes contain a call ID and deadline, with no question, media ticket or chat text.
2. Provider acceptance is separate from the phone acknowledgement. A phone acknowledgement confirms local ringing or CallKit presentation. It cannot prove audible sound or that a person heard the call.
3. An atomic answer claim issues a single media ticket. Update the server and Android clients together. Older clients that omit the X-Friday-Media header cannot enter a claimed call. A sibling decline cannot terminate the winner.
4. Expired or declined unanswered relay questions are delivered to the recipient's FRIDAY inbox. The requester gets a status item. Stable client IDs prevent duplicate messages across retries. A force-stopped phone, dead battery, blocked notification channel or missing provider must not be reported as an answered call.

## Volunteer renderer

The admin needs a configured PC agent, owner access and the existing recovery setup for pairing additional devices. Build the client from the repository root on the volunteer computer. It needs no administrator privilege.

```sh
go build -o friday-companion ./cmd/friday-companion
./friday-companion -server https://your-coordinator.example
```

Run this on the Linux admin desk to request one preview.

```sh
python3 clients/linux/scripts/friday-volunteer nebula preview.png
```

Privately pass the one-use pairing ID and challenge to the volunteer. Compare the code from the running client before approval. The key is generated in memory and no bearer or refresh token is issued. The CLI sends only signed status and the RGB pixels of a 160 × 90 sunset or nebula fractal. No shell, remote input, project files, arbitrary rendering or filesystem upload. Stop with Ctrl+C. The admin helper revokes the session after the preview. DELETE /v1/devices/{id} with confirmed owner authentication revokes remotely. Sessions end after at most 15 minutes. A stopped offline client cannot deliver a final heartbeat. The server still expires the session.

## Checks

```sh
go test ./...
python3 -m unittest discover -s clients/linux/tests
# Optional with Playwright and its Chromium installed
python3 clients/linux/tests/smoke_friends.py
cd clients/android
./gradlew --offline -PFRIDAY_POLL_ONLY=true :app:compileAdminDebugKotlin :app:compileTeammateDebugKotlin
```

Go tests cover provider envelopes with a fake HTTP transport, a real SQLite claim race, expiry, missed questions, access restrictions, location leases, signed preview jobs, replay rejection and revocation. Linux tests exercise privacy invalidation with simulated layouts. Chromium smoke testing uses fixture data. The full Go suite passed. All 113 Linux tests passed. A headless Chromium check rendered the location plot, invalidated a private test device on Presentation, and exercised guest turns, mystery, memories and recap. Both Android Kotlin variants compiled in polling-only mode. The default build could not download Firebase and Core-Telecom because Google Maven DNS failed. The volunteer CLI cross-compiled for Linux amd64, Windows amd64 and macOS arm64. A cross-build does not verify execution on another OS.

Before rollout, test two signed-in phones on one account. Lock one and dismiss the other app from recents. Verify only acknowledged devices show ringing, a single winner receives audio, the losing notification disappears, and both stop on expiry. Repeat with a force-stopped app, a revoked endpoint and denied microphone permission. Verify the inbox fallback on both accounts. Test real extended and mirrored monitors. No production push, physical phone, macOS runtime, Windows runtime or live VPS deployment was verified in this workspace.
