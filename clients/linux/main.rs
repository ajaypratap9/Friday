//! CLI entrypoint for FRIDAY Linux client (Phase 1).

use std::env;
use std::path::{Path, PathBuf};
use std::process::{Command, ExitCode};

use friday_linux::action::{
    execute_open_sample, install_temporary_launcher, uninstall_temporary_launcher,
    AtspiWindowVerifier, OsDesktopOpener,
};
use friday_linux::clock::SystemClock;
use friday_linux::diagnostics::{
    run_diagnostics, run_explicit_mic_probe, run_explicit_screen_probe, OsProbeBackend,
};
use friday_linux::fixtures::{load_simulated_fixtures, run_reproducible_drill};
use friday_linux::policy::{OpenSampleRequest, OP_OPEN_SAMPLE};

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

    let workspace_root = find_workspace_root()?;
    let fixtures_dir = flag_value(&args, "--fixtures-dir")
        .map(PathBuf::from)
        .unwrap_or_else(|| workspace_root.join("fixtures"));
    let profile_dir = flag_value(&args, "--profile-dir")
        .map(PathBuf::from)
        .unwrap_or_else(default_profile_dir);
    let json_mode = args.iter().any(|a| a == "--json");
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
        "panel" => {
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
        "friday-linux (Phase 1)\n\nCommands:\n  probe [--json] [--profile-dir DIR]\n  probe-mic --confirm-visible-indicator\n  probe-screen --confirm-visible-indicator\n  open-sample [--request-id ID] [--dry-run] [--json] [--profile-dir DIR]\n  fixtures [--json]\n  drill [--profile-dir DIR] [--json]\n  panel [--profile-dir DIR]\n  install-launcher [--xdg-data-dir DIR]\n  uninstall-launcher [--xdg-data-dir DIR]"
    );
}
