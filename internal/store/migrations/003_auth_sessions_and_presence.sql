-- Phase 3 Migration 003: Owner passkey/recovery credentials, device metadata, rotating sessions, and decisions.

CREATE TABLE IF NOT EXISTS owner_credentials (
    owner TEXT NOT NULL,
    credential_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('passkey_p256','passkey_ed25519','recovery_secret')),
    public_key_pem TEXT NOT NULL DEFAULT '',
    secret_hash TEXT NOT NULL DEFAULT '',
    sign_count INTEGER NOT NULL DEFAULT 0,
    created_utc INTEGER NOT NULL,
    revoked_utc INTEGER,
    PRIMARY KEY(owner, credential_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS access_sessions (
    token_hash TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    device TEXT NOT NULL,
    epoch INTEGER NOT NULL,
    issued_utc INTEGER NOT NULL,
    expires_utc INTEGER NOT NULL,
    revoked_utc INTEGER,
    FOREIGN KEY(owner, device) REFERENCES devices(owner, device) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS access_sessions_device_idx ON access_sessions(owner, device, epoch);

CREATE TABLE IF NOT EXISTS refresh_tokens (
    token_hash TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    device TEXT NOT NULL,
    epoch INTEGER NOT NULL,
    family_id TEXT NOT NULL,
    issued_utc INTEGER NOT NULL,
    expires_utc INTEGER NOT NULL,
    used_utc INTEGER,
    revoked_utc INTEGER,
    FOREIGN KEY(owner, device) REFERENCES devices(owner, device) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS refresh_tokens_device_idx ON refresh_tokens(owner, device, epoch);

CREATE TABLE IF NOT EXISTS decisions (
    owner TEXT NOT NULL,
    decision_id TEXT NOT NULL,
    device TEXT NOT NULL,
    action_digest TEXT NOT NULL,
    bound_revision TEXT NOT NULL,
    approved INTEGER NOT NULL CHECK(approved IN (0, 1)),
    expires_utc INTEGER NOT NULL,
    used_utc INTEGER,
    created_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, decision_id),
    FOREIGN KEY(owner, device) REFERENCES devices(owner, device) ON DELETE CASCADE
);

ALTER TABLE devices ADD COLUMN display_name TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN platform TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE devices ADD COLUMN last_seen_utc INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN dormant INTEGER NOT NULL DEFAULT 0 CHECK(dormant IN (0, 1));
ALTER TABLE devices ADD COLUMN revoked_utc INTEGER;

ALTER TABLE pairings ADD COLUMN claimed_public_key_pem TEXT NOT NULL DEFAULT '';
ALTER TABLE pairings ADD COLUMN claimed_platform TEXT NOT NULL DEFAULT 'unknown';
ALTER TABLE pairings ADD COLUMN claimed_mode TEXT NOT NULL DEFAULT 'active';
