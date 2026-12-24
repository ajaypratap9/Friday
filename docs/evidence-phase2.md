# FRIDAY • Verification Record — Phase 2

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 2 (`R07`, `R16`, `R22`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 2 (Small VPS core and durable work queue) · `R07`, `R16`, `R22` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md) and [ADR 0003](adr/0003-go-coordinator-and-sqlite-driver.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Kali GNU/Linux Rolling 2026.3 (`x86_64`), `go1.27.4 linux/amd64`, `modernc.org/sqlite v1.64.0` (`CGO_ENABLED=0`), `sqlite3 3.46.1` |
| Real hardware, emulator or fixture | Local Linux loopback host (`127.0.0.1:18080`, real SQLite WAL files on `/tmp`, controlled `SIGTERM` restart, `VACUUM INTO` backup/restore) + `FakeClock` unit/race tests |
| Precondition and starting permission | Fresh SQLite DB per test/drill; `PRAGMA foreign_keys=ON`, `journal_mode=WAL`, `busy_timeout=5000`; `DevTokenAuthenticator` on loopback (`FailClosedAuthenticator` tested separately) |
| Exact steps and inputs, redacted | 1) `go vet ./...`; 2) `go test -count=1 -race ./...`; 3) `CGO_ENABLED=0 go build -trimpath ./cmd/fridayd`; 4) `fridayd --drill`; 5) Live loopback daemon `POST /v1/tasks` + 10-client burst -> `SIGTERM` -> restart -> `GET /v1/tasks/{id}` -> `--backup-to` -> `--restore-verify` |
| Expected outcome | Idempotent schema migrations (`001.sql`, `002_production_extensions.sql`); single task + initial event across 10 concurrent identical submits; stale gen-1 receipt rejected (`409`); WAL alert fires under long reader and truncates cleanly when reader ends; tasks survive restart; backup passes integrity/FK checks and cancels pending pushes/leases |
| Actual result and evidence link | **PASS (local Go core, race tests, loopback restart, backup/restore)** / **UNVERIFIED (remote VPS systemd + real TLS deployment)** — see table below |
| Failure classification and repair | Initial compile caught 1 unused `"context"` import in `internal/httpapi/server.go`; removed and re-ran full suite |
| Repeat result after repair | `go vet ./...` passed; all 10 Go tests (`internal/store`: 4, `internal/tasks`: 4, `internal/httpapi`: 2) passed with `-race`; live restart, 10-client burst, `--drill`, and `--restore-verify` passed |
| p50/p95, sample count and units | `n=10` concurrent burst submits + `n=1` drill run; all completed within `37s` total build+test+drill window |
| Disk, memory, worker hours and API usage | `CGO_ENABLED=0` binary: `17 MiB` (budget `40 MiB`); idle RSS: `12,460 KiB` (~12.2 MiB, budget `< 96 MiB`); 10-client burst RSS: `14,976 KiB` (~14.6 MiB, budget `< 192 MiB`); DB after 11 tasks: `258,048 bytes`; API usage `0` |
| Permission cleanup and rollback tested | Temporary DBs and `/tmp/fridayd-test` removed; `RestoreAndVerify` validated B-tree integrity, FK integrity, and `outbox_cancelled=11` on isolated restore; `ops/phase2-staging.md` documents prior-binary + snapshot rollback |
| Residual risk and owner decision | Remote VPS staging install (`ops/systemd/fridayd.service` on an always-on host with TLS termination) remains `UNVERIFIED` until owner provisions a staging VPS |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P02-01` | Fresh DB migrations run twice (`TestP02_01_IdempotentMigrationsAndIntegrity`) | `PASS` | `schema_migrations` records 2 applied migrations with SHA-256 verification; second run keeps exact count `2` and passes `integrity_check` + `foreign_key_check`. |
| `P02-02` | Ten concurrent identical submits (`TestP02_02_ConcurrentIdenticalSubmitsCreateSingleTaskAndInitialEvent` + `fridayd --drill`) | `PASS` | `1` task row, `1` `task.created` event, `1` pending outbox row; mismatched payload with same key returns `409 IDEMPOTENCY_CONFLICT`. |
| `P02-03` | Expired worker stale generation receipt (`TestP02_03_StaleGenerationReceiptRejectedWithoutStateChange` + HTTP `409` test + `--drill`) | `PASS` | Gen-1 expired lease reclaimed as Gen-2; stale Gen-1 receipt rejected with `ErrStaleLease` / HTTP `409` and zero state mutation. |
| `P02-04` | Long reader + concurrent writes WAL growth alert & recovery (`TestP02_04_WALGrowthAlertAndRecoveryWhenLongReaderEnds`) | `PASS` | `WALAlert=true` fired above threshold while long reader pinned snapshot; `PRAGMA wal_checkpoint(TRUNCATE)` cleared `WALBytes=0` and `WALAlert=false` after reader closed. |
| Staging VPS systemd + TLS | Remote VPS unit installation & TLS certificate termination (`ops/systemd/fridayd.service`) | `UNVERIFIED` | Loopback daemon + `SIGTERM` restart + `--backup-to`/`--restore-verify` passed locally; remote VPS host installation pending. |
