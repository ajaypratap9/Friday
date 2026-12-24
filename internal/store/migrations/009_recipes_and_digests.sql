-- Phase 14 Migration 009: Teach mode demonstrations, versioned recipes, dry runs, and proactive digests.

CREATE TABLE IF NOT EXISTS teach_sessions (
    owner TEXT NOT NULL,
    session_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('recording','paused_sensitive','stopped','discarded')),
    indicator_visible INTEGER NOT NULL DEFAULT 1 CHECK(indicator_visible IN (0, 1)),
    stop_control_visible INTEGER NOT NULL DEFAULT 1 CHECK(stop_control_visible IN (0, 1)),
    events_json TEXT NOT NULL DEFAULT '[]',
    paused_sensitive_count INTEGER NOT NULL DEFAULT 0,
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, session_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS learned_recipes (
    owner TEXT NOT NULL,
    recipe_id TEXT NOT NULL,
    name TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    steps_json TEXT NOT NULL,
    params_json TEXT NOT NULL DEFAULT '{}',
    allowed_output_dir TEXT NOT NULL,
    destination_uri TEXT NOT NULL DEFAULT '',
    transcript_permitted INTEGER NOT NULL DEFAULT 0 CHECK(transcript_permitted IN (0, 1)),
    preview_only INTEGER NOT NULL DEFAULT 1 CHECK(preview_only IN (0, 1)),
    status TEXT NOT NULL CHECK(status IN ('draft','reviewed','scheduled','paused_needs_review','disabled','deleted')),
    review_digest TEXT NOT NULL,
    approved_grant_digest TEXT NOT NULL DEFAULT '',
    last_failed_reason TEXT NOT NULL DEFAULT '',
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, recipe_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS recipe_runs (
    run_id TEXT NOT NULL PRIMARY KEY,
    owner TEXT NOT NULL,
    recipe_id TEXT NOT NULL,
    version INTEGER NOT NULL,
    mode TEXT NOT NULL CHECK(mode IN ('dry_run','scheduled','manual')),
    dedup_key TEXT NOT NULL DEFAULT '',
    destination_path TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK(status IN ('passed','paused_review_required','failed')),
    reason TEXT NOT NULL DEFAULT '',
    created_utc INTEGER NOT NULL,
    FOREIGN KEY(owner, recipe_id) REFERENCES learned_recipes(owner, recipe_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_recipe_runs_dedup ON recipe_runs(owner, recipe_id, mode, dedup_key);

CREATE TABLE IF NOT EXISTS digest_preferences (
    owner TEXT NOT NULL PRIMARY KEY,
    daily_interrupt_budget INTEGER NOT NULL DEFAULT 4,
    muted INTEGER NOT NULL DEFAULT 0 CHECK(muted IN (0, 1)),
    snoozed_until_utc INTEGER NOT NULL DEFAULT 0,
    updated_utc INTEGER NOT NULL,
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS proactive_digests (
    owner TEXT NOT NULL,
    digest_id TEXT NOT NULL,
    trigger_key TEXT NOT NULL,
    digest_kind TEXT NOT NULL CHECK(digest_kind IN ('morning_brief','since_last_wake','meeting_brief','health_summary')),
    summary TEXT NOT NULL,
    verified_changes_json TEXT NOT NULL DEFAULT '[]',
    source_links_json TEXT NOT NULL DEFAULT '[]',
    blocked_items_json TEXT NOT NULL DEFAULT '[]',
    grouped_alerts_count INTEGER NOT NULL DEFAULT 0,
    why_seeing_this TEXT NOT NULL,
    delivered_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, digest_id),
    UNIQUE(owner, trigger_key),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);
