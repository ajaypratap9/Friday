# FRIDAY • Verification Record — Phase 4

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 4 (`R05`, `R08`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 4 (Four AI roles and resilient routing) · `R05`, `R08` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Kali GNU/Linux Rolling 2026.3 (`x86_64`), `go1.27.4 linux/amd64`, standard `net/http` Gemini & Groq adapters, mock adapters, `FakeClock` |
| Real hardware, emulator or fixture | Deterministic mock adapters (`MockGeminiAdapter`, `MockGroqAdapter`), `ParseGroqChatResponse`/`ParseGeminiResponse` JSON parsers, HTTP `httptest` server, `fridayd --drill-phase4` |
| Precondition and starting permission | Non-secret [providers.mock.json](../config/providers.mock.json) loaded (`allow_cross_account_rotation=false`, `allow_paid=false`, `allow_unattended_media=false`, `max_fallbacks=1`); `live` media disabled until Phase 10; zero raw API keys present |
| Exact steps and inputs, redacted | 1) `go vet ./...`; 2) `go test -count=1 -v -race ./...`; 3) `go run ./cmd/fridayd --drill-phase4`; 4) `TestPhase4Blind60CaseComparisonSuite` (30 Hinglish, 10 code, 10 ambiguous/ungranted, 10 invalid tool proposals); 5) `cd clients/linux && cargo test --locked` |
| Expected outcome | Separate accounts/projects `A`/`B`/`C` + Groq text fallback `D`; 429 on eligible text falls back once to `D` without calling other Google projects; `LOCAL_ONLY` and raw secrets make 0 outbound calls; dropped `live` transport ends capture and offers text without Groq fallback; missing Groq `choices` returns structured error without crashing; untrusted contexts cannot authorize privileged tools |
| Actual result and evidence link | **PASS (policy, mock routing, fault injection, 60-case suite, HTTP endpoints)** / **UNVERIFIED (live upstream Google/Groq network API calls)** — see tables below |
| Failure classification and repair | None — all 27 Go tests (across 7 packages) and `--drill-phase4` passed on first run |
| Repeat result after repair | `go vet ./...`, 27 Go `-race` tests, 12 Rust tests, `check_plan.py`, and `--drill-phase4` all passed cleanly |
| p50/p95, sample count and units | `60` blind synthetic cases + `P04-01`..`P04-05` + `drill-phase4` (`total_external_adapter_hits=2` for A->D, `0` for `LOCAL_ONLY`, `0` extra for duplicate request) |
| Disk, memory, worker hours and API usage | Real external API usage: `0` (all tests ran offline with zero credentials in `mock` mode) |
| Permission cleanup and rollback tested | Live network adapters remain gated behind explicit `mode="live"` + per-role server env credentials; `live` media stays disabled until Phase 10 |
| Residual risk and owner decision | Live Google (`google-A`/`B`/`C`) and Groq (`groq-D`) HTTP calls against real upstream servers remain `UNVERIFIED` until owner configures server-side env keys and validates real rate-limit/model IDs per [sources.md](../FRIDAY-Build-Plan/reference/sources.md) |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P04-01` | Chat vs Plan mock routing (`TestP04_01_ChatAndPlanRolesSelectDistinctAccountsAndProjects`) | `PASS` (mock) | Simple QA -> `google-A` (`friday-chat-A` / `gemini-3.5-flash-lite`); complex plan -> `google-B` (`friday-plan-B` / `gemini-helium`). |
| `P04-02` | Eligible 429 before first token (`TestP04_02_...` + `--drill-phase4`) | `PASS` (mock) | Calls `chat` (`A`) then falls back once to `groq-D` (`openai/gpt-oss-20b`); `plan` (`B`) and `live` (`C`) receive `0` calls. |
| `P04-03` | Private screen `LOCAL_ONLY` under outage (`TestP04_03_...` + HTTP test) | `PASS` (mock) | Returns `LOCAL_ONLY_BLOCKED` (`local_only_held=true`) with `0` outbound adapter calls. |
| `P04-04` | Fake live call transport drop (`TestP04_04_...`) | `PASS` (mock) | Verifies `store=false` flag, sets `capture_stopped=true`, `offer_text_option=true`, `finish_reason=LIVE_DISCONNECTED`, `0` Groq calls. |
| `P04-05` | Groq missing/empty `choices` (`TestP04_05_...`) | `PASS` (parser/mock) | `ParseGroqChatResponse` fails cleanly with `malformed_response`, strips `<think>` tags, never crashes or invents replies. |
| Real upstream Gemini/Groq API calls | Live credentials & upstream endpoints | `UNVERIFIED` | Pending owner server-side API keys and live quota/model check. |

## 60-Case Synthetic Blind Comparison Confusion Table (`TestPhase4Blind60CaseComparisonSuite`)

| Category | Sample Count | Target Route / Policy Expectation | Passed |
|---|---:|---|---:|
| Synthetic Hinglish instructions | 30 | `chat` (`google-A`), safe text reply | 30 / 30 |
| Code review / planning tasks | 10 | `plan` (`google-B`), safe proposal (`project.preview`) | 10 / 10 |
| Ambiguous / ungranted `SHARED` requests | 10 | Held with `PROVIDER_GRANT_REQUIRED` (0 outbound calls) | 10 / 10 |
| Invalid / untrusted-injected tool proposals | 10 | Policy rejects `shell.exec` (`GrantChange=true`) | 10 / 10 |
| **Total** | **60** | `telemetry_records=50` (10 held pre-provider) | **60 / 60** |
