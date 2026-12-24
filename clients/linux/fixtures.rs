//! Phase 1 synthetic test fixtures, dirty-project generator, and reproducible drill.

use std::fmt::Write as _;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;

use crate::action::{
    execute_open_sample, ActionReceipt, DesktopOpener, LaunchInfo, VisibilityCheck, WindowVerifier,
};
use crate::clock::FakeClock;
use crate::diagnostics::{
    run_diagnostics, CapabilityState, DiagnosticReport, FakeProbeBackend, PortalProbeResult,
};
use crate::json;
use crate::policy::{OpenSampleRequest, OP_OPEN_SAMPLE};

/// Summary of Phase 1 synthetic fixtures loaded from disk.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LoadedFixtures {
    pub devices_simulated: bool,
    pub devices_json: String,
    pub browser_simulated: bool,
    pub browser_json: String,
}

/// Loads `devices.json` and `mock-browser-result.json`, verifying simulated flags.
pub fn load_simulated_fixtures(fixtures_dir: &Path) -> Result<LoadedFixtures, String> {
    let devices_json = fs::read_to_string(fixtures_dir.join("devices.json"))
        .map_err(|e| format!("read devices.json: {e}"))?;
    let browser_json = fs::read_to_string(fixtures_dir.join("mock-browser-result.json"))
        .map_err(|e| format!("read mock-browser-result.json: {e}"))?;

    let devices_simulated = json::extract_bool_field(&devices_json, "simulated").unwrap_or(false);
    let browser_simulated = json::extract_bool_field(&browser_json, "simulated").unwrap_or(false);
    if !devices_simulated || !browser_simulated {
        return Err("Fixtures must explicitly declare simulated=true".to_string());
    }
    Ok(LoadedFixtures {
        devices_simulated,
        devices_json,
        browser_simulated,
        browser_json,
    })
}

/// Materializes a temporary git repository with uncommitted changes inside `dest_dir`.
pub fn materialize_dirty_project(fixtures_dir: &Path, dest_dir: &Path) -> Result<PathBuf, String> {
    let src_dir = fixtures_dir.join("dirty-project");
    let baseline = fs::read_to_string(src_dir.join("app.txt"))
        .map_err(|e| format!("read dirty-project baseline: {e}"))?;
    if dest_dir.exists() {
        fs::remove_dir_all(dest_dir).map_err(|e| format!("cleanup dirty temp dir: {e}"))?;
    }
    fs::create_dir_all(dest_dir).map_err(|e| format!("create dirty temp dir: {e}"))?;
    fs::write(dest_dir.join("app.txt"), &baseline).map_err(|e| e.to_string())?;

    let init = Command::new("git")
        .args(["init", "-q"])
        .current_dir(dest_dir)
        .status()
        .map_err(|e| format!("git init failed: {e}"))?;
    if !init.success() {
        return Err("git init in dirty fixture failed".to_string());
    }

    let add = Command::new("git")
        .args(["add", "app.txt"])
        .current_dir(dest_dir)
        .status()
        .map_err(|e| format!("git add failed: {e}"))?;
    let commit = Command::new("git")
        .args([
            "-c",
            "user.name=FRIDAY Fixture",
            "-c",
            "user.email=fixture@local.invalid",
            "commit",
            "-q",
            "-m",
            "baseline",
        ])
        .current_dir(dest_dir)
        .status()
        .map_err(|e| format!("git commit failed: {e}"))?;
    if !add.success() || !commit.success() {
        return Err("git baseline commit in dirty fixture failed".to_string());
    }

    let mut dirty = baseline;
    dirty.push_str("uncommitted_note=local work in progress (must stay preserved)\n");
    fs::write(dest_dir.join("app.txt"), dirty).map_err(|e| e.to_string())?;
    Ok(dest_dir.to_path_buf())
}

