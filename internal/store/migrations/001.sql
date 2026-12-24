-- Phase 2 Migration 001: Supplied core relational schema (derived from FRIDAY-Build-Plan/examples/core.sql).
-- Runs under PRAGMA foreign_keys = ON with UTC integer millisecond timestamps.

CREATE TABLE IF NOT EXISTS devices (
    owner TEXT NOT NULL,
    device TEXT NOT NULL,
    epoch INTEGER NOT NULL DEFAULT 1,
    mode TEXT NOT NULL CHECK(mode IN ('wake_only','remote_ready','active','revoked')),
    PRIMARY KEY(owner, device)
);

CREATE TABLE IF NOT EXISTS tasks (
    owner TEXT NOT NULL,
    task TEXT NOT NULL,
    request_key TEXT NOT NULL,
    request_digest TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('queued','waiting_device','waiting_approval','running','verifying','uncertain','cancelling','cancelled','failed','succeeded','expired')),
    expires INTEGER NOT NULL,
    PRIMARY KEY(owner, task),
    UNIQUE(owner, request_key)
);

CREATE TABLE IF NOT EXISTS steps (
    owner TEXT NOT NULL,
    task TEXT NOT NULL,
    step TEXT NOT NULL,
    generation INTEGER NOT NULL DEFAULT 0,
    worker TEXT,
    lease_until INTEGER,
    operation_key TEXT NOT NULL,
    receipt TEXT,
    PRIMARY KEY(owner, task, step),
    UNIQUE(owner, operation_key),
    FOREIGN KEY(owner, task) REFERENCES tasks(owner, task)
);

CREATE TABLE IF NOT EXISTS events (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    owner TEXT NOT NULL,
    task TEXT NOT NULL,
    kind TEXT NOT NULL,
    sent INTEGER NOT NULL DEFAULT 0 CHECK(sent IN (0, 1)),
    FOREIGN KEY(owner, task) REFERENCES tasks(owner, task)
);
CREATE INDEX IF NOT EXISTS owner_events ON events(owner, seq);

CREATE TABLE IF NOT EXISTS calls (
    owner TEXT NOT NULL,
    call_id TEXT NOT NULL,
    expires INTEGER NOT NULL,
    claimed_by TEXT,
    state TEXT NOT NULL CHECK(state IN ('offered','claimed','ended','expired')),
    PRIMARY KEY(owner, call_id),
    FOREIGN KEY(owner, claimed_by) REFERENCES devices(owner, device)
);
