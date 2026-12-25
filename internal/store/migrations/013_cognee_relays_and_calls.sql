-- Phase 17 Migration 013: Cross-user human call relays, per-user voice call transcripts,
-- and continuous per-user behavioral profiles backed by SQLite + Cognee knowledge graph.

CREATE TABLE IF NOT EXISTS relay_missions (
    mission_id TEXT PRIMARY KEY,
    requester_owner TEXT NOT NULL,
    requester_name TEXT NOT NULL,
    requester_thread_id TEXT NOT NULL DEFAULT 'thread-proactive',
    target_owner TEXT NOT NULL,
    target_name TEXT NOT NULL,
    question_text TEXT NOT NULL,
    call_id TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','ringing','in_call','completed','missed','cancelled')),
    answer_text TEXT NOT NULL DEFAULT '',
    teammate_note TEXT NOT NULL DEFAULT '',
    transcript TEXT NOT NULL DEFAULT '',
    report_back_call INTEGER NOT NULL DEFAULT 0 CHECK(report_back_call IN (0, 1)),
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    FOREIGN KEY(requester_owner) REFERENCES owners(owner) ON DELETE CASCADE,
    FOREIGN KEY(target_owner) REFERENCES owners(owner) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS relay_missions_target_idx ON relay_missions(target_owner, state, updated_utc);
CREATE INDEX IF NOT EXISTS relay_missions_call_idx ON relay_missions(call_id);
CREATE INDEX IF NOT EXISTS relay_missions_req_idx ON relay_missions(requester_owner, updated_utc);

CREATE TABLE IF NOT EXISTS call_transcripts (
    call_log_id TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    call_id TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'admin',
    partner_name TEXT NOT NULL DEFAULT '',
    transcript TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    started_utc INTEGER NOT NULL,
    ended_utc INTEGER NOT NULL,
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS call_transcripts_owner_idx ON call_transcripts(owner, ended_utc);

CREATE TABLE IF NOT EXISTS user_behavior_profiles (
    owner TEXT PRIMARY KEY,
    display_name TEXT NOT NULL DEFAULT '',
    traits_json TEXT NOT NULL DEFAULT '[]',
    recent_notes TEXT NOT NULL DEFAULT '',
    interaction_count INTEGER NOT NULL DEFAULT 0,
    updated_utc INTEGER NOT NULL,
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);
