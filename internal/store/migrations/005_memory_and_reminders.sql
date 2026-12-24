-- Phase 8 Migration 005: Versioned memory metadata, local semantic vectors,
-- persistent deletion tombstones, and deterministic reminder delivery ledger.

CREATE TABLE IF NOT EXISTS memory_meta (
    owner TEXT NOT NULL,
    memory_id TEXT NOT NULL,
    device_scope TEXT NOT NULL DEFAULT '',
    pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0, 1)),
    candidate_status TEXT NOT NULL DEFAULT 'approved' CHECK(candidate_status IN ('approved','pending_review','rejected')),
    superseded_by TEXT NOT NULL DEFAULT '',
    aliases_json TEXT NOT NULL DEFAULT '[]',
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, memory_id),
    FOREIGN KEY(owner, memory_id) REFERENCES memory_versions(owner, memory_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS memory_meta_status_idx ON memory_meta(owner, candidate_status, pinned);

CREATE TABLE IF NOT EXISTS memory_embeddings (
    owner TEXT NOT NULL,
    memory_id TEXT NOT NULL,
    vector_json TEXT NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, memory_id),
    FOREIGN KEY(owner, memory_id) REFERENCES memory_versions(owner, memory_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS memory_tombstones (
    owner TEXT NOT NULL,
    memory_id TEXT NOT NULL,
    tombstoned_utc INTEGER NOT NULL,
    reason TEXT NOT NULL DEFAULT 'user_forget',
    PRIMARY KEY(owner, memory_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reminder_meta (
    owner TEXT NOT NULL,
    schedule_id TEXT NOT NULL,
    event_time_utc INTEGER NOT NULL,
    lead_minutes INTEGER NOT NULL DEFAULT 30,
    project TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    source_ref TEXT NOT NULL DEFAULT '',
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, schedule_id),
    FOREIGN KEY(owner, schedule_id) REFERENCES occurrence_schedules(owner, schedule_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS reminder_deliveries (
    owner TEXT NOT NULL,
    occurrence_id TEXT NOT NULL,
    schedule_id TEXT NOT NULL,
    delivered_utc INTEGER NOT NULL,
    channel TEXT NOT NULL DEFAULT 'notification',
    message_text TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(owner, occurrence_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS reminder_deliveries_sched_idx ON reminder_deliveries(owner, schedule_id);
