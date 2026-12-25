-- Phase 17 Migration 012: Per-user role scopes, paginated gallery slices, and device utility commands.

CREATE TABLE IF NOT EXISTS user_scopes (
    username TEXT PRIMARY KEY,
    role TEXT NOT NULL,
    scopes_json TEXT NOT NULL,
    updated_utc INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS device_gallery_items (
    owner TEXT NOT NULL,
    device_id TEXT NOT NULL,
    item_index INTEGER NOT NULL,
    media_id TEXT NOT NULL DEFAULT '',
    filename TEXT NOT NULL DEFAULT '',
    taken_utc INTEGER NOT NULL DEFAULT 0,
    thumb_base64 TEXT NOT NULL DEFAULT '',
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, device_id, item_index)
);
CREATE INDEX IF NOT EXISTS idx_gallery_owner_dev ON device_gallery_items(owner, device_id, item_index);

CREATE TABLE IF NOT EXISTS device_commands (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    owner TEXT NOT NULL,
    device_id TEXT NOT NULL,
    command TEXT NOT NULL,
    args_json TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','dispatched','succeeded','failed')),
    result_json TEXT NOT NULL DEFAULT '{}',
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_dev_cmd_pending ON device_commands(owner, device_id, status, id);
