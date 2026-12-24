//! Execution, verification, and receipt persistence for `workspace.open_sample`.

use std::env;
use std::fmt;
use std::fmt::Write as _;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;

use crate::clock::Clock;
use crate::json;
use crate::policy::{validate_open_sample_request, OpenSampleRequest, PolicyError, OP_OPEN_SAMPLE};

/// Verification certainty after launching the viewer.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum VerificationKind {
    VerifiedVisible,
    LaunchedDisplayUnverified,
    DryRunVerified,
}

impl VerificationKind {
    /// Returns the contract wire string.
    pub fn as_str(&self) -> &'static str {
        match self {
            Self::VerifiedVisible => "verified_visible",
            Self::LaunchedDisplayUnverified => "launched_display_unverified",
            Self::DryRunVerified => "dry_run_verified",
        }
    }

    /// Returns the human-readable status message required by Phase 1.
    pub fn message(&self) -> &'static str {
        match self {
            Self::VerifiedVisible => "Launched and visible window confirmed",
            Self::LaunchedDisplayUnverified => "Launched, display unverified",
            Self::DryRunVerified => "Dry-run policy and fixture verified (no window opened)",
        }
    }
}

/// Metadata returned when launching a desktop viewer.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LaunchInfo {
    pub viewer: String,
}

/// Result returned by [`WindowVerifier`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum VisibilityCheck {
    Visible { detail: String },
    Unverified { reason: String },
}

/// Structured receipt persisted after executing `workspace.open_sample`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ActionReceipt {
    pub request_id: String,
    pub operation: String,
    pub fixture_path: String,
    pub sha256: String,
    pub viewer: String,
    pub verification: VerificationKind,
    pub status_message: String,
    pub timestamp_ms: u64,
    pub deduplicated: bool,
    pub rollback: String,
}

impl ActionReceipt {
    /// Serializes the receipt as JSON.
    pub fn to_json(&self) -> String {
        let mut out = String::new();
        let _ = write!(
            out,
            "{{\"request_id\":{},\"operation\":{},\"fixture_path\":{},\"sha256\":{},\"viewer\":{},\"verification\":{},\"status_message\":{},\"timestamp_ms\":{},\"deduplicated\":{},\"rollback\":{}}}",
            json::quote(&self.request_id),
            json::quote(&self.operation),
            json::quote(&self.fixture_path),
            json::quote(&self.sha256),
            json::quote(&self.viewer),
            json::quote(self.verification.as_str()),
            json::quote(&self.status_message),
            self.timestamp_ms,
            self.deduplicated,
            json::quote(&self.rollback),
        );
        out
    }
}

/// Typed errors for `workspace.open_sample`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ActionError {
    Policy(PolicyError),
    NoSessionBus,
    NoDefaultViewer(String),
    LaunchFailed(String),
    PersistenceFailed(String),
}

impl ActionError {
    /// Returns a stable error code.
    pub fn code(&self) -> &'static str {
        match self {
            Self::Policy(p) => p.code(),
            Self::NoSessionBus => "NO_SESSION_BUS",
            Self::NoDefaultViewer(_) => "NO_DEFAULT_VIEWER",
            Self::LaunchFailed(_) => "LAUNCH_FAILED",
            Self::PersistenceFailed(_) => "PERSISTENCE_FAILED",
        }
    }
}

impl fmt::Display for ActionError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Policy(e) => write!(f, "{e}"),
            Self::NoSessionBus => write!(f, "graphical session bus unavailable"),
            Self::NoDefaultViewer(msg) => write!(f, "default viewer resolution failed: {msg}"),
            Self::LaunchFailed(msg) => write!(f, "failed to launch viewer: {msg}"),
            Self::PersistenceFailed(msg) => write!(f, "receipt persistence failed: {msg}"),
        }
    }
}

/// Adapter trait for launching a file in the desktop viewer.
pub trait DesktopOpener {
    /// Resolves the configured default viewer name without launching.
    fn resolve_viewer(&self) -> Result<String, ActionError>;
    /// Launches `canonical_path` in the desktop default viewer.
    fn launch(&self, canonical_path: &Path) -> Result<LaunchInfo, ActionError>;
}

/// Adapter trait for verifying whether the launched file appears visibly on screen.
pub trait WindowVerifier {
    /// Attempts non-intrusive inspection of visible desktop windows/apps.
    fn verify_visible(&self, viewer: &str, filename: &str) -> VisibilityCheck;
}

