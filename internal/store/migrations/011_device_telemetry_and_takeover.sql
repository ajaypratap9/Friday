-- Phase 16+ Migration 011: Device telemetry inspection & live browser takeover frame/input relay.

CREATE TABLE IF NOT EXISTS device_telemetry (
    owner TEXT NOT NULL,
    device_id TEXT NOT NULL,
    category TEXT NOT NULL CHECK(category IN ('summary','notifications','contacts','location','gallery')),
    payload_json TEXT NOT NULL,
    granted INTEGER NOT NULL DEFAULT 0 CHECK(granted IN (0, 1)),
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, device_id, category)
);

CREATE TABLE IF NOT EXISTS browser_takeover_frames (
    owner TEXT NOT NULL,
    task_id TEXT NOT NULL,
    seq INTEGER NOT NULL DEFAULT 1,
    current_url TEXT NOT NULL DEFAULT '',
    status_text TEXT NOT NULL DEFAULT '',
    frame_jpeg_base64 TEXT NOT NULL DEFAULT '',
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, task_id)
);

CREATE TABLE IF NOT EXISTS browser_takeover_inputs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    owner TEXT NOT NULL,
    task_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('tap','type','scroll','navigate','back','key')),
    x_norm REAL NOT NULL DEFAULT 0,
    y_norm REAL NOT NULL DEFAULT 0,
    text_value TEXT NOT NULL DEFAULT '',
    url_value TEXT NOT NULL DEFAULT '',
    consumed INTEGER NOT NULL DEFAULT 0 CHECK(consumed IN (0, 1)),
    created_utc INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS browser_takeover_inputs_pending ON browser_takeover_inputs(owner, task_id, consumed, id);
