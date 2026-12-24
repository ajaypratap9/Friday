//! Phase 14 workspace checkpoints and dirty-file-preserving restoration (R17, P14-01).
//! Records project revision, safe URLs, selected files, task IDs, and next decision while
//! excluding private tabs, credentials, clipboard, and unsaved buffers by default.

use std::fmt;

use crate::sha256::Sha256;

/// Captured browser tab metadata prior to privacy & secret filtering.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CapturedTab {
    pub title: String,
    pub url: String,
    pub is_private: bool,
    pub app_label: String,
}

/// Dirty unsaved buffer in the owner's current editor or project tree.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DirtyBuffer {
    pub rel_path: String,
    pub content: String,
    pub dirty_sha256: String,
}

impl DirtyBuffer {
    pub fn new(rel_path: impl Into<String>, content: impl Into<String>) -> Self {
        let rel_path = rel_path.into();
        let content = content.into();
        let mut h = Sha256::default();
        h.update(content.as_bytes());
        Self {
            rel_path,
            content,
            dirty_sha256: h.finalize_hex(),
        }
    }
}

/// Raw capture request before privacy filtering constructs an immutable checkpoint.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WorkspaceCaptureInput {
    pub project_id: String,
    pub revision: String,
    pub selected_files: Vec<String>,
    pub open_tabs: Vec<CapturedTab>,
    pub task_ids: Vec<String>,
    pub next_decision: String,
    pub clipboard_text: Option<String>,
    pub unsaved_buffers: Vec<DirtyBuffer>,
    pub created_unix_ms: u64,
}

/// Persisted safe checkpoint containing zero private tabs, tokens, clipboard text, or unsaved edits.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WorkspaceCheckpoint {
    pub checkpoint_id: String,
    pub project_id: String,
    pub revision: String,
    pub selected_files: Vec<String>,
    pub safe_urls: Vec<String>,
    pub task_ids: Vec<String>,
    pub next_decision: String,
    pub created_unix_ms: u64,
    pub excluded_private_tabs: usize,
    pub excluded_secret_items: usize,
    pub excluded_clipboard: bool,
    pub excluded_unsaved_buffers: usize,
}

/// Owner's live desktop workspace state at restore time.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CurrentWorkspaceState {
    pub session_id: String,
    pub current_project_id: String,
    pub current_revision: String,
    pub dirty_files: Vec<DirtyBuffer>,
    pub open_tabs: Vec<String>,
    pub focused_files: Vec<String>,
    pub restored_checkpoint_ids: Vec<String>,
}

/// Conflict-handling choice presented when dirty files or revision differences exist.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RestoreModeDecision {
    DirectCleanRestore,
    SideBySideOrMergeChoice {
        reason: String,
        preserved_dirty_files: Vec<String>,
        options: Vec<String>,
    },
    AlreadyRestoredInSession,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RestoreReport {
    pub checkpoint_id: String,
    pub project_id: String,
    pub revision: String,
    pub next_decision: String,
    pub decision: RestoreModeDecision,
    pub restored_tabs_count: usize,
    pub restored_files_count: usize,
    pub dirty_files_untouched: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RestoreError {
    EmptyProjectOrRevision,
    UnsafePath(String),
}

impl fmt::Display for RestoreError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptyProjectOrRevision => {
                write!(
                    f,
                    "project_id and revision are required for workspace checkpoint"
                )
            }
            Self::UnsafePath(p) => write!(f, "unsafe relative path rejected: {p}"),
        }
    }
}

fn contains_sensitive_token_or_query(text: &str) -> bool {
    let lower = text.to_ascii_lowercase();
    lower.contains("token=")
        || lower.contains("access_token=")
        || lower.contains("code=")
        || lower.contains("password=")
        || lower.contains("secret=")
        || lower.contains("authorization: bearer")
        || lower.contains("aiza")
        || lower.contains("aq.ab8")
        || lower.contains("gsk_")
        || lower.contains("sk-ant-")
}

fn is_safe_url(raw: &str) -> bool {
    let lower = raw.trim().to_ascii_lowercase();
    (lower.starts_with("https://") || lower.starts_with("http://127.0.0.1"))
        && !contains_sensitive_token_or_query(raw)
}

fn sanitize_rel_paths(paths: &[String]) -> Result<Vec<String>, RestoreError> {
    let mut out = Vec::new();
    for p in paths {
        let trimmed = p.trim();
        if trimmed.is_empty() {
            continue;
        }
        if trimmed.starts_with('/')
            || trimmed.contains("..")
            || trimmed.contains('\0')
            || contains_sensitive_token_or_query(trimmed)
        {
            return Err(RestoreError::UnsafePath(p.clone()));
        }
        if !out.iter().any(|existing| existing == trimmed) {
            out.push(trimmed.to_string());
        }
    }
    Ok(out)
}

