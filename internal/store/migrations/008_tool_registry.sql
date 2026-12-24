-- Phase 13 Migration 008: Reviewed tool registry, capability bindings, and host package approval ledger.

CREATE TABLE IF NOT EXISTS registered_tools (
    owner TEXT NOT NULL,
    tool_id TEXT NOT NULL,
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    publisher TEXT NOT NULL,
    license TEXT NOT NULL,
    arch TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    inputs_schema_json TEXT NOT NULL,
    allowed_dirs_json TEXT NOT NULL,
    timeout_ms INTEGER NOT NULL,
    verify_cmd TEXT NOT NULL,
    uninstall_instructions TEXT NOT NULL,
    install_scope TEXT NOT NULL CHECK(install_scope IN ('job_local', 'host')),
    smoke_tested INTEGER NOT NULL DEFAULT 0 CHECK(smoke_tested IN (0, 1)),
    no_host_credentials INTEGER NOT NULL DEFAULT 1 CHECK(no_host_credentials IN (0, 1)),
    status TEXT NOT NULL CHECK(status IN ('pending_review', 'approved', 'revoked', 'invalidated')),
    review_digest TEXT NOT NULL,
    approved_digest TEXT NOT NULL DEFAULT '',
    reviewed_utc INTEGER,
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, tool_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS tool_reviews (
    review_id TEXT NOT NULL PRIMARY KEY,
    owner TEXT NOT NULL,
    tool_id TEXT NOT NULL,
    version TEXT NOT NULL,
    action TEXT NOT NULL CHECK(action IN ('proposed', 'approved', 'denied', 'invalidated', 'revoked', 'executed_local', 'host_blocked')),
    review_digest TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    created_utc INTEGER NOT NULL,
    FOREIGN KEY(owner, tool_id) REFERENCES registered_tools(owner, tool_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_tool_reviews_owner_tool ON tool_reviews(owner, tool_id, created_utc DESC);