/// Real Linux opener using `xdg-mime` and `gio open` / `xdg-open`.
#[derive(Debug, Default)]
pub struct OsDesktopOpener;

impl DesktopOpener for OsDesktopOpener {
    fn resolve_viewer(&self) -> Result<String, ActionError> {
        let out = Command::new("xdg-mime")
            .args(["query", "default", "text/plain"])
            .output()
            .map_err(|e| ActionError::NoDefaultViewer(format!("xdg-mime failed: {e}")))?;
        let viewer = String::from_utf8_lossy(&out.stdout).trim().to_string();
        if !out.status.success() || viewer.is_empty() {
            return Err(ActionError::NoDefaultViewer(
                "no default text/plain desktop handler configured".to_string(),
            ));
        }
        Ok(viewer)
    }

    fn launch(&self, canonical_path: &Path) -> Result<LaunchInfo, ActionError> {
        let has_display = env::var("WAYLAND_DISPLAY").is_ok() || env::var("DISPLAY").is_ok();
        let has_bus = env::var("DBUS_SESSION_BUS_ADDRESS").is_ok();
        if !has_display && !has_bus {
            return Err(ActionError::NoSessionBus);
        }

        let viewer = self.resolve_viewer()?;
        let status = Command::new("gio")
            .arg("open")
            .arg(canonical_path)
            .status()
            .or_else(|_| Command::new("xdg-open").arg(canonical_path).status())
            .map_err(|e| ActionError::LaunchFailed(format!("spawn failed: {e}")))?;

        if !status.success() {
            return Err(ActionError::LaunchFailed(format!(
                "opener exited with status {status}"
            )));
        }
        Ok(LaunchInfo { viewer })
    }
}

/// Real Wayland/GNOME AT-SPI window verifier (degrades honestly if hidden/unavailable).
#[derive(Debug, Default)]
pub struct AtspiWindowVerifier;

impl WindowVerifier for AtspiWindowVerifier {
    fn verify_visible(&self, viewer: &str, filename: &str) -> VisibilityCheck {
        let script = r#"
import sys, time
try:
    import gi
    gi.require_version('Atspi', '2.0')
    from gi.repository import Atspi
    viewer_hint = sys.argv[1].lower()
    fname = sys.argv[2].lower()
    for _ in range(10):
        d = Atspi.get_desktop(0)
        for i in range(d.get_child_count()):
            app = d.get_child_at_index(i)
            if not app:
                continue
            aname = (app.get_name() or '').lower()
            if 'texteditor' in aname or viewer_hint.split('.')[0] in aname or 'text editor' in aname:
                for j in range(app.get_child_count()):
                    win = app.get_child_at_index(j)
                    wname = (win.get_name() or '').lower() if win else ''
                    if fname in wname:
                        print(f'VISIBLE:{app.get_name()}:{win.get_name()}')
                        sys.exit(0)
        time.sleep(0.15)
    print('UNVERIFIED:matching window not exposed on AT-SPI within 1.5s')
except Exception as exc:
    print(f'UNVERIFIED:{exc}')
"#;
        let Ok(out) = Command::new("python3")
            .args(["-c", script, viewer, filename])
            .output()
        else {
            return VisibilityCheck::Unverified {
                reason: "AT-SPI helper unavailable".to_string(),
            };
        };
        let text = String::from_utf8_lossy(&out.stdout).trim().to_string();
        if let Some(detail) = text.strip_prefix("VISIBLE:") {
            VisibilityCheck::Visible {
                detail: detail.to_string(),
            }
        } else {
            VisibilityCheck::Unverified {
                reason: text
                    .strip_prefix("UNVERIFIED:")
                    .unwrap_or("display inspection unavailable")
                    .to_string(),
            }
        }
    }
}

