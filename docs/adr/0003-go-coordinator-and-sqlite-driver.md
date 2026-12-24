# ADR 0003: Go Coordinator Runtime and Pinned Pure-Go SQLite Driver

- **Date:** 2026-12-24
- **Status:** Accepted
- **Context:** Phase 2 (`cmd/fridayd`) requires a single Go coordinator backed by local SQLite with WAL mode, foreign keys, FTS5 lexical search, online backup/restore verification, and a 256 MiB application footprint target (`40 MiB` binary budget). The host provides `go1.27.4` (`linux/amd64`) and `sqlite3 3.46.1`, without `libsqlite3-dev` headers.
- **Decision:**
  1. Use `modernc.org/sqlite` (pure Go translation of SQLite, BSD-3-Clause, `CGO_ENABLED=0`) pinned in `go.mod` and `go.sum`.
  2. Configure every connection with `PRAGMA foreign_keys = ON`, `PRAGMA journal_mode = WAL`, `PRAGMA synchronous = NORMAL`, and `PRAGMA busy_timeout = 5000`, serializing coordinator writes through a dedicated single-writer connection (`SetMaxOpenConns(1)` for writer, bounded read pool `SetMaxOpenConns(2)` for short reads per `reference/vps.md`).
  3. Use standard library `net/http`, `embed` for SQL migrations, and `VACUUM INTO` for consistent online backup snapshots.
- **Consequences:** Zero CGO/C-header dependencies, native FTS5 support out of the box, clean `CGO_ENABLED=0` cross-compilation for any Linux VPS, and deterministic `go test -race` verification. Binary size and RSS will be measured and recorded in Phase 2 evidence.