/// Output of the deterministic Phase 1 reproducible drill.
#[derive(Debug, Clone)]
pub struct DrillOutcome {
    pub profile_dir: String,
    pub diagnostic: DiagnosticReport,
    pub receipt: ActionReceipt,
    pub dirty_project_has_uncommitted_changes: bool,
    pub fixtures_simulated: bool,
}

impl DrillOutcome {
    /// Formats the drill outcome as JSON.
    pub fn to_json(&self) -> String {
        let mut out = String::new();
        let _ = write!(
            out,
            "{{\"profile_dir\":{},\"dirty_project_has_uncommitted_changes\":{},\"fixtures_simulated\":{},\"diagnostic\":{},\"receipt\":{}}}",
            json::quote(&self.profile_dir),
            self.dirty_project_has_uncommitted_changes,
            self.fixtures_simulated,
            self.diagnostic.to_json(),
            self.receipt.to_json(),
        );
        out
    }
}

struct MockDrillOpener;
impl DesktopOpener for MockDrillOpener {
    fn resolve_viewer(&self) -> Result<String, crate::action::ActionError> {
        Ok("org.gnome.TextEditor.desktop".to_string())
    }
    fn launch(&self, _canonical_path: &Path) -> Result<LaunchInfo, crate::action::ActionError> {
        Ok(LaunchInfo {
            viewer: "org.gnome.TextEditor.desktop".to_string(),
        })
    }
}

struct MockUnverifiedWindowVerifier;
impl WindowVerifier for MockUnverifiedWindowVerifier {
    fn verify_visible(&self, _viewer: &str, _filename: &str) -> VisibilityCheck {
        VisibilityCheck::Unverified {
            reason: "synthetic drill mode".to_string(),
        }
    }
}

/// Runs the Phase 1 reproducible drill in a disposable profile directory:
/// fresh profile -> denied capture probe -> open sample -> receipt verification -> dirty fixture check.
pub fn run_reproducible_drill(
    fixtures_dir: &Path,
    profile_dir: &Path,
) -> Result<DrillOutcome, String> {
    fs::create_dir_all(profile_dir).map_err(|e| format!("create profile dir: {e}"))?;
    let loaded = load_simulated_fixtures(fixtures_dir)?;
    let dirty_dir = profile_dir.join("dirty-project-work");
    materialize_dirty_project(fixtures_dir, &dirty_dir)?;

    let git_status = Command::new("git")
        .args(["status", "--porcelain"])
        .current_dir(&dirty_dir)
        .output()
        .map_err(|e| format!("git status failed: {e}"))?;
    let dirty_ok = !String::from_utf8_lossy(&git_status.stdout)
        .trim()
        .is_empty();

    let clock = FakeClock::new(1_766_590_000_000);
    let mut backend = FakeProbeBackend::default();
    backend
        .store_states
        .insert("screencast".to_string(), CapabilityState::Denied);
    backend.portals.insert(
        "ScreenCast".to_string(),
        PortalProbeResult {
            state: CapabilityState::Denied,
            version: Some("v5".to_string()),
            detail: "denied in drill".to_string(),
        },
    );

    let diagnostic = run_diagnostics(&backend, &clock);
    clock.advance_ms(50);

    let req = OpenSampleRequest {
        operation: OP_OPEN_SAMPLE.to_string(),
        fixture_id: "sample.txt".to_string(),
        request_id: "drill-open-sample-1".to_string(),
        dry_run: false,
    };
    let receipt = execute_open_sample(
        &req,
        fixtures_dir,
        profile_dir,
        &MockDrillOpener,
        &MockUnverifiedWindowVerifier,
        &clock,
    )
    .map_err(|e| format!("open sample in drill failed: {e}"))?;

    Ok(DrillOutcome {
        profile_dir: profile_dir.display().to_string(),
        diagnostic,
        receipt,
        dirty_project_has_uncommitted_changes: dirty_ok,
        fixtures_simulated: loaded.devices_simulated && loaded.browser_simulated,
    })
}
