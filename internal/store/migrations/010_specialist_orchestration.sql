-- Phase 15 Migration 010: Specialist worker orchestration graph, handoff receipts, and incident workflow ledger.

CREATE TABLE IF NOT EXISTS work_graphs (
    owner TEXT NOT NULL,
    graph_id TEXT NOT NULL,
    goal TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('planned','running','paused_budget','blocked_review','completed','cancelled','expired','disabled')),
    orchestration_disabled INTEGER NOT NULL DEFAULT 0 CHECK(orchestration_disabled IN (0, 1)),
    step_budget_default INTEGER NOT NULL DEFAULT 8,
    max_depth INTEGER NOT NULL DEFAULT 2,
    deadline_utc INTEGER NOT NULL,
    cost_limit_cents INTEGER NOT NULL DEFAULT 500,
    spent_cents INTEGER NOT NULL DEFAULT 0,
    total_requests INTEGER NOT NULL DEFAULT 0,
    active_heavy_workers INTEGER NOT NULL DEFAULT 0,
    cancel_trace_json TEXT NOT NULL DEFAULT '[]',
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, graph_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS work_nodes (
    owner TEXT NOT NULL,
    graph_id TEXT NOT NULL,
    node_id TEXT NOT NULL,
    parent_node_id TEXT NOT NULL DEFAULT '',
    depth INTEGER NOT NULL DEFAULT 0,
    role TEXT NOT NULL CHECK(role IN ('research','browser','developer','vision','memory','system','secretary','reviewer')),
    step_index INTEGER NOT NULL,
    depends_on_json TEXT NOT NULL DEFAULT '[]',
    allowed_tools_json TEXT NOT NULL DEFAULT '[]',
    allowed_destinations_json TEXT NOT NULL DEFAULT '[]',
    output_type TEXT NOT NULL,
    expected_revision TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK(status IN ('pending','running','verified','failed','blocked_evidence','cancelled','expired')),
    evidence_ref TEXT NOT NULL DEFAULT '',
    failure_reason TEXT NOT NULL DEFAULT '',
    retry_count INTEGER NOT NULL DEFAULT 0,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, graph_id, node_id),
    FOREIGN KEY(owner, graph_id) REFERENCES work_graphs(owner, graph_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS handoff_receipts (
    owner TEXT NOT NULL,
    receipt_id TEXT NOT NULL,
    graph_id TEXT NOT NULL DEFAULT '',
    task_id TEXT NOT NULL,
    from_device TEXT NOT NULL,
    to_device TEXT NOT NULL,
    base_revision TEXT NOT NULL,
    verified_node_id TEXT NOT NULL DEFAULT '',
    proposal_summary TEXT NOT NULL,
    local_diff_status TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK(status IN ('issued_to_phone','comparison_required','resumed','cancelled')),
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, receipt_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS incident_workflows (
    owner TEXT NOT NULL,
    incident_id TEXT NOT NULL,
    dedup_key TEXT NOT NULL,
    source_release_revision TEXT NOT NULL,
    sanitized_logs_json TEXT NOT NULL DEFAULT '[]',
    staging_repro_passed INTEGER NOT NULL DEFAULT 0 CHECK(staging_repro_passed IN (0, 1)),
    failing_check TEXT NOT NULL DEFAULT '',
    proposed_recovery TEXT NOT NULL DEFAULT '',
    staging_patch_id TEXT NOT NULL DEFAULT '',
    review_blocked INTEGER NOT NULL DEFAULT 0 CHECK(review_blocked IN (0, 1)),
    review_evidence_json TEXT NOT NULL DEFAULT '[]',
    call_decision_triggered INTEGER NOT NULL DEFAULT 0 CHECK(call_decision_triggered IN (0, 1)),
    production_changed INTEGER NOT NULL DEFAULT 0 CHECK(production_changed IN (0, 1)),
    status TEXT NOT NULL CHECK(status IN ('investigating','staging_verified','review_blocked','ready_for_owner_decision','closed')),
    created_utc INTEGER NOT NULL,
    updated_utc INTEGER NOT NULL,
    PRIMARY KEY(owner, incident_id),
    FOREIGN KEY(owner) REFERENCES owners(owner) ON DELETE CASCADE
);
