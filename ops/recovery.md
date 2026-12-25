# FRIDAY • Operations, Backup Restore & Progressive Release Runbook

Covers Phases 1–16 recovery, isolated restore drills (`R22`, `P16-02`), AI-off boot (`R21`, `P16-01`), clean uninstall (`P16-04`), and coordinator resource checks (`R07`, `P16-03`).

## 1. Progressive Release Gates & Rollback Triggers

1. **Simulation mode:** Run tests (`go test -race ./...`, `cargo test --locked`, `npm --prefix workers test`, Android Robolectric) before installing.
2. **Read-only mode:** Verify `/readyz`, `/v1/diagnostics`, memory search, and incident correlation with writes gated off.
3. **Reversible desktop work:** Enable `workspace.open_sample`, Teach mode preview (`preview_only=true`), and file intake/verify on isolated copies.
4. **Privileged host operations:** Require exact non-expired SHA-256 grants (`helper.rs`, `tools/registry.go`, `recipes/run.go`).
5. **Immediate release block & rollback triggers:** Any scope breach, wrong destination target, duplicate irreversible action, stuck microphone, or RSS/storage budget breach immediately disables orchestration (`DisableOrchestration`), falls back to the prior known-good package tag, and holds automation until fixed and retested.

## 2. Encrypted Backup & Isolated Restore Rehearsal (`P16-02`)

```sh
# 1) Consistent online SQLite snapshot
./fridayd --db /var/lib/friday/friday.db --backup-to /tmp/friday-backup.db

# 2) Encrypt snapshot off-host (age / gpg passphrase or hardware key)
age -p -o /var/backups/friday-$(date +%F).db.age /tmp/friday-backup.db

# 3) Restore into isolated temp path (outbound pushes, workers, and schedules disabled)
./fridayd --restore-verify /tmp/friday-restored.db
```

On restore, `store.RestoreAndVerify` enforces:
- SQLite `PRAGMA integrity_check` and `PRAGMA foreign_key_check`.
- Active in-flight `steps` fenced (`generation = generation + 1`, `lease_until = NULL`, `step_state = 'uncertain'`) so stale worker receipts fail with `409 STALE_REVISION`.
- Pending `outbox_deliveries` set to `cancelled` (no replayed push notifications).
- Unused `grants` revoked, `learned_recipes` schedules disabled, active `work_graphs` frozen, `calls` expired, and forgotten memory tombstones purged from `memory_fts` & `memory_embeddings`.

## 3. Reconciling Pending Incidents & Boot Recovery (`P16-01`)

- Re-open `/v1/alerts/incidents` and `/v1/incidents/workflow` after restore; resolve stale items explicitly before re-enabling alerts.
- If AI crashes or host waits on startup: verify `packaging/linux/friday-user.service` uses `After=graphical-session.target` (`WantedBy=default.target`) with NO `network-online.target` blocker.
- To boot immediately with AI completely disabled while keeping login, network, and recovery working:
  ```sh
  sudo mkdir -p /etc/friday && sudo touch /etc/friday/ai-disabled
  systemctl --user stop friday-user.service || true
  ```

## 4. Clean Uninstall Preserving Owner Choice (`P16-04`)

- **Linux (retain owner config/data):** `./packaging/linux/uninstall.sh`
- **Linux (full purge of local client state):** `./packaging/linux/uninstall.sh --purge-data`
- **Android clients (coordinator data untouched unless explicitly erased):**
  `adb uninstall com.ajay.friday` and `adb uninstall com.ajay.friday.teammate`
