//! Phase 1 acceptance, negative, and rollback tests (P01-01 through P01-04).

use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::{SystemTime, UNIX_EPOCH};

use friday_linux::action::{
    execute_open_sample, install_temporary_launcher, uninstall_temporary_launcher, ActionError,
    DesktopOpener, LaunchInfo, VerificationKind, VisibilityCheck, WindowVerifier,
};
use friday_linux::clock::FakeClock;
use friday_linux::diagnostics::{
    run_diagnostics, run_explicit_mic_probe, run_explicit_screen_probe, AudioInspection,
    CapabilityState, FakeProbeBackend, PortalProbeResult,
};
use friday_linux::fixtures::run_reproducible_drill;
use friday_linux::policy::{OpenSampleRequest, OP_OPEN_SAMPLE};
use friday_linux::sha256::file_sha256_hex;

fn workspace_fixtures_dir() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .and_then(|p| p.parent())
        .expect("workspace root")
        .join("fixtures")
}

fn new_temp_dir(name: &str) -> PathBuf {
    let nanos = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(0);
    let dir = std::env::temp_dir().join(format!("friday-p1-test-{name}-{nanos}"));
    fs::create_dir_all(&dir).expect("create temp dir");
    dir
}

#[derive(Clone)]
struct CountingOpener {
    launches: Arc<AtomicUsize>,
}

impl DesktopOpener for CountingOpener {
    fn resolve_viewer(&self) -> Result<String, ActionError> {
        Ok("org.gnome.TextEditor.desktop".to_string())
    }
    fn launch(&self, _canonical_path: &Path) -> Result<LaunchInfo, ActionError> {
        self.launches.fetch_add(1, Ordering::SeqCst);
        Ok(LaunchInfo {
            viewer: "org.gnome.TextEditor.desktop".to_string(),
        })
    }
}

struct StubVerifier {
    visible: bool,
}

impl WindowVerifier for StubVerifier {
    fn verify_visible(&self, _viewer: &str, filename: &str) -> VisibilityCheck {
        if self.visible {
            VisibilityCheck::Visible {
                detail: format!("TextEditor:{filename}"),
            }
        } else {
            VisibilityCheck::Unverified {
                reason: "Wayland window hidden from probe".to_string(),
            }
        }
    }
}

#[test]
fn p01_01_open_sample_once_produces_matching_receipt_and_is_idempotent() {
    let fixtures = workspace_fixtures_dir();
    let profile = new_temp_dir("p01-01");
    let clock = FakeClock::new(1_766_590_100_000);
    let launches = Arc::new(AtomicUsize::new(0));
    let opener = CountingOpener {
        launches: Arc::clone(&launches),
    };
    let expected_sha = file_sha256_hex(&fixtures.join("sample.txt")).expect("sha256");

    let req = OpenSampleRequest {
        operation: OP_OPEN_SAMPLE.to_string(),
        fixture_id: "sample.txt".to_string(),
        request_id: "click-once-001".to_string(),
        dry_run: false,
    };

    let r1 = execute_open_sample(
        &req,
        &fixtures,
        &profile,
        &opener,
        &StubVerifier { visible: false },
        &clock,
    )
    .expect("first open");
    assert_eq!(launches.load(Ordering::SeqCst), 1);
    assert_eq!(r1.sha256, expected_sha);
    assert_eq!(r1.verification, VerificationKind::LaunchedDisplayUnverified);
    assert!(r1.status_message.contains("Launched, display unverified"));
    assert!(!r1.deduplicated);

    // Repeating the same request_id must return the persisted receipt without relaunching.
    let r2 = execute_open_sample(
        &req,
        &fixtures,
        &profile,
        &opener,
        &StubVerifier { visible: true },
        &clock,
    )
    .expect("idempotent replay");
    assert_eq!(launches.load(Ordering::SeqCst), 1);
    assert!(r2.deduplicated);
    assert_eq!(r2.sha256, expected_sha);

    let _ = fs::remove_dir_all(profile);
}

#[test]
fn p01_02_denied_portal_reports_denied_without_repeated_prompts() {
    let clock = FakeClock::new(1_766_590_200_000);
    let mut backend = FakeProbeBackend::default();
    backend
        .store_states
        .insert("screencast".to_string(), CapabilityState::Denied);
    backend.portals.insert(
        "ScreenCast".to_string(),
        PortalProbeResult {
            state: CapabilityState::Denied,
            version: Some("v5".to_string()),
            detail: "denied by user".to_string(),
        },
    );

    let first = run_diagnostics(&backend, &clock);
    clock.advance_ms(5_000);
    let second = run_diagnostics(&backend, &clock);

    for report in [&first, &second] {
        assert_eq!(report.interactive_prompts_triggered, 0);
        let sc = report
            .find("portal_screencast")
            .expect("portal_screencast present");
        assert_eq!(sc.state, CapabilityState::Denied);
        assert!(sc
            .disabled_explanation
            .as_deref()
            .unwrap_or("")
            .contains("without triggering repeated portal prompts"));
    }

    let explicit_msg = run_explicit_screen_probe(&backend, true).expect("explicit check");
    assert!(explicit_msg.contains("denied in PermissionStore; no prompt issued"));
}