/// Step 1: Captures a clean workspace checkpoint excluding private tabs, credentials,
/// clipboard content, and unsaved edits by default.
pub fn record_workspace_checkpoint(
    input: &WorkspaceCaptureInput,
) -> Result<WorkspaceCheckpoint, RestoreError> {
    if input.project_id.trim().is_empty() || input.revision.trim().is_empty() {
        return Err(RestoreError::EmptyProjectOrRevision);
    }
    let selected_files = sanitize_rel_paths(&input.selected_files)?;

    let mut safe_urls = Vec::new();
    let mut excluded_private_tabs = 0usize;
    let mut excluded_secret_items = 0usize;
    for tab in &input.open_tabs {
        if tab.is_private {
            excluded_private_tabs += 1;
            continue;
        }
        if !is_safe_url(&tab.url) || contains_sensitive_token_or_query(&tab.title) {
            excluded_secret_items += 1;
            continue;
        }
        if !safe_urls.iter().any(|u| u == &tab.url) {
            safe_urls.push(tab.url.clone());
        }
    }

    let safe_next_decision = if contains_sensitive_token_or_query(&input.next_decision) {
        excluded_secret_items += 1;
        "[redacted sensitive next decision detail]".to_string()
    } else {
        input.next_decision.trim().to_string()
    };

    let mut h = Sha256::default();
    h.update(input.project_id.as_bytes());
    h.update(b"|");
    h.update(input.revision.as_bytes());
    h.update(b"|");
    h.update(input.created_unix_ms.to_string().as_bytes());
    let digest = h.finalize_hex();

    Ok(WorkspaceCheckpoint {
        checkpoint_id: format!("WCP-{}", &digest[..8]),
        project_id: input.project_id.trim().to_string(),
        revision: input.revision.trim().to_string(),
        selected_files,
        safe_urls,
        task_ids: input.task_ids.clone(),
        next_decision: safe_next_decision,
        created_unix_ms: input.created_unix_ms,
        excluded_private_tabs,
        excluded_secret_items,
        excluded_clipboard: input.clipboard_text.as_ref().is_some_and(|c| !c.is_empty()),
        excluded_unsaved_buffers: input.unsaved_buffers.len(),
    })
}

/// Compares checkpoint against live workspace dirty buffers, preserves all unsaved files
/// untouched (`P14-01`), offers merge or side-by-side restoration on conflicts, and guarantees
/// per-session idempotency so tabs never reopen twice.
pub fn restore_workspace_checkpoint(
    checkpoint: &WorkspaceCheckpoint,
    current: &mut CurrentWorkspaceState,
) -> RestoreReport {
    if current
        .restored_checkpoint_ids
        .iter()
        .any(|id| id == &checkpoint.checkpoint_id)
    {
        return RestoreReport {
            checkpoint_id: checkpoint.checkpoint_id.clone(),
            project_id: checkpoint.project_id.clone(),
            revision: checkpoint.revision.clone(),
            next_decision: checkpoint.next_decision.clone(),
            decision: RestoreModeDecision::AlreadyRestoredInSession,
            restored_tabs_count: 0,
            restored_files_count: 0,
            dirty_files_untouched: true,
        };
    }

    let before_hashes: Vec<(String, String)> = current
        .dirty_files
        .iter()
        .map(|d| (d.rel_path.clone(), d.dirty_sha256.clone()))
        .collect();

    let dirty_paths: Vec<String> = current
        .dirty_files
        .iter()
        .map(|d| d.rel_path.clone())
        .collect();
    let revision_differs = current.current_revision != checkpoint.revision
        || current.current_project_id != checkpoint.project_id;

    let mut opened_tabs = 0usize;
    for url in &checkpoint.safe_urls {
        if !current.open_tabs.iter().any(|u| u == url) {
            current.open_tabs.push(url.clone());
            opened_tabs += 1;
        }
    }

    // Focus ONLY clean files; dirty files remain untouched in owner editor buffers.
    let mut opened_files = 0usize;
    for rel in &checkpoint.selected_files {
        let is_dirty = dirty_paths.iter().any(|d| d == rel);
        if !is_dirty && !current.focused_files.iter().any(|f| f == rel) {
            current.focused_files.push(rel.clone());
            opened_files += 1;
        }
    }

    current
        .restored_checkpoint_ids
        .push(checkpoint.checkpoint_id.clone());

    let decision = if !dirty_paths.is_empty() || revision_differs {
        RestoreModeDecision::SideBySideOrMergeChoice {
            reason: format!(
                "Working tree has {} dirty file(s) on revision {} (checkpoint={}); select Side-by-Side view or Merge safely.",
                dirty_paths.len(),
                current.current_revision,
                checkpoint.revision
            ),
            preserved_dirty_files: dirty_paths,
            options: vec![
                "open_checkpoint_side_by_side".to_string(),
                "merge_clean_tabs_only".to_string(),
            ],
        }
    } else {
        RestoreModeDecision::DirectCleanRestore
    };

    let dirty_files_untouched = current.dirty_files.len() == before_hashes.len()
        && current
            .dirty_files
            .iter()
            .zip(before_hashes.iter())
            .all(|(cur, (p, sha))| cur.rel_path == *p && cur.dirty_sha256 == *sha);

    RestoreReport {
        checkpoint_id: checkpoint.checkpoint_id.clone(),
        project_id: checkpoint.project_id.clone(),
        revision: checkpoint.revision.clone(),
        next_decision: checkpoint.next_decision.clone(),
        decision,
        restored_tabs_count: opened_tabs,
        restored_files_count: opened_files,
        dirty_files_untouched,
    }
}
