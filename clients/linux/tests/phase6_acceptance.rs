//! Phase 6 acceptance, negative, and desktop/system safety tests (P06-01 through P06-04).

use std::fs;
use std::path::PathBuf;
use std::sync::atomic::AtomicU64;
use std::sync::Arc;
use std::time::{SystemTime, UNIX_EPOCH};

use friday_linux::clock::FakeClock;
use friday_linux::desktop::atspi::{
    assist_type_chunks, AssistOutcome, FocusedSurface, MockAtspiInspector, RecordingInputInjector,
    TargetWindow,
};
use friday_linux::desktop::portal::{
    MockPortalController, MonitorGeometry, PortalSession, PortalSource, VisualGuideOutcome,
};
use friday_linux::diagnostics::CapabilityState;
use friday_linux::panel::stop::{InputFence, StopController};
use friday_linux::system::adapters::{
    check_network_change_consequence, resolve_desktop_entry, NetworkBluetoothStatus,
};
use friday_linux::system::helper::{
    compute_system_grant_digest, validate_and_authorize_helper_call, ApprovedSystemGrant,
    HelperError, PrivilegedOperation,
};
use friday_linux::system::terminal::{
    run_bounded_project_command, BoundedProjectOp, CommandBounds,
};

fn temp_dir(tag: &str) -> PathBuf {
    let nanos = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(0);
    let p = std::env::temp_dir().join(format!("friday-p6-{tag}-{nanos}"));
    fs::create_dir_all(&p).expect("create temp dir");
    p
}

#[test]
fn p06_01_focus_switch_between_two_windows_stops_typing_and_releases_keys() {
    let gen = Arc::new(AtomicU64::new(1));
    let fence = InputFence::default();
    let stop_ctrl = StopController::new(Arc::clone(&gen), fence.clone());
    fence.record_key_down("KEY_SHIFT");

    // Window A is focused for chunk 1, then focus switches to Window B before chunk 2.
    let inspector = MockAtspiInspector::from_sequence(vec![
        FocusedSurface {
            app_id: "org.gnome.TextEditor".into(),
            window_title: "Notes A".into(),
            control_role: "text".into(),
            control_name: "body".into(),
            surface_revision: 10,
            is_sensitive_or_unknown_dialog: false,
        },
        // RecordingInputInjector calls focused_surface during chunk 1 type, then main loop checks chunk 2:
        FocusedSurface {
            app_id: "org.gnome.TextEditor".into(),
            window_title: "Notes A".into(),
            control_role: "text".into(),
            control_name: "body".into(),
            surface_revision: 10,
            is_sensitive_or_unknown_dialog: false,
        },
        FocusedSurface {
            app_id: "org.gnome.TextEditor".into(),
            window_title: "Notes B".into(),
            control_role: "text".into(),
            control_name: "body".into(),
            surface_revision: 11,
            is_sensitive_or_unknown_dialog: false,
        },
    ]);
    let mut injector = RecordingInputInjector::with_mirror(inspector.clone());
    let target = TargetWindow {
        app_id: "org.gnome.TextEditor".into(),
        window_title: "Notes A".into(),
    };

    let outcome = assist_type_chunks(
        &target,
        &["hello ", "world-in-B"],
        1,
        &inspector,
        &mut injector,
        &stop_ctrl,
        &fence,
    )
    .expect("assist check");

    assert!(matches!(
        outcome,
        AssistOutcome::AbortedFocusChanged {
            chunks_typed: 1,
            held_keys_released: 1,
            ..
        }
    ));
    assert_eq!(injector.typed_chunks.len(), 1);
    assert_eq!(injector.typed_chunks[0].0, "Notes A");
    assert_eq!(fence.held_count(), 0);
}