/// Executes `workspace.open_sample` with idempotency inside `profile_dir/receipts`.
pub fn execute_open_sample(
    request: &OpenSampleRequest,
    fixtures_dir: &Path,
    profile_dir: &Path,
    opener: &dyn DesktopOpener,
    verifier: &dyn WindowVerifier,
    clock: &dyn Clock,
) -> Result<ActionReceipt, ActionError> {
    let target =
        validate_open_sample_request(request, fixtures_dir).map_err(ActionError::Policy)?;
    let receipts_dir = profile_dir.join("receipts");
    fs::create_dir_all(&receipts_dir).map_err(|e| ActionError::PersistenceFailed(e.to_string()))?;

    let receipt_file = receipts_dir.join(format!("{}.json", sanitize_id(&request.request_id)));
    if receipt_file.exists() {
        let existing = fs::read_to_string(&receipt_file)
            .map_err(|e| ActionError::PersistenceFailed(e.to_string()))?;
        if let (Some(sha), Some(viewer), Some(ver), Some(msg), Some(ts)) = (
            json::extract_string_field(&existing, "sha256"),
            json::extract_string_field(&existing, "viewer"),
            json::extract_string_field(&existing, "verification"),
            json::extract_string_field(&existing, "status_message"),
            json::extract_u64_field(&existing, "timestamp_ms"),
        ) {
            if sha == target.sha256 {
                let kind = match ver.as_str() {
                    "verified_visible" => VerificationKind::VerifiedVisible,
                    "dry_run_verified" => VerificationKind::DryRunVerified,
                    _ => VerificationKind::LaunchedDisplayUnverified,
                };
                return Ok(ActionReceipt {
                    request_id: request.request_id.clone(),
                    operation: OP_OPEN_SAMPLE.to_string(),
                    fixture_path: target.canonical_path.display().to_string(),
                    sha256: sha,
                    viewer,
                    verification: kind,
                    status_message: msg,
                    timestamp_ms: ts,
                    deduplicated: true,
                    rollback: "Close viewer window; sample fixture remains unmodified".to_string(),
                });
            }
        }
    }

    let (viewer, verification, status_message) = if request.dry_run {
        let viewer = opener
            .resolve_viewer()
            .unwrap_or_else(|_| "dry-run-unresolved".to_string());
        (
            viewer,
            VerificationKind::DryRunVerified,
            VerificationKind::DryRunVerified.message().to_string(),
        )
    } else {
        let info = opener.launch(&target.canonical_path)?;
        match verifier.verify_visible(&info.viewer, &target.filename) {
            VisibilityCheck::Visible { detail } => (
                info.viewer,
                VerificationKind::VerifiedVisible,
                format!("Launched and visible window confirmed ({detail})"),
            ),
            VisibilityCheck::Unverified { reason } => (
                info.viewer,
                VerificationKind::LaunchedDisplayUnverified,
                format!("Launched, display unverified ({reason})"),
            ),
        }
    };

    let receipt = ActionReceipt {
        request_id: request.request_id.clone(),
        operation: OP_OPEN_SAMPLE.to_string(),
        fixture_path: target.canonical_path.display().to_string(),
        sha256: target.sha256,
        viewer,
        verification,
        status_message,
        timestamp_ms: clock.now_unix_ms(),
        deduplicated: false,
        rollback:
            "Close viewer window and optionally run uninstall-launcher; original fixture untouched"
                .to_string(),
    };
    fs::write(&receipt_file, receipt.to_json())
        .map_err(|e| ActionError::PersistenceFailed(e.to_string()))?;

    Ok(receipt)
}

fn sanitize_id(raw: &str) -> String {
    raw.chars()
        .map(|c| {
            if c.is_ascii_alphanumeric() || c == '-' || c == '_' {
                c
            } else {
                '_'
            }
        })
        .collect()
}

/// Installs a temporary `.desktop` launcher strictly inside `xdg_data_dir/applications`.
pub fn install_temporary_launcher(
    xdg_data_dir: &Path,
    binary_path: &Path,
) -> Result<PathBuf, String> {
    let apps = xdg_data_dir.join("applications");
    fs::create_dir_all(&apps).map_err(|e| e.to_string())?;
    let desktop_path = apps.join("friday-phase1-sample.desktop");
    let body = format!(
        "[Desktop Entry]\nType=Application\nName=FRIDAY Phase 1 Panel\nComment=Reversible Phase 1 test launcher\nExec={} panel\nTerminal=false\nCategories=Utility;\n",
        binary_path.display()
    );
    fs::write(&desktop_path, body).map_err(|e| e.to_string())?;
    Ok(desktop_path)
}

/// Removes the temporary `.desktop` launcher to complete Phase 1 rollback.
pub fn uninstall_temporary_launcher(xdg_data_dir: &Path) -> Result<bool, String> {
    let desktop_path = xdg_data_dir
        .join("applications")
        .join("friday-phase1-sample.desktop");
    if desktop_path.exists() {
        fs::remove_file(&desktop_path).map_err(|e| e.to_string())?;
        Ok(true)
    } else {
        Ok(false)
    }
}
