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
  - Desktop vision agent ([`vision_desktop_agent.py`](../workers/jobs/vision_desktop_agent.py)) uses silent paired `org.gnome.Mutter.ScreenCast` (`pipewiresrc`) + `org.gnome.Mutter.RemoteDesktop` cursor/keyboard (`cursor-mode=1`) on GNOME Wayland with calibrated `/dev/uinput` fallback (`HH6i` ioctl fix) — zero shutter noise, zero screen flash, visible eased cursor glide & clicks.
  - Browser vision agent ([`live_browser_agent.ts`](../workers/jobs/live_browser_agent.ts)) injects an animated visible `#friday-ai-cursor-root` pointer SVG + ripple click ring, supports interactive `__interactive__` sessions, scroll up/down, hover, clear-before-type, and page reload, paired with pinch-to-zoom (`1x`–`3.5x`) + pan + zoomed coordinate mapping inside [`LiveBrowserScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/LiveBrowserScreen.kt) and [`TasksScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/TasksScreen.kt).
- **Light Theme UI, Branded Splash, Looping Avatar & Rich Markdown ([`FridayMedia.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/FridayMedia.kt), [`ChatScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/ChatScreen.kt), [`RichContent.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/RichContent.kt))**:
  - Added light Marvel branded `SplashScreenOverlay` and `LoopingVideoAvatar` playing bundled `friday_live.mp4` on blank chat and Call screens.
  - Unified Android 12+ cold-start launch theme (`themes.xml` + `values-v31/themes.xml` + `ic_splash_blank.xml`) so only one light Marvel splash (`SplashScreenOverlay`) renders on launch.
  - Eliminated duplicate local message placeholder rows on online send (`MessageDao.deleteLocalPlaceholder` + `EventSync`) and duplicate/stale devices (`DeviceDao.replaceAll`, `team-team-` prefix normalization, revoked filter).
  - Enforced true ephemeral `Private Session` (`SessionStore` persistence, in-memory Android chat state, `private_session: true` server-side non-persistence & memory skip).
  - Complete Markdown rendering with `LinkAnnotation.Url` clickable links (stripping broken `[link]` placeholders), Markdown tables, blockquotes, dividers, formulas, and copyable code blocks.
- **Ultra-Low-Latency Female Voice Call, Mid-Call Tool Calling, Camera2 Flip & Background Service ([`SecondaryScreens.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/SecondaryScreens.kt), [`LiveCameraPreview.kt`](../clients/android/app/src/main/java/com/ajay/friday/call/LiveCameraPreview.kt), [`LiveAudioDuplexClient.kt`](../clients/android/app/src/main/java/com/ajay/friday/call/LiveAudioDuplexClient.kt), [`FridayCallForegroundService.kt`](../clients/android/app/src/main/java/com/ajay/friday/call/FridayCallForegroundService.kt), [`live_duplex_ws.go`](../internal/httpapi/live_duplex_ws.go), [`live_duplex_tools.go`](../internal/httpapi/live_duplex_tools.go))**:
  - Minimal authentic Voice Call screen (center animated FRIDAY avatar + captions, bottom Mic / Video / Speaker / End Call only), `PowerManager.PROXIMITY_SCREEN_OFF_WAKE_LOCK` near-ear screen-off (when speaker & camera are off), and `FridayCallForegroundService` keeping active calls running in background.
  - Fixed `Camera2` flip freeze via `key(mode)` `TextureView` lifecycle + `onClosed` latch synchronization (`FRONT <-> REAR`).
  - Enabled `thinkingBudget: 0`, fast VAD (`START_SENSITIVITY_HIGH`, `END_SENSITIVITY_HIGH`, `200ms` silence), `TCP_NODELAY`, `20ms` PCM frames, female `Aoede` voice + feminine Hinglish/English persona (`DefaultSystemPrompt`), removed thinking-text leaks from captions, and wired live mid-call role-scoped tools (`run_desktop_task`, `run_browser_task`, `list_connected_devices`, `get_device_data`, `send_device_command`, `list_tasks`, `search_memory`, `save_memory`).