#[test]
fn p01_03_missing_or_denied_microphone_keeps_manual_controls_usable() {
    let fixtures = workspace_fixtures_dir();
    let profile = new_temp_dir("p01-03");
    let clock = FakeClock::new(1_766_590_300_000);
    let backend = FakeProbeBackend {
        audio: AudioInspection {
            state: CapabilityState::Unavailable,
            version: None,
            source_count: 0,
            default_source_muted: false,
            summary: "No PipeWire microphone source found".to_string(),
        },
        ..Default::default()
    };

    let report = run_diagnostics(&backend, &clock);
    let mic = report.find("microphone").expect("microphone entry");
    assert_eq!(mic.state, CapabilityState::Unavailable);
    assert!(mic
        .disabled_explanation
        .as_deref()
        .unwrap_or("")
        .contains("manual button and text activation remain usable"));
    assert!(report.manual_controls_available);

    let opener = CountingOpener {
        launches: Arc::new(AtomicUsize::new(0)),
    };
    let req = OpenSampleRequest {
        operation: OP_OPEN_SAMPLE.to_string(),
        fixture_id: "sample.txt".to_string(),
        request_id: "manual-fallback-001".to_string(),
        dry_run: false,
    };
    let receipt = execute_open_sample(
        &req,
        &fixtures,
        &profile,
        &opener,
        &StubVerifier { visible: true },
        &clock,
    )
    .expect("manual open sample remains usable");
    assert_eq!(receipt.verification, VerificationKind::VerifiedVisible);

    let _ = fs::remove_dir_all(profile);
}

#[test]
fn p01_04_different_desktop_session_rediscovers_without_cached_grants() {
    let clock = FakeClock::new(1_766_590_400_000);

    let mut session_a = FakeProbeBackend {
        desktop: "GNOME".to_string(),
        session_type: "wayland".to_string(),
        bus_tag: "bus-a".to_string(),
        ..Default::default()
    };
    session_a
        .store_states
        .insert("screencast".to_string(), CapabilityState::Denied);

    let report_a = run_diagnostics(&session_a, &clock);
    assert_eq!(
        report_a.find("portal_screencast").unwrap().state,
        CapabilityState::Denied
    );

    // Second session switches environment and has no cached denial carried over.
    let session_b = FakeProbeBackend {
        desktop: "KDE".to_string(),
        session_type: "x11".to_string(),
        wayland_display: None,
        bus_tag: "bus-b".to_string(),
        ..Default::default()
    };

    clock.advance_ms(1_000);
    let report_b = run_diagnostics(&session_b, &clock);

    assert!(report_b.rediscovered_from_scratch);
    assert_ne!(
        report_a.session.session_signature,
        report_b.session.session_signature
    );
    assert_eq!(
        report_b.find("portal_screencast").unwrap().state,
        CapabilityState::Supported
    );
}

#[test]
fn negative_explicit_hardware_probes_require_visible_indicator_opt_in() {
    assert!(run_explicit_mic_probe(false).is_err());
    assert!(run_explicit_screen_probe(&FakeProbeBackend::default(), false).is_err());
}

#[test]
fn negative_corrupt_or_missing_fixture_fails_closed() {
    let bad_dir = new_temp_dir("missing-fixture");
    let profile = new_temp_dir("missing-profile");
    let clock = FakeClock::new(100);
    let opener = CountingOpener {
        launches: Arc::new(AtomicUsize::new(0)),
    };
    let req = OpenSampleRequest {
        operation: OP_OPEN_SAMPLE.to_string(),
        fixture_id: "sample.txt".to_string(),
        request_id: "neg-1".to_string(),
        dry_run: false,
    };
    let err = execute_open_sample(
        &req,
        &bad_dir,
        &profile,
        &opener,
        &StubVerifier { visible: false },
        &clock,
    )
    .unwrap_err();
    assert_eq!(err.code(), "FIXTURE_MISSING_OR_CORRUPT");

    let _ = fs::remove_dir_all(bad_dir);
    let _ = fs::remove_dir_all(profile);
}

#[test]
fn reproducible_drill_and_launcher_rollback_pass_in_isolation() {
    let fixtures = workspace_fixtures_dir();
    let profile = new_temp_dir("drill");
    let outcome = run_reproducible_drill(&fixtures, &profile).expect("drill should pass");
    assert!(outcome.dirty_project_has_uncommitted_changes);
    assert!(outcome.fixtures_simulated);
    assert_eq!(
        outcome.diagnostic.find("portal_screencast").unwrap().state,
        CapabilityState::Denied
    );
    assert_eq!(outcome.diagnostic.interactive_prompts_triggered, 0);

    // Launcher install & rollback inside disposable XDG data directory.
    let xdg_data = profile.join("xdg-data");
    let launcher = install_temporary_launcher(&xdg_data, Path::new("/usr/bin/true"))
        .expect("install launcher");
    assert!(launcher.is_file());
    assert!(uninstall_temporary_launcher(&xdg_data).expect("uninstall launcher"));
    assert!(!launcher.exists());

    let _ = fs::remove_dir_all(profile);
}
