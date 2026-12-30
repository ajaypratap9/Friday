-- Provider acceptance is not a phone acknowledgement. No question text in the delivery queue.
CREATE TABLE call_endpoints (
 owner TEXT NOT NULL, installation TEXT NOT NULL, principal TEXT NOT NULL,
 provider TEXT NOT NULL CHECK (provider IN ('fcm','apns')), token TEXT NOT NULL UNIQUE,
 renewed INTEGER NOT NULL, role TEXT NOT NULL, PRIMARY KEY(owner,installation)
);
CREATE TABLE call_delivery (
 owner TEXT NOT NULL, call_id TEXT NOT NULL, installation TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('waiting','sending','accepted','failed','ringing')),
 attempts INTEGER NOT NULL DEFAULT 0, retry_at INTEGER NOT NULL DEFAULT 0, changed INTEGER NOT NULL,
 PRIMARY KEY(owner,call_id,installation),
 FOREIGN KEY(owner,call_id) REFERENCES calls(owner,call_id) ON DELETE CASCADE
);
CREATE INDEX call_dispatch ON call_delivery(state,retry_at);
CREATE INDEX call_expiration ON calls(state,expires);
CREATE TABLE missed_questions (
 mission_id TEXT PRIMARY KEY REFERENCES relay_missions(mission_id) ON DELETE CASCADE,
 posted INTEGER NOT NULL DEFAULT 0
);
-- Only offers that never became active generate a missed question.
CREATE TRIGGER relay_missed AFTER UPDATE OF state ON calls
WHEN OLD.state='offered' AND NEW.state IN ('expired','ended')
BEGIN
 UPDATE relay_missions SET state='missed',updated_utc=MIN(NEW.expires,unixepoch('now')*1000)
 WHERE target_owner=NEW.owner AND call_id=NEW.call_id AND state IN ('pending','ringing');
 INSERT OR IGNORE INTO missed_questions(mission_id)
 SELECT mission_id FROM relay_missions WHERE target_owner=NEW.owner AND call_id=NEW.call_id AND state='missed';
END;
CREATE TRIGGER relay_answer AFTER UPDATE OF state ON calls
WHEN OLD.state='offered' AND NEW.state='claimed'
BEGIN
 UPDATE relay_missions SET state='in_call' WHERE target_owner=NEW.owner AND call_id=NEW.call_id AND state IN ('pending','ringing');
END;
CREATE TRIGGER stop_push_on_revoke AFTER UPDATE OF mode ON devices WHEN NEW.mode='revoked'
BEGIN
 DELETE FROM device_telemetry WHERE owner=NEW.owner AND device_id=NEW.device AND category='location';
 DELETE FROM call_endpoints WHERE owner=NEW.owner AND (principal=NEW.device OR installation=NEW.device);
END;

-- Pre-lease fixes cannot be carried over.
DELETE FROM device_telemetry WHERE category='location';

-- Ephemeral volunteer sessions never have a login, bearer or refresh token.
CREATE TABLE volunteer_sessions (
 owner TEXT NOT NULL,device TEXT PRIMARY KEY, expires INTEGER NOT NULL,
 sequence INTEGER NOT NULL DEFAULT 0, preset TEXT NOT NULL DEFAULT '', pixels BLOB,
 FOREIGN KEY(owner,device) REFERENCES devices(owner,device) ON DELETE CASCADE
);
CREATE TRIGGER stop_volunteer AFTER UPDATE OF mode ON devices WHEN NEW.mode='revoked'
BEGIN
 DELETE FROM volunteer_sessions WHERE owner=NEW.owner AND device=NEW.device;
END;
