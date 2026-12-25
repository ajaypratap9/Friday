# FRIDAY Local Host Coordinator & End-to-End Live Verification

## Summary

Configured FRIDAY to run locally on Ajay's Linux desktop as the coordinator (`fridayd` dual-bound on LAN TLS `0.0.0.0:18443` and loopback `127.0.0.1:18080`), upgraded both Admin (`com.ajay.friday`) and Teammate (`com.ajay.friday.teammate`) Android apps, and verified real end-to-end execution across Go, Rust, Workers/Brave Desktop, Gemini REST & Native Audio Duplex WebSocket, and OnePlus `CPH2613` (`6772fcf9`).

## Implemented Architecture & Upgrades

- **Verified Live Provider Config ([`config/providers.live.json`](../config/providers.live.json))**:
  - `chat`: `gemini-3-flash-preview`
  - `plan`: `gemini-3.1-flash-lite-preview`
  - `live`: `gemini-3.5-flash-lite` + Bidi WebSocket `gemini-2.5-flash-native-audio-latest`
  - `fallback`: Groq `openai/gpt-oss-20b`
- **Chat Prompt Intent Router & Auto Task Dispatch ([`chat_dispatch.go`](../internal/httpapi/chat_dispatch.go))**:
  - Routes general Q&A, coding, math formulas, and attached files (`InlineAttachment` image/PDF/text) via `Router.Route(...)`.
  - Routes web/YouTube/Brave requests to durable tasks (`desktop.brave_youtube` / `browser.agent` for Admin; role-scoped `browser.search` for Teammate; Admin-only host/private requests fail closed).
- **Real Gemini Live Audio Duplex Bridge ([`live_duplex_ws.go`](../internal/httpapi/live_duplex_ws.go), [`LiveAudioDuplexClient.kt`](../clients/android/app/src/main/java/com/ajay/friday/call/LiveAudioDuplexClient.kt))**:
  - Pure-stdlib RFC6455 WebSocket upgrade (`GET /v1/live/duplex`) proxying 16kHz PCM mic input & 24kHz PCM native audio output + live transcripts over TLS (`GEMINI_LIVE_KEY` stays strictly server-side).
- **Live Browser Streaming & Admin Takeover ([`browser_stream.go`](../internal/tasks/browser_stream.go), [`live_browser_agent.ts`](../workers/jobs/live_browser_agent.ts), [`LiveBrowserScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/LiveBrowserScreen.kt))**:
  - Visible Brave desktop runner (`/usr/bin/brave-browser`) and isolated Chromium worker stream JPEG frames and execute normalized remote takeover actions (`tap`, `type`, `scroll`, `navigate`, `back`). Takeover input endpoints enforce `requireAdmin` (`403` for Teammate).
- **Device Permission Telemetry & Detail View ([`telemetry.go`](../internal/devices/telemetry.go), [`011_device_telemetry_and_takeover.sql`](../internal/store/migrations/011_device_telemetry_and_takeover.sql), [`DeviceDetailScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/DeviceDetailScreen.kt))**:
  - Both Admin and Teammate push OS-permission-gated telemetry (`notifications`, `contacts`, `location`, `gallery`, `summary`) to `POST /v1/devices/self/telemetry`.
  - Admin inspects all workspace + supervised `team:*` devices via `GET /v1/devices` and `GET /v1/devices/{id}/telemetry`.
- **Android UI & Sync Upgrades**:
  - Rich Markdown/Heading/Code-block/Formula rendering ([`RichContent.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/RichContent.kt)).
  - File attachment preview box above chat composer (image thumbnails + file-type cards) and outbox stale-draft clearing ([`ChatScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/ChatScreen.kt), [`Outbox.kt`](../clients/android/app/src/main/java/com/ajay/friday/data/Outbox.kt)).
  - Authentic dark-mode Phone Call UI ([`SecondaryScreens.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/SecondaryScreens.kt)) enabled on both Admin & Teammate.
  - Bundled public CA (`friday_ca.crt`) with `network_security_config.xml` and local install wrapper [`friday-coordinator.sh`](../packaging/linux/friday-coordinator.sh).

## Verified Checks

- **Go (`go test -race ./...`)**: All packages passed (`0` failures).
- **Rust (`clients/linux`)**: `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, and `cargo test` passed (`0` failures).
- **Workers (`workers`)**: `npm run typecheck` (`tsc --noEmit`) and `npm test` (`10` passed, `0` failed) passed.
- **Android (`clients/android`)**: `testAdminDebugUnitTest` (`17` tests, `0` failed, `0` skipped), `testTeammateDebugUnitTest` (`17` tests, `0` failed, `0` skipped), `assembleAdminDebug`, `assembleTeammateDebug`, and `lintAdminDebug` passed.
- **APK Secret Scan**: `app-admin-debug.apk` and `app-teammate-debug.apk` scanned with `0` leaked API keys, tokens, or passwords.
- **Desktop Brave + YouTube Live Proof**: Dispatched `Open Brave browser on my laptop, search YouTube and play latest Marvel trailer` via LAN TLS (`https://192.168.1.13:18443`); task streamed 34 JPEG frames and played `Avengers: Doomsday | Final Trailer` (`https://www.youtube.com/watch?v=Wb8Tq_HD4E8`).
- **Gemini Live Audio Duplex E2E**: Connected `wss://192.168.1.13:18443/v1/live/duplex` (`HTTP 101`) using `gemini-2.5-flash-native-audio-latest`; received `105,600` bytes of 24kHz PCM audio and live `ai_transcript`.
- **LAN Firewall Note**: On this Ubuntu host, `ufw` is active and blocks inbound Wi-Fi TCP `18443` until owner allows it (`sudo ufw allow from 192.168.1.0/24 to any port 18443 proto tcp`). USB ADB testing uses `adb reverse` cleanly.
