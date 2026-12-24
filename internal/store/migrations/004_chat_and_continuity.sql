-- Phase 7 Migration 004: Unified cross-device sync stream and snapshot retention horizon.

CREATE TABLE IF NOT EXISTS sync_events (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    owner TEXT NOT NULL,
    kind TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    thread_id TEXT NOT NULL DEFAULT '',
    payload_json TEXT NOT NULL DEFAULT '{}',
    created_utc INTEGER NOT NULL,
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS sync_events_owner_seq ON sync_events(owner, seq);

CREATE TABLE IF NOT EXISTS sync_retention (
    owner TEXT PRIMARY KEY,
    min_available_seq INTEGER NOT NULL DEFAULT 0,
    updated_utc INTEGER NOT NULL,
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);
