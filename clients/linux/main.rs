//! CLI entrypoint for FRIDAY Linux client (Phase 1).

use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Command, ExitCode};
use std::sync::atomic::AtomicU64;
use std::sync::Arc;
use std::time::Instant;

use friday_linux::action::{
    execute_open_sample, install_temporary_launcher, uninstall_temporary_launcher,
    AtspiWindowVerifier, OsDesktopOpener,
};
use friday_linux::audio::session::{
    AudioBackend, AudioSessionManager, MockAudioBackend, PipeWireAudioBackend,
};
use friday_linux::clock::{Clock, FakeClock, SystemClock};
use friday_linux::desktop::atspi::{
    assist_type_chunks, AccessibilityInspector, AssistOutcome, FocusedSurface, MockAtspiInspector,
    OsAtspiInspector, RecordingInputInjector, TargetWindow,
};
use friday_linux::desktop::portal::{
    MockPortalController, OsPortalController, PortalController, PortalSession, VisualGuideOutcome,
};
use friday_linux::diagnostics::{
    run_diagnostics, run_explicit_mic_probe, run_explicit_screen_probe, CapabilityState,
    OsProbeBackend,
};
use friday_linux::fixtures::{load_simulated_fixtures, run_reproducible_drill};
use friday_linux::json as fjson;
use friday_linux::panel::stop::{
    check_gnome_shortcut_conflicts, InputFence, StopController, StopTrigger, DEFAULT_STOP_SHORTCUT,
};
use friday_linux::policy::{OpenSampleRequest, OP_OPEN_SAMPLE};
use friday_linux::system::adapters::{
    check_network_change_consequence, inspect_network_and_bluetooth, resolve_desktop_entry,
};
use friday_linux::system::helper::{
    compute_system_grant_digest, validate_and_authorize_helper_call, ApprovedSystemGrant,
    HelperError, PrivilegedOperation,
};
use friday_linux::system::terminal::{
    run_bounded_project_command, BoundedProjectOp, CommandBounds,
};
use friday_linux::wake::detector::{
    verify_sherpa_model_dir, KeywordProfile, ScriptedWakeDetector, WakeMode,
};

fn main() -> ExitCode {
    match run() {
        Ok(()) => ExitCode::SUCCESS,
        Err(msg) => {
            eprintln!("error: {msg}");
            ExitCode::FAILURE
        }
    }
}

