# FRIDAY • Verification Record — Phase 7

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 7 (`R03`, `R04`, `R16`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 7 (Android chat and cross-device continuity) · `R03`, `R04`, `R16` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Host: Kali Linux (`x86_64`), Temurin JDK `21.0.13.1`, Gradle `9.8.2`, AGP `9.4.1`, Kotlin `2.2.10`, Android SDK `compileSdk=35` / `minSdk=26`, Room `2.7.1`, Compose BOM `2025.02.00`, Robolectric `4.14.1` (SDK 35) |
| Real hardware, emulator or fixture | Go coordinator `internal/chat` + `internal/httpapi` SQLite integration tests + Android Room SQLite + Robolectric 35 Compose unit/UI tests + `MockCoordinatorTransport` (`isSimulated=true`) |
| Precondition and starting permission | Migration `004_chat_and_continuity.sql` applied on Go coordinator; Room schema `v2` (`MIGRATION_1_2`) on Android; zero Android physical handset connected over ADB |
| Exact steps and inputs, redacted | 1) `go vet ./... && go test -count=1 -race ./...`; 2) `cd clients/android && ./gradlew :app:testDebugUnitTest :app:lintDebug :app:assembleDebug`; 3) `cd clients/linux && cargo test --locked` |
| Expected outcome | Go coordinator deduplicates messages by `(owner, thread_id, client_id)`, preserves tombstones against stale edits, and triggers `snapshot_required` past retention; Android persists outbox drafts across restart (`P07-01`), preserves deletion on resync (`P07-02`), blocks stale decision card approvals (`P07-03`), keeps Stop/Incident controls reachable at `fontScale=2.0f` (`P07-04`), and compiles lint-clean debug APK |
| Actual result and evidence link | **PASS (Go continuity backend, Room/Robolectric Android tests, Android lint, debug APK build)** / **UNVERIFIED (physical Android handset install & cross-device Linux-to-phone live network sync)** |
| Failure classification and repair | Initial Gradle configuration caught AGP 9 `disallowKotlinSourceSets` with KSP (`android.disallowKotlinSourceSets=false`), `--distribution-type all --no-validate-url` for cached wrapper, and dual `setContent` in `p07_04` fixed via reactive `mutableStateOf` toggle |
| Repeat result after repair | `:app:testDebugUnitTest` (5/5 passed, 0 skipped), `:app:lintDebug`, `:app:assembleDebug` (`16 MiB` `app-debug.apk`), `go test -count=1 -race ./...` (28 tests across 8 packages), and 22 Rust tests all passed |
| p50/p95, sample count and units | Gradle incremental test + lint + APK assembly completed in `1m 1s`; Go test packages `< 5s` each |
| Disk, memory, worker hours and API usage | Debug APK size: `16 MiB`; Room schema exported under `clients/android/app/schemas/`; `0` cloud API calls |
| Permission cleanup and rollback tested | Room `MIGRATION_1_2` verified preserving stored message history; `OutboxRepository` preserves unsent local drafts without wiping user text during rollback |
| Residual risk and owner decision | Physical handset APK installation (`adb install`), TalkBack screen-reader walkthrough, and live phone-to-Linux HTTP sync across real Wi-Fi/mobile networks remain `UNVERIFIED` until owner connects personal Android handset |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P07-01` | Airplane mode send, app restart, reconnect twice (`p07_01_airplaneModeSendRestartAndReconnectSendsOneMessage` + Go `TestIdempotentMessageRetryTombstoneAndSnapshotRecovery`) | `PASS` (Room + Robolectric + Go SQLite) | Outbox draft persisted in Room SQLite across DB close/reopen; dual flush on reconnect yielded `1` server message and distinct `SERVER_ACCEPTED` stage. |
| `P07-02` | Edit then delete while offline, resync (`p07_02_deletionSurvivesResyncWhenOfflineEditArrives` + Go tombstone test) | `PASS` (Room + Robolectric + Go SQLite) | Tombstone survived delta resync; stale edit ignored with explicit conflict notice. |
| `P07-03` | Stale decision card approve after expiry (`p07_03_staleDecisionCardApproveAfterExpiryTakesNoActionAndExplains`) | `PASS` (Room + Robolectric) | `0` remote approvals fired; `consumed=false`; explanation updated (`"Decision expired before approval..."`). |
| `P07-04` | Large text size (`fontScale = 2.0f`) (`p07_04_largeTextScaleKeepsIncidentAndStopButtonsReachable`) | `PASS` (Robolectric Compose UI) | Both `[STOP] Cancel Task T17` and Call screen `[CRITICAL INCIDENT CARD]` + `Emergency Stop and Hang Up` asserted displayed and clickable at `2.0x` font scale. |
| Physical handset APK & TalkBack check | Real phone installation & live sync over network | `UNVERIFIED` | `app-debug.apk` built cleanly (`16 MiB`); awaiting owner attaching personal Android phone via ADB. |