#[test]
fn p06_02_denied_portal_degrades_guide_to_text_without_alternate_capture() {
    let fence = InputFence::default();
    let mut session = PortalSession::new(fence.clone());
    let denied = MockPortalController {
        screenshot_state: CapabilityState::Denied,
        screencast_state: CapabilityState::Denied,
        eis_supported: false,
    };

    let outcome = session.request_visual_guide(
        &denied,
        Some(PortalSource::Window {
            title: "Notes A".into(),
        }),
        "Click Save in the top toolbar.",
    );

    assert_eq!(
        outcome,
        VisualGuideOutcome::GuideDegradedToText {
            reason: "portal permission denied".to_string(),
            text_guidance: "Click Save in the top toolbar.".to_string(),
            alternate_capture_started: false,
        }
    );
    assert!(!session.is_sharing());

    // Also confirm screen lock immediately ends an active portal session and releases held keys.
    let allowed = MockPortalController::default();
    fence.record_key_down("KEY_ALT");
    let ok_outcome = session.request_visual_guide(
        &allowed,
        Some(PortalSource::Monitor { id: "eDP-1".into() }),
        "Guide",
    );
    assert!(matches!(
        ok_outcome,
        VisualGuideOutcome::PortalCaptureReady {
            non_blocking_highlight: true,
            ..
        }
    ));
    assert!(session.is_sharing());
    session.on_screen_lock();
    assert!(!session.is_sharing());
    assert_eq!(fence.held_count(), 0);
}

#[test]
fn p06_03_bounded_project_test_runs_in_isolated_copy_and_sanitizes_secrets() {
    let root = temp_dir("proj");
    let src = root.join("src");
    let isolated = root.join("isolated");
    fs::create_dir_all(&src).unwrap();
    fs::write(
        src.join("run_test.py"),
        "import os, sys\nprint('FAIL test_layout_width')\nprint('leak check:', os.environ.get('GEMINI_CHAT_KEY', 'NOT_IN_ENV'))\nprint('Authorization: Bearer secret-should-redact')\nsys.exit(1)\n",
    )
    .unwrap();

    // Even if parent environment had a secret, env_clear() strips it from the child process.
    let rep = run_bounded_project_command(
        BoundedProjectOp::ProjectTest,
        &src,
        &isolated,
        CommandBounds {
            timeout_ms: 5_000,
            max_output_bytes: 8_192,
        },
    )
    .expect("bounded test executes");

    assert_eq!(rep.exit_code, Some(1));
    assert!(!rep.timed_out);
    assert!(rep.sanitized_output.contains("FAIL test_layout_width"));
    assert!(rep.sanitized_output.contains("leak check: NOT_IN_ENV"));
    assert!(!rep.sanitized_output.contains("secret-should-redact"));
    assert!(rep.sanitized_output.contains("[REDACTED_SENSITIVE_LINE]"));

    let _ = fs::remove_dir_all(root);
}

#[test]
fn p06_04_stale_or_altered_polkit_admin_request_refused_before_host_change() {
    let clk = FakeClock::new(10_000);
    let approved_op = PrivilegedOperation::InstallReviewedPackage {
        package_name: "ripgrep".into(),
        version: "14.1.0".into(),
    };
    let digest = compute_system_grant_digest("grant-1", 1000, &approved_op, 50_000);

    // Valid call succeeds.
    let valid = ApprovedSystemGrant {
        grant_id: "grant-1".into(),
        caller_uid: 1000,
        operation: approved_op,
        approved_digest: digest.clone(),
        expires_unix_ms: 50_000,
    };
    assert!(validate_and_authorize_helper_call(&valid, 1000, &clk).is_ok());

    // Changing package name after review MUST fail closed with DigestMismatch.
    let tampered_pkg = ApprovedSystemGrant {
        operation: PrivilegedOperation::InstallReviewedPackage {
            package_name: "evil-pkg".into(),
            version: "14.1.0".into(),
        },
        ..valid.clone()
    };
    assert_eq!(
        validate_and_authorize_helper_call(&tampered_pkg, 1000, &clk),
        Err(HelperError::DigestMismatch)
    );

    // Wrong caller UID fails closed.
    assert!(matches!(
        validate_and_authorize_helper_call(&valid, 1001, &clk),
        Err(HelperError::UnauthorizedCaller { .. })
    ));

    // Expired grant fails closed.
    clk.set_unix_ms(60_000);
    assert_eq!(
        validate_and_authorize_helper_call(&valid, 1000, &clk),
        Err(HelperError::GrantExpired)
    );
}