- **Tabbed Device Inspection, 30-Photo Gallery Pagination & Remote Controls ([`DeviceDetailScreen.kt`](../clients/android/app/src/main/java/com/ajay/friday/ui/DeviceDetailScreen.kt), [`FridayNotificationListener.kt`](../clients/android/app/src/main/java/com/ajay/friday/devices/FridayNotificationListener.kt), [`gallery_and_commands.go`](../internal/devices/gallery_and_commands.go), [`device_telemetry_handlers.go`](../internal/httpapi/device_telemetry_handlers.go))**:
  - 5-tab Device Info (`Controls`, `Notifications`, `Contacts`, `Gallery`, `Location`) with real-time `NotificationListenerService` feed, searchable contacts, live GPS + Maps launch, utility controls, and recent-first 30-photo grid with `"Load More Photos (Next 30)"`.
- **Proactive Outreach & Need-Based User Scopes ([`proactive.go`](../internal/httpapi/proactive.go), [`user_scopes.go`](../internal/httpapi/user_scopes.go), [`012_user_scopes_and_proactive.sql`](../internal/store/migrations/012_user_scopes_and_proactive.sql))**:
  - FRIDAY proactive loop & trigger endpoints (`POST /v1/proactive/trigger`, `GET /v1/calls/pending`) + Admin per-user capability toggles (`GET/PUT /v1/users/scopes`, `GET /v1/auth/scopes`).

## Verified Checks

- **Go (`go test -count=1 -race ./...`)**: All 14 tested packages passed (`0` failures).
- **Rust (`clients/linux`)**: `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, and `cargo test` (`5` lib + `23` integration tests = `28` passed, `0` failed) passed.
- **Workers (`workers`)**: `npm run typecheck` (`tsc --noEmit`) and `npm test` (`10` passed, `0` failed) passed.
- **Android (`clients/android`)**: `testAdminDebugUnitTest` (`19` tests, `0` skipped, `0` failures), `testTeammateDebugUnitTest` (`19` tests, `0` skipped, `0` failures), `assembleAdminDebug`, `assembleTeammateDebug`, and `lintAdminDebug` passed.
- **APK Secret Scan**: `app-admin-debug.apk` and `app-teammate-debug.apk` scanned cleanly (0 raw API keys embedded).
- **Silent Mutter Desktop + Browser Cursor + Live Voice Call Verification**:
  - Verified `MutterDesktopController` silent `eDP-1` PipeWire capture (`1920x1080` resized `1440x810`) + exact cursor sprite move `(1035.1, 525.5)` on primary monitor with zero portal sound/flash.
  - Verified Playwright `#friday-ai-cursor-root` visible red pointer click trigger (`Clicked!`).
  - Verified live coordinator `/v1/devices` returns 3 devices (`admin-cph2613-c99440`, `desktop-linux`, `team-cph2613-82aa10`), `/v1/chat/dispatch` (`private_session: true`) responds with female persona without saving to `/v1/snapshot`, and live `/v1/live/duplex` executes mid-call `list_connected_devices`, returning `pcm_bytes=107520` audio + clean spoken female transcript (`"Ajay Sir, total teen devices connected hai."`) with `0` thinking leaks.
  - Installed updated `app-admin-debug.apk` (`com.ajay.friday`) & `app-teammate-debug.apk` (`com.ajay.friday.teammate`) onto OnePlus `CPH2613` (`6772fcf9`) over USB ADB (`Success`).
- **VPS & Local Deployment Readiness**: `fridayd` supports both local LAN (`packaging/linux/friday-coordinator.sh` + `--listen 0.0.0.0:18443`) and VPS systemd deployment (`packaging/linux/fridayd.service` + `--allow-non-loopback --tls-cert ... --tls-key ... --env-file ...`) with configurable login URL in both Android apps.
