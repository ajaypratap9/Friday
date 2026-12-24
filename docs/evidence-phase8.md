# FRIDAY • Verification Record — Phase 8

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 8 (`R06`, `R19`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 8 (Long-term memory, personality and reminders) · `R06`, `R19` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Host: Kali Linux (`x86_64`), Go `1.27.4` (`modernc.org/sqlite` FTS5 + WAL), Temurin JDK `21.0.13.1`, Gradle `9.8.2`, Android SDK `compileSdk=35` / `minSdk=26`; Handset: OnePlus `CPH2613` (`OP5D3FL1`), Android `16` (SDK `36`, `arm64-v8a`) |
| Real hardware, emulator or fixture | Mixed: Go SQLite + FTS5 + `FakeClock` memory/reminder integration tests, 55-case synthetic Hinglish/alias/privacy/abstention evaluation (`TestPhase8Evaluation55Cases`), HTTP endpoints, Robolectric 35 Compose Memory UI tests, and live OnePlus `CPH2613` over `adb reverse tcp:18080` against `fridayd` |
| Precondition and starting permission | Migration `005_memory_and_reminders.sql` applied on Go SQLite store; all 6 record types (`working`, `episode`, `fact`, `procedure`, `commitment`, `preference`) enabled; `DefaultOwnerZone = "Asia/Kolkata"`; `LOCAL_ONLY` gated by device authorization; `/v1/memory*` and `/v1/reminders*` require `admin` role (`teammate` blocked with `403 TEAMMATE_FORBIDDEN`) |
| Exact steps and inputs, redacted | 1) `go vet ./... && go test -count=1 -race ./...`; 2) `go run ./cmd/fridayd --drill-phase8`; 3) `cd clients/android && ./gradlew :app:testAdminDebugUnitTest :app:testTeammateDebugUnitTest :app:lintAdminDebug :app:lintTeammateDebug :app:assembleAdminDebug :app:assembleTeammateDebug`; 4) APK `.env` secret scan; 5) OnePlus `CPH2613` `DeviceVerificationTest` (`ADMIN` & `TEAMMATE` flavors over `adb reverse`); 6) `cd clients/linux && cargo test --locked` |
| Expected outcome | Versioned facts/events resolve aliases (`Unfoldd` -> `BeUnwrapd`), enforce write governance (untrusted writes blocked, private sessions emit 0 durable records, inferred candidates require approval), abstain safely when confidence is below threshold, shift reminders atomically with `Asia/Kolkata` occurrence cancellation + deduplication, ask disambiguation before modifying ambiguous commitments, purge tombstones across FTS5/embeddings/backup restores, and render clean Memory/Reminder controls in Admin UI |
| Actual result and evidence link | **PASS (Go memory/reminder backend + 55-case eval, `--drill-phase8`, HTTP endpoints, Android Robolectric Memory UI test, APK secret scans, and OnePlus `CPH2613` 4/4 `DeviceVerificationTest` on both Admin & Teammate flavors)** / **UNVERIFIED (manual human TalkBack walkthrough & live background OS notification alarm without active app process)** |
| Failure classification and repair | Initial Robolectric test run hit two viewport/node issues in `phase8MemoryEditorShowsFactsWhyAndReminderShift`: (a) `Presentation` below 470dp fold required scrolling; (b) two `ScrollBy` nodes matched (`MemoryScreen` vs offscreen closed drawer), repaired cleanly by tagging `MemoryScreen` `LazyColumn` with `"Memory list"` |
| Repeat result after repair | `TestPhase8Evaluation55Cases` (`55/55` passed), `TestP08_01`..`TestP08_04` passed under `-race`, `--drill-phase8` passed (`0 / 1 / 0` deliveries), `:app:testAdminDebugUnitTest` (`8/8`), `:app:testTeammateDebugUnitTest` (`8/8`), lint clean, `DeviceVerificationTest` (`ADMIN` `OK (4 tests)` in `9.629s`, `TEAMMATE` `OK (4 tests)` in `9.121s`), and `cargo test --locked` (`22/22`) all passed |
| p50/p95, sample count and units | `TestPhase8Evaluation55Cases` (`n=55` queries across 4 categories): `0` failures (`6.704s` package total); `DeviceVerificationTest`: Admin `9.629s`, Teammate `9.121s` |
| Disk, memory, worker hours and API usage | Admin APK `15.84 MiB`, Teammate APK `15.86 MiB`, `0` leaked `.env` secrets; memory search & semantic vectors run locally in Go SQLite FTS5 (`0` external embedding API cost) |
| Permission cleanup and rollback tested | `Forget` & `ReconcileRemoteTombstones` purge active versions, `memory_fts`, and `memory_embeddings`; `store.RestoreAndVerify` automatically purges tombstoned memory/FTS/embedding rows during backup verification (`TombstonesPurged`); `RebuildSearchIndex` rebuilds strictly from approved non-superseded records |
| Residual risk and owner decision | OS-scheduled `WorkManager`/`AlarmManager` reminder delivery while device sleeps offline and manual **TalkBack** gesture walkthrough across the Memory & Reminders cards remain `UNVERIFIED` pending human desktop/handset testing |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P08-01` | Old project name alias (`TestP08_01_AliasResolutionAndWriteGovernance` + `CPH2613` live HTTP check) | `PASS` (SQLite FTS5 + HTTP + device) | Query `"Unfoldd event"` returned `BeUnwrapd` record with dated source (`chat:thread-1@2026-12-24`); verified live over `adb reverse` from `CPH2613`. |
| `P08-02` | Approved calendar change 1 PM -> 2 PM (`TestP08_02_ApprovedCalendarChangeReplacesOldReminderAndDeduplicates` + `--drill-phase8`) | `PASS` (SQLite + `FakeClock`) | Cancelled `12:30` occurrence (`0` deliveries at `12:35 IST`); fired `13:30` occurrence once (`1` delivery at `13:35 IST`, `0` on replay); emitted Hinglish reply. |
| `P08-03` | Two similar commitments, `"change it to 2"` (`TestP08_03_AmbiguousCommitmentShiftAsksBeforeModifyingEither`) | `PASS` (SQLite) | Returned `Ambiguous=true` with clarification listing both candidates; both remained at `version=1` unmodified. |
| `P08-04` | Offline deletion + reconnect + backup restore (`TestP08_04_OfflineDeletionTombstoneBackupAndEmbeddingPurge`) | `PASS` (SQLite FTS5 + Restore) | `Forget` & `ReconcileRemoteTombstones` removed record, FTS5 row, and sparse embedding vector; `RestoreAndVerify` prevented revival. |

## 55-Case Synthetic Retrieval Evaluation Breakdown (`TestPhase8Evaluation55Cases`)

| Category | Sample Count | Expectation | Passed |
|---|---:|---|---:|
| Sequences, aliases (`Unfoldd` -> `BeUnwrapd`), recipe & Hinglish tone | 15 | Top hit matches approved source | 15 / 15 |
| Corrections & shifted time/venue | 15 | Returns `FACT-NEW` (`Lab Hall B`), supersedes `Room A` | 15 / 15 |
| `LOCAL_ONLY` privacy isolation (`AllowLocalOnly=false`) | 15 | Strict abstain (0 private leaks) | 15 / 15 |
| Unknown queries | 10 | Honest abstention (never guesses) | 10 / 10 |
| **Total** | **55** | `Abstained` & top-hit accuracy | **55 / 55** |
