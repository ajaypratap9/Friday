-- Phase 2 Migration 002: Production contract extensions (reference/api.md) and Phase 2 queue metadata.
-- All timestamps use UTC Unix milliseconds; optimistic version checks are enforced where noted.

CREATE TABLE IF NOT EXISTS owners (
    owner TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    bootstrap_completed INTEGER NOT NULL DEFAULT 0 CHECK(bootstrap_completed IN (0, 1)),
    recovery_configured INTEGER NOT NULL DEFAULT 0 CHECK(recovery_configured IN (0, 1)),
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS session_epochs (
    owner TEXT NOT NULL,
    device TEXT NOT NULL,
    epoch INTEGER NOT NULL,
    issued_utc INTEGER NOT NULL,
    expires_utc INTEGER NOT NULL,
    revoked_utc INTEGER,
    PRIMARY KEY(owner, device, epoch),
    FOREIGN KEY(owner, device) REFERENCES devices(owner, device) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS device_keys (
    owner TEXT NOT NULL,
    device TEXT NOT NULL,
    key_id TEXT NOT NULL,
    public_key_pem TEXT NOT NULL,
    capability_revision INTEGER NOT NULL DEFAULT 1,
    capabilities_json TEXT NOT NULL DEFAULT '[]',
    last_seen_utc INTEGER NOT NULL,
    retention_until_utc INTEGER,
    PRIMARY KEY(owner, device),
    UNIQUE(owner, key_id),
    FOREIGN KEY(owner, device) REFERENCES devices(owner, device) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS pairings (
    owner TEXT NOT NULL,
    pairing_id TEXT NOT NULL,
    challenge_hash TEXT NOT NULL,
    short_code TEXT NOT NULL,
    proposed_device_name TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('pending','claimed','approved','rejected','expired')),
    expires_utc INTEGER NOT NULL,
    created_utc INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, pairing_id),
    UNIQUE(owner, challenge_hash),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS grants (
    owner TEXT NOT NULL,
    grant_id TEXT NOT NULL,
    device TEXT NOT NULL,
    scope TEXT NOT NULL,
    target TEXT NOT NULL,
    action_digest TEXT NOT NULL,
    bound_revision TEXT NOT NULL,
    single_use INTEGER NOT NULL DEFAULT 1 CHECK(single_use IN (0, 1)),
    used INTEGER NOT NULL DEFAULT 0 CHECK(used IN (0, 1)),
    expires_utc INTEGER NOT NULL,
    revoked_utc INTEGER,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, grant_id),
    FOREIGN KEY(owner, device) REFERENCES devices(owner, device) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS threads (
    owner TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    title TEXT NOT NULL,
    project TEXT NOT NULL DEFAULT '',
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    retention_until_utc INTEGER,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, thread_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS messages (
    owner TEXT NOT NULL,
    message_id TEXT NOT NULL,
    thread_id TEXT NOT NULL,
    client_id TEXT NOT NULL,
    sender_device TEXT NOT NULL,
    body_redacted TEXT NOT NULL,
    artifact_id TEXT,
    seq INTEGER NOT NULL,
    created_utc INTEGER NOT NULL,
    deleted_utc INTEGER,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, message_id),
    UNIQUE(owner, thread_id, client_id),
    FOREIGN KEY(owner, thread_id) REFERENCES threads(owner, thread_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS outbox_deliveries (
    owner TEXT NOT NULL,
    delivery_id TEXT NOT NULL,
    task TEXT NOT NULL,
    event_seq INTEGER NOT NULL,
    kind TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('pending','delivered','expired','cancelled')),
    attempts INTEGER NOT NULL DEFAULT 0,
    created_utc INTEGER NOT NULL,
    expires_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, delivery_id),
    FOREIGN KEY(owner, task) REFERENCES tasks(owner, task) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS outbox_pending_idx ON outbox_deliveries(owner, state, expires_utc);

CREATE TABLE IF NOT EXISTS occurrence_schedules (
    owner TEXT NOT NULL,
    schedule_id TEXT NOT NULL,
    title TEXT NOT NULL,
    local_time TEXT NOT NULL,
    iana_zone TEXT NOT NULL,
    rrule TEXT NOT NULL DEFAULT '',
    next_occurrence_id TEXT NOT NULL,
    next_fire_utc INTEGER NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('active','paused','completed','cancelled')),
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, schedule_id),
    UNIQUE(owner, next_occurrence_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS jobs (
    owner TEXT NOT NULL,
    job_id TEXT NOT NULL,
    task TEXT NOT NULL,
    role TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('queued','running','verifying','succeeded','failed','cancelled','expired')),
    budget_limit INTEGER NOT NULL DEFAULT 8,
    created_utc INTEGER NOT NULL,
    expires_utc INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, job_id),
    FOREIGN KEY(owner, task) REFERENCES tasks(owner, task) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS artifacts (
    owner TEXT NOT NULL,
    artifact_id TEXT NOT NULL,
    task TEXT,
    media_class TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    sha256 TEXT NOT NULL,
    audience TEXT NOT NULL,
    revision TEXT NOT NULL,
    created_utc INTEGER NOT NULL,
    expires_utc INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, artifact_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS memory_versions (
    owner TEXT NOT NULL,
    memory_id TEXT NOT NULL,
    record_type TEXT NOT NULL CHECK(record_type IN ('working','episode','fact','procedure','commitment','preference')),
    project TEXT NOT NULL DEFAULT '',
    sensitivity TEXT NOT NULL CHECK(sensitivity IN ('PUBLIC_TEST','SHARED','LOCAL_ONLY')),
    content_text TEXT NOT NULL,
    source_ref TEXT NOT NULL,
    valid_from_utc INTEGER NOT NULL,
    valid_until_utc INTEGER,
    tombstoned_utc INTEGER,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, memory_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE VIRTUAL TABLE IF NOT EXISTS memory_fts USING fts5(
    owner UNINDEXED,
    memory_id UNINDEXED,
    project UNINDEXED,
    content_text
);

CREATE TABLE IF NOT EXISTS profile_versions (
    owner TEXT NOT NULL,
    profile_id TEXT NOT NULL,
    purpose TEXT NOT NULL,
    storage_ref TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    created_utc INTEGER NOT NULL,
    expires_utc INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, profile_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS recipes (
    owner TEXT NOT NULL,
    recipe_id TEXT NOT NULL,
    title TEXT NOT NULL,
    steps_json TEXT NOT NULL,
    target_digest TEXT NOT NULL,
    reviewed_utc INTEGER,
    enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0, 1)),
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, recipe_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS quotas (
    owner TEXT NOT NULL,
    role TEXT NOT NULL,
    window_start_utc INTEGER NOT NULL,
    requests_used INTEGER NOT NULL DEFAULT 0,
    circuit_open_until_utc INTEGER NOT NULL DEFAULT 0,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, role),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS sync_cursors (
    owner TEXT NOT NULL,
    device TEXT NOT NULL,
    last_seq INTEGER NOT NULL DEFAULT 0,
    updated_utc INTEGER NOT NULL,
    retention_until_utc INTEGER,
    version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(owner, device),
    FOREIGN KEY(owner, device) REFERENCES devices(owner, device) ON DELETE CASCADE
);

-- Extend Phase 2 durable task queue & step lease metadata on core tables.
ALTER TABLE tasks ADD COLUMN operation TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN target TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN project TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN input_revision TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN payload_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE tasks ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN created_utc INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN updated_utc INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN version INTEGER NOT NULL DEFAULT 1;

ALTER TABLE steps ADD COLUMN step_state TEXT NOT NULL DEFAULT 'queued' CHECK(step_state IN ('queued','running','verifying','uncertain','succeeded','failed','cancelled','expired'));
ALTER TABLE steps ADD COLUMN due_utc INTEGER NOT NULL DEFAULT 0;
ALTER TABLE steps ADD COLUMN created_utc INTEGER NOT NULL DEFAULT 0;
ALTER TABLE steps ADD COLUMN updated_utc INTEGER NOT NULL DEFAULT 0;
ALTER TABLE steps ADD COLUMN outcome_json TEXT NOT NULL DEFAULT '';

ALTER TABLE events ADD COLUMN payload_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE events ADD COLUMN created_utc INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS steps_due_idx ON steps(step_state, due_utc, lease_until);
