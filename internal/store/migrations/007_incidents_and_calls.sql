-- Phase 11 Migration 007: Priority alerts, incident cooldown grouping, and expiring call invitations.

CREATE TABLE IF NOT EXISTS alert_preferences (
    owner TEXT NOT NULL PRIMARY KEY,
    call_subscribed INTEGER NOT NULL DEFAULT 0 CHECK(call_subscribed IN (0, 1)),
    quiet_start_hour INTEGER NOT NULL DEFAULT 23,
    quiet_end_hour INTEGER NOT NULL DEFAULT 7,
    quiet_zone TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    allow_critical_override INTEGER NOT NULL DEFAULT 0 CHECK(allow_critical_override IN (0, 1)),
    cooldown_minutes INTEGER NOT NULL DEFAULT 30,
    updated_utc INTEGER NOT NULL,
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS incidents (
    owner TEXT NOT NULL,
    incident_id TEXT NOT NULL,
    dedup_key TEXT NOT NULL,
    severity TEXT NOT NULL CHECK(severity IN ('low','warning','critical')),
    source TEXT NOT NULL,
    summary TEXT NOT NULL,
    verified_facts TEXT NOT NULL DEFAULT '',
    next_action TEXT NOT NULL DEFAULT '',
    health_fail_count INTEGER NOT NULL DEFAULT 1,
    first_occurrence_utc INTEGER NOT NULL,
    last_occurrence_utc INTEGER NOT NULL,
    cooldown_until_utc INTEGER NOT NULL DEFAULT 0,
    last_call_utc INTEGER NOT NULL DEFAULT 0,
    acknowledged_utc INTEGER,
    missed_card_created INTEGER NOT NULL DEFAULT 0 CHECK(missed_card_created IN (0, 1)),
    state TEXT NOT NULL CHECK(state IN ('observing','open','escalated','missed','acknowledged','resolved')),
    PRIMARY KEY(owner, incident_id),
    UNIQUE(owner, dedup_key),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS call_invites (
    owner TEXT NOT NULL,
    call_id TEXT NOT NULL,
    incident_id TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    requested_media TEXT NOT NULL DEFAULT 'audio',
    video_consented INTEGER NOT NULL DEFAULT 0 CHECK(video_consented IN (0, 1)),
    push_ttl_seconds INTEGER NOT NULL DEFAULT 35,
    media_ticket TEXT NOT NULL DEFAULT '',
    dismissed_devices_json TEXT NOT NULL DEFAULT '[]',
    created_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, call_id),
    FOREIGN KEY(owner, call_id) REFERENCES calls(owner, call_id) ON DELETE CASCADE
);
