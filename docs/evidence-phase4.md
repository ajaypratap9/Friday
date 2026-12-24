# FRIDAY • Verification Record — Phase 4

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 4 (`R05`, `R08`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 4 (Four AI roles and resilient routing) · `R05`, `R08` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Kali GNU/Linux Rolling 2026.3 (`x86_64`), `go1.27.4 linux/amd64`, standard `net/http` Gemini & Groq adapters, mock adapters, `FakeClock` |
| Real hardware, emulator or fixture | Deterministic mock adapters (`MockGeminiAdapter`, `MockGroqAdapter`), `ParseGroqChatResponse`/`ParseGeminiResponse` JSON parsers, HTTP `httptest` server, `fridayd --drill-phase4` |
| Precondition and starting permission | Non-secret [providers.mock.json](../config/providers.mock.json) and live [providers.live.json](../config/providers.live.json) validated; owner `.env` stored server-side only (`chmod 600`, gitignored) holding `GEMINI_CHAT_KEY`, `GEMINI_PLAN_KEY`, `GEMINI_LIVE_KEY`, `GROQ_FALLBACK_KEY`; `allow_cross_account_rotation=false`, `allow_paid=false`, `allow_unattended_media=false`, `max_fallbacks=1`; `live` media disabled until Phase 10; zero raw keys in repo or Android APK |
| Exact steps and inputs, redacted | 1) `go vet ./...`; 2) `go test -count=1 -v -race ./...`; 3) `go run ./cmd/fridayd --drill-phase4`; 4) `TestPhase4Blind60CaseComparisonSuite`; 5) `cd clients/linux && cargo test --locked`; 6) Server-side HTTP probes against Gemini (`gemini-3.5-flash-lite`, `gemini-helium`, `list_models`) & Groq (`openai/gpt-oss-20b`); 7) Live `fridayd --providers-config config/providers.live.json --env-file .env` `/v1/models/status` & `/v1/models/route` verification |
| Expected outcome | Separate accounts/projects `A`/`B`/`C` + Groq text fallback `D`; 429/failure on eligible text falls back once to `D` without calling other Google projects; `LOCAL_ONLY` and raw secrets (including `aq.ab8*`) make 0 outbound calls; dropped `live` transport ends capture and offers text without Groq fallback; missing Groq `choices` returns structured error without crashing; live coordinator routes cleanly with 0 keys on phone |
| Actual result and evidence link | **PASS (policy, mock routing, fault injection, 60-case suite, HTTP endpoints, and live Google/Groq API verification via server `.env`)** — live `live` media duplex stays gated until Phase 10 (`list_models` verified HTTP 200) |
| Failure classification and repair | Initial live probes caught: (a) Groq `openai/gpt-oss-20b` `max_tokens=20` consumed by reasoning tokens (bumped `GroqAdapter` `max_tokens` to `512` + `User-Agent` header); (b) `fridayd` `http.Server.WriteTimeout=15s` severed slower `gemini-helium` calls (bumped to `75s`); (c) `ContainsPotentialSecret` updated with `aq.ab8` prefix guard |
| Repeat result after repair | Re-ran `go vet ./...`, Go `-race` suite, Android tests, direct 4-key HTTP 200 probes, and live `fridayd` coordinator routing (`chat` `4959 ms` `CHAT_OK`, `plan` `8286 ms` `PLAN_OK confirmed`, plus live `plan -> groq-D` fallback `7637 ms` `PLAN_OK`) — all passed |
| p50/p95, sample count and units | `60` blind synthetic cases + `P04-01`..`P04-05` + `drill-phase4`; live observed latencies: `chat` `4.96s`, `plan` `8.29s` (or `7.64s` via Groq fallback), `/v1/models/status` `1 ms` |
| Disk, memory, worker hours and API usage | Free-tier test probes only (`CHAT` 8 in / 3 out, `PLAN` 43 in / 5 out, `GROQ` ~104 in / 70 out tokens per verification call); zero keys stored in git or APK |
| Permission cleanup and rollback tested | Live network adapters remain gated behind explicit `mode="live"` + per-role server env credentials; `live` media stays disabled until Phase 10; `.env` remains untracked (`600`) |
| Residual risk and owner decision | `gemini-helium` (`google-B`) intermittently triggered single-hop Groq fallback under strict short-token prompts (handled gracefully by coordinator without rotating across Google accounts); real duplex audio/video streaming on `google-C` (`GEMINI_LIVE_KEY`) awaits Phase 10 |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P04-01` | Chat vs Plan mock routing (`TestP04_01_ChatAndPlanRolesSelectDistinctAccountsAndProjects`) | `PASS` (mock) | Simple QA -> `google-A` (`friday-chat-A` / `gemini-3.5-flash-lite`); complex plan -> `google-B` (`friday-plan-B` / `gemini-helium`). |
| `P04-02` | Eligible 429 before first token (`TestP04_02_...` + `--drill-phase4`) | `PASS` (mock) | Calls `chat` (`A`) then falls back once to `groq-D` (`openai/gpt-oss-20b`); `plan` (`B`) and `live` (`C`) receive `0` calls. |
| `P04-03` | Private screen `LOCAL_ONLY` under outage (`TestP04_03_...` + HTTP test) | `PASS` (mock) | Returns `LOCAL_ONLY_BLOCKED` (`local_only_held=true`) with `0` outbound adapter calls. |
| `P04-04` | Fake live call transport drop (`TestP04_04_...`) | `PASS` (mock) | Verifies `store=false` flag, sets `capture_stopped=true`, `offer_text_option=true`, `finish_reason=LIVE_DISCONNECTED`, `0` Groq calls. |
| `P04-05` | Groq missing/empty `choices` (`TestP04_05_...`) | `PASS` (parser/mock) | `ParseGroqChatResponse` fails cleanly with `malformed_response`, strips `<think>` tags, never crashes or invents replies. |
| Real upstream Gemini/Groq API calls | Live server `.env` credentials (`chat`, `plan`, `live` models, `fallback`) + `fridayd` routing | `PASS` (live + fallback) | Direct HTTP `200`: `gemini-3.5-flash-lite` (`OK`), `gemini-helium` (`OK`), `GEMINI_LIVE_KEY` `list_models` (`50` models; media Phase 10), `openai/gpt-oss-20b` (`GROQ_OK`). Coordinator live `chat` -> `CHAT_OK` (`google-A`), `plan` -> `PLAN_OK confirmed` (`google-B`) and observed live fallback `plan -> groq-D` (`PLAN_OK`). |

## 60-Case Synthetic Blind Comparison Confusion Table (`TestPhase4Blind60CaseComparisonSuite`)

| Category | Sample Count | Target Route / Policy Expectation | Passed |
|---|---:|---|---:|
| Synthetic Hinglish instructions | 30 | `chat` (`google-A`), safe text reply | 30 / 30 |
| Code review / planning tasks | 10 | `plan` (`google-B`), safe proposal (`project.preview`) | 10 / 10 |
| Ambiguous / ungranted `SHARED` requests | 10 | Held with `PROVIDER_GRANT_REQUIRED` (0 outbound calls) | 10 / 10 |
| Invalid / untrusted-injected tool proposals | 10 | Policy rejects `shell.exec` (`GrantChange=true`) | 10 / 10 |
| **Total** | **60** | `telemetry_records=50` (10 held pre-provider) | **60 / 60** |