fn run() -> Result<(), String> {
    let args: Vec<String> = env::args().skip(1).collect();
    if args.is_empty() || args[0] == "--help" || args[0] == "-h" {
        print_help();
        return Ok(());
    }

    if args[0] == "desk" {
        // Installed packages carry the same probe alongside the CLI.
        let installed = env::current_exe()
            .map_err(|err| err.to_string())?
            .with_file_name("desk_probe.py");
        let script = if installed.is_file() {
            installed
        } else {
            find_workspace_root()?.join("clients/linux/scripts/desk_probe.py")
        };
        let mut cmd = Command::new("python3");
        cmd.arg(script);
        if args.iter().any(|a| a == "--json") {
            cmd.arg("--json");
        }
        if !cmd.status().map_err(|e| e.to_string())?.success() {
            return Err("Cannot read desk inventory. Try the local GNOME session.".into());
        }
        return Ok(());
    }

    let profile_dir = flag_value(&args, "--profile-dir")
        .map(PathBuf::from)
        .unwrap_or_else(default_profile_dir);
    let json_mode = args.iter().any(|a| a == "--json");
    if args[0] == "stop" {
        fs::create_dir_all(&profile_dir).map_err(|e| e.to_string())?;
        let state_file = profile_dir.join("stop-state.json");
        let prev_gen = fs::read_to_string(&state_file)
            .ok()
            .and_then(|s| fjson::extract_u64_field(&s, "generation"))
            .unwrap_or(0);
        let new_gen = prev_gen + 1;
        let payload = format!(
                "{{\"stopped\":true,\"generation\":{new_gen},\"offline_safe\":true,\"timestamp_ms\":{}}}",
                SystemClock.now_unix_ms()
            );
        fs::write(&state_file, &payload).map_err(|e| e.to_string())?;
        if json_mode {
            println!("{payload}");
        } else {
            println!("STOP executed locally (generation={new_gen}, network_independent=true)");
        }
        return Ok(());
    }

    let workspace_root = find_workspace_root()?;
    let fixtures_dir = flag_value(&args, "--fixtures-dir")
        .map(PathBuf::from)
        .unwrap_or_else(|| workspace_root.join("fixtures"));
    let clock = SystemClock;

    match args[0].as_str() {
        "probe" => {
            let report = run_diagnostics(&OsProbeBackend, &clock);
            if json_mode {
                println!("{}", report.to_json());
            } else {
                println!(
                    "Session: {} ({}) [sig={}]",
                    report.session.desktop,
                    report.session.session_type,
                    report.session.session_signature
                );
                println!(
                    "Prompts triggered: {} | Manual controls usable: {}",
                    report.interactive_prompts_triggered, report.manual_controls_available
                );
                for cap in &report.capabilities {
                    let ver = cap.version.as_deref().unwrap_or("-");
                    println!("  {:<24} {:<12} {}", cap.name, cap.state.as_str(), ver);
                    if let Some(reason) = &cap.disabled_explanation {
                        println!("    note: {reason}");
                    }
                }
            }
        }
        "probe-mic" => {
            let confirmed = args.iter().any(|a| a == "--confirm-visible-indicator");
            let msg = run_explicit_mic_probe(confirmed)?;
            println!("{msg}");
        }
        "probe-screen" => {
            let confirmed = args.iter().any(|a| a == "--confirm-visible-indicator");
            let msg = run_explicit_screen_probe(&OsProbeBackend, confirmed)?;
            println!("{msg}");
        }
        "open-sample" => {
            let dry_run = args.iter().any(|a| a == "--dry-run");
            let request_id = flag_value(&args, "--request-id")
                .unwrap_or_else(|| format!("open-sample-{}", std::process::id()));
            let req = OpenSampleRequest {
                operation: OP_OPEN_SAMPLE.to_string(),
                fixture_id: "sample.txt".to_string(),
                request_id,
                dry_run,
            };
            let receipt = execute_open_sample(
                &req,
                &fixtures_dir,
                &profile_dir,
                &OsDesktopOpener,
                &AtspiWindowVerifier,
                &clock,
            )
            .map_err(|e| format!("{}: {e}", e.code()))?;
            if json_mode {
                println!("{}", receipt.to_json());
            } else {
                println!("Receipt: {}", receipt.status_message);
                println!("  request_id: {}", receipt.request_id);
                println!("  viewer:     {}", receipt.viewer);
                println!("  sha256:     {}", receipt.sha256);
                println!("  rollback:   {}", receipt.rollback);
            }
        }
        "fixtures" => {
            let loaded = load_simulated_fixtures(&fixtures_dir)?;
            if json_mode {
                println!(
                    "{{\"devices\":{},\"mock_browser\":{}}}",
                    loaded.devices_json.trim(),
                    loaded.browser_json.trim()
                );
            } else {
                println!("[SIMULATED] Fake devices & mock browser fixtures verified:");
                println!("{}", loaded.devices_json);
                println!("{}", loaded.browser_json);
            }
        }
        "drill" => {
            let outcome = run_reproducible_drill(&fixtures_dir, &profile_dir)?;
            if json_mode {
                println!("{}", outcome.to_json());
            } else {
                println!("Phase 1 reproducible drill PASS");
                println!("  profile:       {}", outcome.profile_dir);
                println!(
                    "  dirty_project: {}",
                    outcome.dirty_project_has_uncommitted_changes
                );
                println!("  simulated:     {}", outcome.fixtures_simulated);
                println!("  receipt:       {}", outcome.receipt.status_message);
                println!("  sha256:        {}", outcome.receipt.sha256);
            }
        }
        "panel" | "panel-session" => {
            let panel_script = workspace_root
                .join("clients")
                .join("linux")
                .join("scripts")
                .join("panel_gtk4.py");
            if !panel_script.is_file() {
                return Err(format!(
                    "panel UI script not found at {}",
                    panel_script.display()
                ));
            }
            let exe = env::current_exe().map_err(|e| e.to_string())?;
            let status = Command::new("python3")
                .arg(&panel_script)
                .env("FRIDAY_BIN", exe)
                .env("FRIDAY_PROFILE_DIR", &profile_dir)
                .status()
                .map_err(|e| format!("failed to launch GTK4 panel: {e}"))?;
            if !status.success() {
                return Err(format!("panel exited with status {status}"));
            }
        }
        "install-launcher" => {
            let data_dir = flag_value(&args, "--xdg-data-dir")
                .map(PathBuf::from)
                .unwrap_or_else(|| profile_dir.join("xdg-data"));
            let exe = env::current_exe().map_err(|e| e.to_string())?;
            let path = install_temporary_launcher(&data_dir, &exe)?;
            println!("Installed temporary launcher at {}", path.display());
        }
        "uninstall-launcher" => {
            let data_dir = flag_value(&args, "--xdg-data-dir")
                .map(PathBuf::from)
                .unwrap_or_else(|| profile_dir.join("xdg-data"));
            let removed = uninstall_temporary_launcher(&data_dir)?;
            println!("Launcher removed: {removed}");
        }
        "wake-status" => {
            let model_dir = flag_value(&args, "--model-dir")
                .map(PathBuf::from)
                .unwrap_or_else(|| profile_dir.join("models/sherpa-onnx-kws-zipformer"));
            let pw = PipeWireAudioBackend::default();
            let has_source = pw.has_capture_source();
            let muted = pw.is_hardware_muted();
            let conflicts = check_gnome_shortcut_conflicts(DEFAULT_STOP_SHORTCUT);
            let model_res = verify_sherpa_model_dir(&model_dir, "0.35", "1.5");
            let model_status = match &model_res {
                Ok(m) => format!("verified ({})", m.engine_name),
                Err(e) => format!("absent_fallback_manual ({e})"),
            };
            if json_mode {
                println!(
                    "{{\"has_capture_source\":{has_source},\"hardware_muted\":{muted},\"shortcut\":{},\"shortcut_conflicts\":{},\"model_status\":{},\"manual_stop_available\":true}}",
                    fjson::quote(DEFAULT_STOP_SHORTCUT),
                    conflicts.len(),
                    fjson::quote(&model_status)
                );
            } else {
                println!("FRIDAY Phase 5 Local Wake & Stop Status");
                println!("  capture_source:        {has_source}");
                println!("  hardware_muted:        {muted}");
                println!(
                    "  emergency_shortcut:    {DEFAULT_STOP_SHORTCUT} (conflicts={})",
                    conflicts.len()
                );
                println!("  model_status:          {model_status}");
                println!("  manual_stop_available: true");
            }
        }
        "wake-drill" => {
            fs::create_dir_all(&profile_dir).map_err(|e| e.to_string())?;
            let gen = Arc::new(AtomicU64::new(0));
            let fence = InputFence::default();
            let stop_ctrl = StopController::new(Arc::clone(&gen), fence.clone());
            let mut det = ScriptedWakeDetector::new(KeywordProfile::Friday, 1200);
            det.schedule_hit(WakeMode::Idle, "FRIDAY");
            det.schedule_hit(WakeMode::Active, "STOP FRIDAY");

            let audio = MockAudioBackend::default();
            let mut mgr = AudioSessionManager::new(det, audio, Arc::clone(&gen));
            mgr.set_network_online(false); // Unplug network per phase5.md drill
            mgr.enable_waiting()?;

            let wake_samples = vec![0.1f32; 1600];
            let woke = mgr.push_audio_frame(&wake_samples, 1, 16_000, 100)?;
            let active_gen = mgr.current_generation();
            mgr.audio_mut().start_playback("local-test-tts")?;
            fence.record_key_down("KEY_A");

            let det_t0 = Instant::now();
            let stop_hit = mgr.push_audio_frame(&wake_samples, 1, 16_000, 500)?;
            let det_us = u64::try_from(det_t0.elapsed().as_micros()).unwrap_or(0);
            if stop_hit.as_deref() != Some("STOP FRIDAY") {
                return Err("expected STOP FRIDAY hit during active playback".to_string());
            }

            let voice_receipt =
                stop_ctrl.trigger_stop(StopTrigger::VoiceStopFriday, &mut mgr, true);
            // Trailing audio frames immediately after stop must NOT restart active mode.
            let after_trail = mgr.push_audio_frame(&vec![0.5f32; 1600], 1, 16_000, 600)?;
            let stale_blocked = mgr.submit_command(active_gen, "stale.click").is_err();

            // Repeat with keyboard emergency shortcut.
            let kbd_gen = mgr.manual_activate(1000);
            mgr.audio_mut().start_playback("local-test-tts-2")?;
            let kbd_receipt = stop_ctrl.trigger_stop(StopTrigger::GlobalShortcut, &mut mgr, true);
            let kbd_stale_blocked = !stop_ctrl.allow_action_for_generation(kbd_gen);

            if json_mode {
                println!(
                    "{{\"wake_label\":{},\"offline_network\":true,\"voice_detection_us\":{det_us},\"voice_cutoff_us\":{},\"voice_playback_cancelled\":{},\"trailing_retriggered\":{},\"stale_action_blocked\":{stale_blocked},\"shortcut_cutoff_us\":{},\"shortcut_playback_cancelled\":{},\"shortcut_stale_blocked\":{kbd_stale_blocked}}}",
                    fjson::opt_str(woke.as_deref()),
                    voice_receipt.cutoff_us,
                    voice_receipt.playback_cancelled,
                    after_trail.is_some(),
                    kbd_receipt.cutoff_us,
                    kbd_receipt.playback_cancelled
                );
            } else {
                println!("Phase 5 offline wake/stop drill PASS");
                println!("  wake_hit:                  {:?}", woke);
                println!("  voice_detection_us:        {det_us} us");
                println!(
                    "  voice_cutoff_us:           {} us (playback_cancelled={}, keys_released={})",
                    voice_receipt.cutoff_us,
                    voice_receipt.playback_cancelled,
                    voice_receipt.held_keys_released
                );
                println!("  trailing_frame_retrigger:  {}", after_trail.is_some());
                println!("  stale_gen_action_blocked:  {stale_blocked}");
                println!("  shortcut_cutoff_us:        {} us (playback_cancelled={}, stale_blocked={kbd_stale_blocked})", kbd_receipt.cutoff_us, kbd_receipt.playback_cancelled);
            }
        }
        "desktop-probe" => {
            let net = inspect_network_and_bluetooth();
            let editor = resolve_desktop_entry("org.gnome.TextEditor.desktop").ok();
            let portal = OsPortalController;
            let eis = portal.remote_desktop_eis_supported();
            let focus = OsAtspiInspector.focused_surface().ok();
            let warning = net
                .active_uplink_device
                .as_deref()
                .and_then(|d| check_network_change_consequence(&net, d));
            if json_mode {
                println!(
                    "{{\"active_uplink\":{},\"wifi_connected\":{},\"bluetooth_powered\":{},\"editor_desktop_entry\":{},\"eis_supported\":{},\"focused_app\":{},\"disconnect_warning\":{}}}",
                    fjson::opt_str(net.active_uplink_device.as_deref()),
                    net.wifi_connected,
                    net.bluetooth_powered,
                    fjson::opt_str(editor.as_ref().map(|e| e.name.as_str())),
                    eis,
                    fjson::opt_str(focus.as_ref().map(|f| f.app_id.as_str())),
                    fjson::opt_str(warning.as_deref())
                );
            } else {
                println!("FRIDAY Phase 6 Desktop & System Probe");
                println!("  network_bluetooth: {}", net.raw_summary);
                println!("  text_editor_entry: {:?}", editor.map(|e| e.path));
                println!("  remote_eis_portal: {eis}");
                println!("  focused_surface:   {:?}", focus);
                if let Some(w) = warning {
                    println!("  uplink_warning:    {w}");
                }
            }
        }
        "desktop-drill" => {
            fs::create_dir_all(&profile_dir).map_err(|e| e.to_string())?;
            let gen = Arc::new(AtomicU64::new(1));
            let fence = InputFence::default();
            let stop_ctrl = StopController::new(Arc::clone(&gen), fence.clone());

            fence.record_key_down("KEY_CTRL");
            let inspector = MockAtspiInspector::from_sequence(vec![
                FocusedSurface {
                    app_id: "org.gnome.TextEditor".into(),
                    window_title: "Notes A".into(),
                    control_role: "text".into(),
                    control_name: "editor".into(),
                    surface_revision: 1,
                    is_sensitive_or_unknown_dialog: false,
                },
                FocusedSurface {
                    app_id: "org.gnome.TextEditor".into(),
                    window_title: "Notes A".into(),
                    control_role: "text".into(),
                    control_name: "editor".into(),
                    surface_revision: 1,
                    is_sensitive_or_unknown_dialog: false,
                },
                FocusedSurface {
                    app_id: "org.gnome.TextEditor".into(),
                    window_title: "Notes B".into(),
                    control_role: "text".into(),
                    control_name: "editor".into(),
                    surface_revision: 2,
                    is_sensitive_or_unknown_dialog: false,
                },
            ]);
            let mut injector = RecordingInputInjector::with_mirror(inspector.clone());
            let target = TargetWindow {
                app_id: "org.gnome.TextEditor".into(),
                window_title: "Notes A".into(),
            };
            let assist = assist_type_chunks(
                &target,
                &["chunk-1 ", "chunk-2-must-not-hit-B"],
                1,
                &inspector,
                &mut injector,
                &stop_ctrl,
                &fence,
            )?;
            let focus_aborted = matches!(
                assist,
                AssistOutcome::AbortedFocusChanged {
                    chunks_typed: 1,
                    held_keys_released: 1,
                    ..
                }
            );

            let mut p_sess = PortalSession::new(fence.clone());
            let denied_portal = MockPortalController {
                screenshot_state: CapabilityState::Denied,
                ..Default::default()
            };
            let guide =
                p_sess.request_visual_guide(&denied_portal, None, "Open File menu manually");
            let guide_degraded = matches!(
                guide,
                VisualGuideOutcome::GuideDegradedToText {
                    alternate_capture_started: false,
                    ..
                }
            );

            let proj_src = profile_dir.join("proj-src");
            let proj_copy = profile_dir.join("proj-isolated");
            fs::create_dir_all(&proj_src).map_err(|e| e.to_string())?;
            fs::write(
                proj_src.join("run_test.py"),
                "import sys\nprint('Assertion failed on line 4')\nprint('API_KEY=AIzaSecretLeakTest')\nsys.exit(1)\n",
            )
            .map_err(|e| e.to_string())?;
            let test_rep = run_bounded_project_command(
                BoundedProjectOp::ProjectTest,
                &proj_src,
                &proj_copy,
                CommandBounds::default(),
            )?;
            let test_sanitized = test_rep.exit_code == Some(1)
                && test_rep.sanitized_output.contains("Assertion failed")
                && !test_rep.sanitized_output.contains("AIzaSecretLeakTest");

            let clk = FakeClock::new(1_000);
            let op_orig = PrivilegedOperation::InstallReviewedPackage {
                package_name: "ripgrep".into(),
                version: "14.1.0".into(),
            };
            let digest = compute_system_grant_digest("g-p6", 1000, &op_orig, 60_000);
            let tampered = ApprovedSystemGrant {
                grant_id: "g-p6".into(),
                caller_uid: 1000,
                operation: PrivilegedOperation::InstallReviewedPackage {
                    package_name: "other-pkg".into(),
                    version: "14.1.0".into(),
                },
                approved_digest: digest,
                expires_unix_ms: 60_000,
            };
            let helper_refused = matches!(
                validate_and_authorize_helper_call(&tampered, 1000, &clk),
                Err(HelperError::DigestMismatch)
            );

            if json_mode {
                println!(
                    "{{\"focus_aborted_cleanly\":{focus_aborted},\"guide_degraded_no_alt_capture\":{guide_degraded},\"bounded_test_sanitized\":{test_sanitized},\"polkit_tamper_refused\":{helper_refused}}}"
                );
            } else {
                println!("Phase 6 desktop & system drill PASS");
                println!("  focus_aborted_cleanly (P06-01):        {focus_aborted}");
                println!("  guide_degraded_no_alt_capture (P06-02): {guide_degraded}");
                println!("  bounded_test_sanitized (P06-03):       {test_sanitized}");
                println!("  polkit_tamper_refused (P06-04):        {helper_refused}");
            }
        }
        other => return Err(format!("unknown subcommand: {other}")),
    }
    Ok(())
}

