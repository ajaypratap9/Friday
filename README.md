# FRIDAY • Personal Environment

Personal Linux + Android assistant workspace built phase-by-phase following the specification in [FRIDAY-Build-Plan/README.md](FRIDAY-Build-Plan/README.md).

## Scope (Owner Requirement)

- Built strictly for **Ajay Pratap Singh's personal environment** (no commercial/public launch or app store distribution).
- The specification archive in `FRIDAY-Build-Plan/` is kept read-only; all code, fixtures, contracts, docs, and verification records live outside it.

## Repository Layout

- `cmd/fridayd/` — Go coordinator entrypoint (Phase 2+)
- `internal/` — Go coordinator packages: auth, policy, store, tasks, models, memory (Phase 2+)
- `clients/linux/` — Rust Linux client, diagnostics, local wake, desktop actions (Phase 1+)
- `clients/android/` — Kotlin + Compose Android companion (Phase 7+)
- `workers/` — TypeScript + Playwright isolated workers (Phase 9+)
- `contracts/` — Typed JSON operation/action/receipt schemas and contracts (Phase 1+)
- `fixtures/` — Synthetic, non-sensitive test fixtures and fake devices (Phase 1+)
- `docs/` — Device capability matrix, architecture decision records, and phase evidence logs (Phase 1+)

## Phase 1 Quick Start

```sh
cd clients/linux
cargo test
cargo clippy --all-targets -- -D warnings
cargo run -- probe
cargo run -- open-sample --dry-run
```
