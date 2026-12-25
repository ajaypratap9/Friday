# FRIDAY Local Host Coordinator & End-to-End Live Verification

## Summary

Configured FRIDAY to run locally on Ajay's Linux desktop as the coordinator (`fridayd` dual-bound on LAN TLS `0.0.0.0:18443` and loopback `127.0.0.1:18080`, allowed across LAN via UFW), upgraded both Admin (`com.ajay.friday`) and Teammate (`com.ajay.friday.teammate`) Android apps, and verified real end-to-end execution across Go, Rust, Workers, Linux Wayland Vision Desktop, Gemini REST & Native Audio Duplex WebSocket, and OnePlus `CPH2613` (`6772fcf9`) over direct Wi-Fi LAN (`192.168.1.9` -> `https://192.168.1.13:18443`).

## Implemented Architecture & Upgrades

- **Verified Live Provider Config ([`config/providers.live.json`](../config/providers.live.json))**:
  - `chat`: `gemini-3-flash-preview`
  - `plan`: `gemini-3.1-flash-lite-preview`
  - `live`: `gemini-3.5-flash-lite` + Bidi WebSocket `gemini-2.5-flash-native-audio-latest`
  - `fallback`: Groq `openai/gpt-oss-20b`
- **Zero-Hardcoding Vision Computer-Use Agents ([`vision_desktop_agent.py`](../workers/jobs/vision_desktop_agent.py), [`live_browser_agent.ts`](../workers/jobs/live_browser_agent.ts), [`chat_dispatch.go`](../internal/httpapi/chat_dispatch.go))**:
  - LLM intent router (`decideIntent`) dispatches general chat, memory saves, proactive calls, isolated browser automation (`browser.vision_agent`), and real OS desktop control (`desktop.vision_agent`).
  - Desktop vision agent captures real Wayland GNOME pixels via `org.freedesktop.portal.Screenshot`, plans actions via Gemini Vision (`0..1000` grid), and executes real pointer/keyboard/hotkey input via `/dev/uinput`.
- **Light Theme UI, Branded Splash, Looping Avatar & Rich Markdown ([`FridayMedia.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/FridayMedia.kt), [`ChatScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/ChatScreen.kt), [`RichContent.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/RichContent.kt))**:
  - Added light Marvel branded `SplashScreenOverlay` and `LoopingVideoAvatar` playing bundled `friday_live.mp4` on blank chat and Call screens.
  - Direct instant online messaging without `"waiting to sync"` banner (`offlineMode` gating), full persisted threads & messages synced in `/v1/snapshot` and `EventSync`.
  - Complete Markdown rendering with `LinkAnnotation.Url` clickable links (stripping broken `[link]` placeholders), Markdown tables, blockquotes, dividers, formulas, and copyable code blocks.
- **Peak-Clean Light Call UI & Fullscreen Video Call Preview ([`SecondaryScreens.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/SecondaryScreens.kt), [`LiveCameraPreview.kt`](../clients/android/app/src/main/java/com/ajay/friday/call/LiveCameraPreview.kt), [`LiveAudioDuplexClient.kt`](../clients/android/app/src/main/java/com/ajay/friday/call/LiveAudioDuplexClient.kt))**:
  - Light Marvel Call UI (`CanvasOffWhite` / `PureWhite`) with fullscreen live Camera2 preview + corner FRIDAY PiP + 1 FPS JPEG streaming to Gemini Live when camera is toggled on.
- **Tabbed Device Inspection, 30-Photo Gallery Pagination & Remote Controls ([`DeviceDetailScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/DeviceDetailScreen.kt), [`FridayNotificationListener.kt`](../clients/android/app/src/main/java/com/ajay/friday/devices/FridayNotificationListener.kt), [`gallery_and_commands.go`](../internal/devices/gallery_and_commands.go), [`device_telemetry_handlers.go`](../internal/httpapi/device_telemetry_handlers.go))**:
  - 5-tab Device Info (`Controls`, `Notifications`, `Contacts`, `Gallery`, `Location`) with real-time `NotificationListenerService` feed, searchable contacts, live GPS + Maps launch, utility controls, and recent-first 30-photo grid with `"Load More Photos (Next 30)"`.
- **Proactive Outreach & Need-Based User Scopes ([`proactive.go`](../internal/httpapi/proactive.go), [`user_scopes.go`](../internal/httpapi/user_scopes.go), [`012_user_scopes_and_proactive.sql`](../internal/store/migrations/012_user_scopes_and_proactive.sql))**:
  - FRIDAY proactive loop & trigger endpoints (`POST /v1/proactive/trigger`, `GET /v1/calls/pending`) + Admin per-user capability toggles (`GET/PUT /v1/users/scopes`, `GET /v1/auth/scopes`).

## Verified Checks

- **Go (`go test -count=1 -race ./...`)**: All 14 tested packages passed (`0` failures).
- **Rust (`clients/linux`)**: `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, and `cargo test` (`5` lib + `23` integration tests = `28` passed, `0` failed) passed.
- **Workers (`workers`)**: `npm run typecheck` (`tsc --noEmit`) and `npm test` (`10` passed, `0` failed) passed.
- **Android (`clients/android`)**: `testAdminDebugUnitTest` (`18` tests, `0` skipped, `0` failures), `testTeammateDebugUnitTest` (`18` tests, `0` skipped, `0` failures), `assembleAdminDebug`, `assembleTeammateDebug`, and `lintAdminDebug` passed.
- **APK Secret Scan**: `app-admin-debug.apk` and `app-teammate-debug.apk` scanned cleanly (`APK_ZERO_SECRETS_OK`).
- **Real Linux Desktop Vision Agent Drill**: Dispatched multi-step prompt via `POST /v1/chat/dispatch` (`T-487146a5-029`, `desktop_vision`), visually inspected 22+ captured Wayland frames (`org.freedesktop.portal.Screenshot`) + Gemini Vision + `/dev/uinput` mouse/keyboard opening Brave, searching YouTube for Marvel Studios latest trailer, and opening Search Filters (`This week`).
- **Proactive Outreach, Memory & User Scopes E2E**: Verified Admin/Teammate login with role scopes, `/v1/users/scopes` dynamic toggle & restore, `/v1/proactive/trigger` + `/v1/calls/pending` (`CAL-6050de7e-6`), `/v1/snapshot` persistence of `threads` and `messages`, and Markdown/clickable-link chat output.
- **Real OnePlus `CPH2613` (`6772fcf9`) Over Direct Wi-Fi LAN (`192.168.1.9` -> `https://192.168.1.13:18443`)**:
  - Verified Splash Screen, Blank Chat with hardware-decoded `friday_live.mp4` looping avatar (`24 fps`), direct instant send with zero `"waiting to sync"` banner, rendered Markdown comparison table + clickable link + bullet takeaway (`openai/gpt-oss-20b`), Sidebar persisted chats, 5-tab `DeviceDetailScreen` (`Controls`, `Notifications` live feed, `Contacts` 366 entries, `Gallery` 30 photos expanding to `60 of 4294` via `"Load More Photos (Next 30)"`, `Location` live GPS), `Settings` AI models & User Permissions panel, Light Call UI, and Teammate companion APK launch.