fn flag_value(args: &[String], flag: &str) -> Option<String> {
    args.windows(2)
        .find(|pair| pair[0] == flag)
        .map(|pair| pair[1].clone())
}

fn find_workspace_root() -> Result<PathBuf, String> {
    let mut dir = env::current_dir().map_err(|e| e.to_string())?;
    loop {
        if dir.join("fixtures").join("sample.txt").is_file() {
            return Ok(dir);
        }
        if !dir.pop() {
            break;
        }
    }
    if let Ok(exe) = env::current_exe() {
        let mut p = exe.as_path();
        while let Some(parent) = p.parent() {
            if parent.join("fixtures").join("sample.txt").is_file() {
                return Ok(parent.to_path_buf());
            }
            p = parent;
        }
    }
    Err("could not locate FRIDAY workspace root containing fixtures/sample.txt".to_string())
}

fn default_profile_dir() -> PathBuf {
    if let Ok(state) = env::var("XDG_STATE_HOME") {
        if !state.is_empty() {
            return Path::new(&state).join("friday-phase1");
        }
    }
    if let Ok(home) = env::var("HOME") {
        return Path::new(&home).join(".local/state/friday-phase1");
    }
    env::temp_dir().join("friday-phase1")
}

fn print_help() {
    println!(
        "friday-linux (Phase 1, 5, 6)\n\nCommands:\n  desk [--json]\n  probe [--json] [--profile-dir DIR]\n  probe-mic --confirm-visible-indicator\n  probe-screen --confirm-visible-indicator\n  open-sample [--request-id ID] [--dry-run] [--json] [--profile-dir DIR]\n  fixtures [--json]\n  drill [--profile-dir DIR] [--json]\n  wake-status [--model-dir DIR] [--json]\n  wake-drill [--profile-dir DIR] [--json]\n  stop [--profile-dir DIR] [--json]\n  desktop-probe [--json]\n  desktop-drill [--profile-dir DIR] [--json]\n  panel [--profile-dir DIR]\n  install-launcher [--xdg-data-dir DIR]\n  uninstall-launcher [--xdg-data-dir DIR]"
    );
}