#[test]
fn negative_unknown_dialog_refusal_monitor_dpi_transform_and_uplink_warning() {
    // Unknown or password dialog must abort typing immediately.
    let gen = Arc::new(AtomicU64::new(1));
    let fence = InputFence::default();
    let stop_ctrl = StopController::new(gen, fence.clone());
    let inspector = MockAtspiInspector::from_sequence(vec![FocusedSurface {
        app_id: "unknown".into(),
        window_title: "Authenticate".into(),
        control_role: "password text".into(),
        control_name: "".into(),
        surface_revision: 1,
        is_sensitive_or_unknown_dialog: true,
    }]);
    let mut injector = RecordingInputInjector::with_mirror(inspector.clone());
    let target = TargetWindow {
        app_id: "unknown".into(),
        window_title: "Authenticate".into(),
    };
    let out = assist_type_chunks(
        &target,
        &["secret"],
        1,
        &inspector,
        &mut injector,
        &stop_ctrl,
        &fence,
    )
    .unwrap();
    assert!(matches!(
        out,
        AssistOutcome::AbortedSensitiveOrUnknownDialog {
            chunks_typed: 0,
            ..
        }
    ));

    // Monitor DPI scaling & coordinate bounds check.
    let mon = MonitorGeometry {
        logical_x: 1920,
        logical_y: 0,
        logical_width: 1920,
        logical_height: 1080,
        scale_factor: 1.5,
    };
    assert_eq!(mon.logical_to_physical(2020, 100), Some((2070, 150)));
    assert_eq!(mon.logical_to_physical(100, 100), None);

    // Network disconnect warning on active uplink.
    let net = NetworkBluetoothStatus {
        active_uplink_device: Some("wlan0".into()),
        active_uplink_type: Some("wifi".into()),
        wifi_connected: true,
        bluetooth_powered: true,
        raw_summary: String::new(),
    };
    assert!(check_network_change_consequence(&net, "wlan0").is_some());
    assert!(check_network_change_consequence(&net, "eth9").is_none());

    // Live desktop entry lookup handles missing safely without panicking or web fallback.
    assert!(resolve_desktop_entry("../bad.desktop").is_err());
}

#[test]
fn d05_same_title_different_revision_aborts_and_clears_inputs() {
    let fence = InputFence::default();
    fence.record_button_down(272);
    fence.record_key_down("Shift");
    let stop = StopController::new(Arc::new(AtomicU64::new(2)), fence.clone());
    let target = TargetWindow {
        app_id: "Editor".into(),
        window_title: "Untitled".into(),
    };
    let surface = |surface_revision| FocusedSurface {
        app_id: target.app_id.clone(),
        window_title: target.window_title.clone(),
        control_role: "text".into(),
        control_name: String::new(),
        surface_revision,
        is_sensitive_or_unknown_dialog: false,
    };
    let inspector = MockAtspiInspector::from_sequence(vec![surface(8), surface(9)]);
    let mut injector = RecordingInputInjector::default();
    let outcome = assist_type_chunks(
        &target,
        &["one", "two"],
        2,
        &inspector,
        &mut injector,
        &stop,
        &fence,
    )
    .unwrap();
    assert!(matches!(
        outcome,
        AssistOutcome::AbortedFocusChanged {
            chunks_typed: 1,
            held_keys_released: 2,
            ..
        }
    ));
    assert_eq!(fence.held_count(), 0);
}

#[test]
fn d05_screen_permission_and_reselection_revoke_old_source() {
    let mut p = PortalSession::new(InputFence::default());
    let mut grant = MockPortalController::default();
    let src = Some(PortalSource::Monitor { id: "test".into() });
    p.request_visual_guide(&grant, src.clone(), "manual");
    assert!(p.is_sharing());
    p.request_visual_guide(&grant, None, "manual");
    assert!(!p.is_sharing());
    grant.screencast_state = CapabilityState::Denied;
    p.request_visual_guide(&grant, src, "manual");
    assert!(!p.is_sharing());
}
