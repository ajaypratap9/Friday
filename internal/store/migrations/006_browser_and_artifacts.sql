-- Phase 9 Migration 006: Scoped artifact metadata storage and live browser takeover controls.

CREATE TABLE IF NOT EXISTS artifact_blobs (
    owner TEXT NOT NULL,
    artifact_id TEXT NOT NULL,
    storage_path TEXT NOT NULL,
    summary_json TEXT NOT NULL DEFAULT '{}',
    completed_utc INTEGER,
    PRIMARY KEY(owner, artifact_id),
    FOREIGN KEY(owner, artifact_id) REFERENCES artifacts(owner, artifact_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS browser_takeover_sessions (
    owner TEXT NOT NULL,
    task_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('automated','takeover_paused','resumed','stopped')),
    origin_url TEXT NOT NULL DEFAULT '',
    snapshot_suspended INTEGER NOT NULL DEFAULT 0 CHECK(snapshot_suspended IN (0, 1)),
    action_token TEXT NOT NULL DEFAULT '',
    generation INTEGER NOT NULL DEFAULT 1,
    expires_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, task_id),
    FOREIGN KEY(owner, task_id) REFERENCES tasks(owner, task) ON DELETE CASCADE
);
