//! Phase 14 Linux workspace checkpoint privacy & dirty-project restore tests (P14-01).

use friday_linux::desktop::restore::{
    record_workspace_checkpoint, restore_workspace_checkpoint, CapturedTab, CurrentWorkspaceState,
    DirtyBuffer, RestoreModeDecision, WorkspaceCaptureInput,
};

#[test]
fn p14_01_dirty_project_restore_keeps_unsaved_files_intact_and_is_idempotent() {
    let capture = WorkspaceCaptureInput {
        project_id: "friday-app".to_string(),
        revision: "rev-120".to_string(),
        selected_files: vec!["src/main.rs".to_string(), "docs/notes.md".to_string()],
        open_tabs: vec![
            CapturedTab {
                title: "Coordinator PR".to_string(),
                url: "https://github.com/ajaypratap9/Friday".to_string(),
                is_private: false,
                app_label: "Browser".to_string(),
            },
            CapturedTab {
                title: "Bank Incognito".to_string(),
                url: "https://bank.example/login".to_string(),
                is_private: true,
                app_label: "Browser".to_string(),
            },
            CapturedTab {
                title: "OAuth Callback".to_string(),
                url: "https://auth.example/cb?token=secret123".to_string(),
                is_private: false,
                app_label: "Browser".to_string(),
            },
        ],
        task_ids: vec!["TSK-14".to_string()],
        next_decision: "Decide between side-by-side or merge on src/main.rs".to_string(),
        clipboard_text: Some("CLIPBOARD_PRIVATE_TEXT".to_string()),
        unsaved_buffers: vec![DirtyBuffer::new("src/main.rs", "// old unsaved draft")],
        created_unix_ms: 1_766_601_000_000,
    };

    let checkpoint = record_workspace_checkpoint(&capture).expect("checkpoint creation succeeds");
    assert_eq!(checkpoint.excluded_private_tabs, 1);
    assert_eq!(checkpoint.excluded_secret_items, 1);
    assert!(checkpoint.excluded_clipboard);
    assert_eq!(checkpoint.excluded_unsaved_buffers, 1);
    assert_eq!(
        checkpoint.safe_urls,
        vec!["https://github.com/ajaypratap9/Friday"]
    );

    // P14-01: Live project currently has unsaved dirty work in `src/main.rs`.
    let unsaved_draft = DirtyBuffer::new(
        "src/main.rs",
        "// CRITICAL UNSAVED OWNER EDITS\nfn work() {}",
    );
    let expected_sha = unsaved_draft.dirty_sha256.clone();

    let mut current = CurrentWorkspaceState {
        session_id: "sess-morning-1".to_string(),
        current_project_id: "friday-app".to_string(),
        current_revision: "rev-125".to_string(),
        dirty_files: vec![unsaved_draft],
        open_tabs: vec![],
        focused_files: vec![],
        restored_checkpoint_ids: vec![],
    };

    let report = restore_workspace_checkpoint(&checkpoint, &mut current);
    assert!(report.dirty_files_untouched);
    assert_eq!(current.dirty_files[0].dirty_sha256, expected_sha);
    assert_eq!(
        current.dirty_files[0].content,
        "// CRITICAL UNSAVED OWNER EDITS\nfn work() {}"
    );
    assert!(matches!(
        report.decision,
        RestoreModeDecision::SideBySideOrMergeChoice { .. }
    ));
    assert_eq!(report.restored_tabs_count, 1);
    assert_eq!(report.restored_files_count, 1); // Only clean `docs/notes.md` opened; dirty `src/main.rs` untouched.

    // Re-running restore within the same session must NOT reopen tabs repeatedly.
    let second = restore_workspace_checkpoint(&checkpoint, &mut current);
    assert_eq!(
        second.decision,
        RestoreModeDecision::AlreadyRestoredInSession
    );
    assert_eq!(second.restored_tabs_count, 0);
    assert_eq!(current.open_tabs.len(), 1);
}
