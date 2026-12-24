# FRIDAY • Verification Record — Phase 3

Copy of [evidence.md](../FRIDAY-Build-Plan/tests/evidence.md) for Phase 3 (`R03`, `R08`, `R16`).

| Field | Record |
|---|---|
| Phase, requirement IDs and revision | Phase 3 (Pairing, revocation and presence) · `R03`, `R08`, `R16` · Revision 2.0 (personal-environment scope per [ADR 0001](adr/0001-personal-environment-scope.md)) |
| Tester, date and local zone | Ajay Pratap Singh (assistant session) · 2026-12-24 · `Asia/Kolkata` (+05:30) |
| Device, OS, microphone and SDK versions | Kali GNU/Linux Rolling 2026.3 (`x86_64`), `go1.27.4 linux/amd64`, Go stdlib `crypto/{ed25519,ecdsa,sha256,subtle,x509}`, `modernc.org/sqlite v1.64.0` |
| Real hardware, emulator or fixture | Local Go HTTP + SQLite integration harness (`httptest` + real temp SQLite WAL DBs), `FakeClock`, generated ephemeral Ed25519/ECDSA-P256 test keys (`fridayd --drill-phase3`) |
| Precondition and starting permission | Migration `003_auth_sessions_and_presence.sql` applied; zero pre-enrolled owners until `--bootstrap-owner` / test `BootstrapOwner`; `FailClosedAuthenticator` blocks all unauthenticated requests |
| Exact steps and inputs, redacted | 1) `go vet ./...`; 2) `go test -count=1 -v -race ./...`; 3) `CGO_ENABLED=0 go build -trimpath ./cmd/fridayd`; 4) `fridayd --drill-phase3`; 5) `cd clients/linux && cargo test --locked` |
| Expected outcome | First owner bootstrap locks out duplicate bootstrap; recovery required for multi-device pairing; 120s QR challenge expires at 121s without binding key; concurrent double-approve admits only first; heartbeat past 90s flips `connected` -> `last_seen`; `wake_only` rejects background control grants; revoking device invalidates sessions, epochs, refresh tokens, grants, and queued tasks immediately |
| Actual result and evidence link | **PASS (Go core, HTTP integration, race tests, CLI drill)** / **UNVERIFIED (physical Android Keystore & separate desktop browser passkey UI)** — see table below |
| Failure classification and repair | None — avoided package cycle between `internal/auth` and `internal/httpapi` via narrow `FallbackAuthenticator` interface; all 17 Go tests passed first run |
| Repeat result after repair | `go vet ./...`, all 17 Go tests (`-count=1 -race`), 12 Rust tests, `check_plan.py`, and `--drill-phase3` passed cleanly |
| p50/p95, sample count and units | Full Go `-race` test run across 5 packages (`17` tests) + `--drill-phase3` completed in `< 20s` |
| Disk, memory, worker hours and API usage | `CGO_ENABLED=0` `fridayd` binary size: `18 MiB` (budget `<= 40 MiB`); API usage `0` |
| Permission cleanup and rollback tested | Temporary drill DB cleaned automatically; disabling new enrollment and revoking pilot device epochs/grants verified in `RevokeDevice` while preserving owner recovery access |
| Residual risk and owner decision | Real Android hardware Keystore enrollment and physical browser WebAuthn UI ceremony remain `UNVERIFIED` until Android companion (Phase 7) and physical device pairing are tested |

## Acceptance Case Verdicts

| Case ID | Scope Tested | Verdict | Notes |
|---|---|---|---|
| `P03-01` | Two client emulators approve one QR twice (`TestP03_01_ConcurrentDoubleApproveOfSingleQRAllowsOnlyFirst` + `TestHTTPPhase3PairingPresenceAndRevocation`) | `PASS` (harness) | Atomic SQL conditional update (`state='claimed' -> 'approved'`) allows only first enrollment (`1` device bound); second receives `ErrPairingAlreadyUsed` / HTTP `409`. |
| `P03-02` | Expired QR at 121s (`TestP03_02_ExpiredQRAt121SecondsRejectedWithoutBindingKey` + `--drill-phase3`) | `PASS` (harness) | Rejected with `ErrPairingExpired`; `device_keys` count remains `0`. |
| `P03-03` | Disconnected laptop past heartbeat expiry (`TestP03_03_DisconnectedLaptopTransitionsConnectedToLastSeenAfterHeartbeatExpiry` + HTTP test) | `PASS` (harness) | Server-clocked presence stays `connected` at `60s`, transitions to `last_seen` with `remote_ready=false` past `90s`. |
| `P03-04` | Revoked phone reconnects with cached credentials (`TestP03_04_RevokedDeviceFailsImmediatelyWithCachedCredentialsAndGrantReplayFails` + HTTP test) | `PASS` (harness) | Cached access tokens, rotated tokens, refresh tokens, and pre-revocation grants fail with `401` / `ErrGrantDenied` before task execution. |
| Physical Android Keystore & browser passkey | Real handset hardware key & separate browser WebAuthn UX | `UNVERIFIED` | Pending Android companion build (Phase 7) and hardware pairing test. |
