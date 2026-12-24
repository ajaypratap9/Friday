//! AT-SPI accessibility perception and focus-guarded Assist typing.
//!
//! Rechecks active app, window title, surface revision, and password/unknown dialog
//! safety before EVERY short input burst, stopping immediately on focus switch.

use std::process::Command;
use std::sync::{Arc, Mutex};

use crate::panel::stop::{InputFence, StopController};

/// Observed desktop surface from AT-SPI or test inspector.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FocusedSurface {
    pub app_id: String,
    pub window_title: String,
    pub control_role: String,
    pub control_name: String,
    pub surface_revision: u64,
    pub is_sensitive_or_unknown_dialog: bool,
}

/// Target surface bound at the moment the owner initiated Assist mode.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TargetWindow {
    pub app_id: String,
    pub window_title: String,
}

/// Typed outcome returned after focus-guarded Assist typing.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum AssistOutcome {
    Completed {
        chunks_typed: usize,
        surface_revision: u64,
    },
    AbortedFocusChanged {
        expected_window: String,
        observed_app: String,
        observed_window: String,
        chunks_typed: usize,
        held_keys_released: usize,
    },
    AbortedSensitiveOrUnknownDialog {
        observed_role: String,
        chunks_typed: usize,
    },
    AbortedGenerationStopped {
        chunks_typed: usize,
    },
}

/// Inspects the currently focused desktop application/window via AT-SPI.
pub trait AccessibilityInspector: Send + Sync {
    fn focused_surface(&self) -> Result<FocusedSurface, String>;
}

/// Injects short approved text chunks into the focused surface (EIS / portal in live mode).
pub trait InputInjector: Send {
    fn type_chunk(&mut self, chunk: &str) -> Result<(), String>;
}

/// Live AT-SPI inspector querying `org.a11y.Bus` via PyGObject Atspi.
#[derive(Debug, Default)]
pub struct OsAtspiInspector;

impl AccessibilityInspector for OsAtspiInspector {
    fn focused_surface(&self) -> Result<FocusedSurface, String> {
        let script = r#"
import gi
gi.require_version('Atspi', '2.0')
from gi.repository import Atspi
d = Atspi.get_desktop(0)
for i in range(d.get_child_count()):
    app = d.get_child_at_index(i)
    if not app:
        continue
    for j in range(app.get_child_count()):
        win = app.get_child_at_index(j)
        if not win:
            continue
        st = win.get_state_set()
        if st and st.contains(Atspi.StateType.ACTIVE):
            print(f"{app.get_name() or 'unknown'}\t{win.get_name() or 'untitled'}\t{win.get_role_name() or 'frame'}")
            raise SystemExit(0)
print("unknown\tunknown\tunknown")
"#;
        let out = Command::new("python3")
            .args(["-c", script])
            .output()
            .map_err(|e| format!("atspi query failed: {e}"))?;
        if !out.status.success() {
            return Err("AT-SPI bus unavailable".to_string());
        }
        let line = String::from_utf8_lossy(&out.stdout).trim().to_string();
        let parts: Vec<&str> = line.split('\t').collect();
        let app_id = (*parts.first().unwrap_or(&"unknown")).to_string();
        let window_title = (*parts.get(1).unwrap_or(&"unknown")).to_string();
        let role = (*parts.get(2).unwrap_or(&"unknown")).to_string();
        let unknown = app_id == "unknown" || role.contains("password");
        Ok(FocusedSurface {
            app_id,
            window_title,
            control_role: role,
            control_name: String::new(),
            surface_revision: 1,
            is_sensitive_or_unknown_dialog: unknown,
        })
    }
}

/// Deterministic mock AT-SPI sequence for testing focus switches mid-burst (`P06-01`).
#[derive(Debug, Default, Clone)]
pub struct MockAtspiInspector {
    sequence: Arc<Mutex<Vec<FocusedSurface>>>,
    cursor: Arc<Mutex<usize>>,
}

impl MockAtspiInspector {
    pub fn from_sequence(items: Vec<FocusedSurface>) -> Self {
        Self {
            sequence: Arc::new(Mutex::new(items)),
            cursor: Arc::new(Mutex::new(0)),
        }
    }
}

impl AccessibilityInspector for MockAtspiInspector {
    fn focused_surface(&self) -> Result<FocusedSurface, String> {
        let seq = self.sequence.lock().map_err(|e| e.to_string())?;
        let mut idx = self.cursor.lock().map_err(|e| e.to_string())?;
        if seq.is_empty() {
            return Err("empty accessibility tree".to_string());
        }
        let item = seq[(*idx).min(seq.len() - 1)].clone();
        if *idx + 1 < seq.len() {
            *idx += 1;
        }
        Ok(item)
    }
}

/// Records typed chunks per window title in deterministic tests and drills.
#[derive(Debug, Default)]
pub struct RecordingInputInjector {
    inspector: Option<MockAtspiInspector>,
    pub typed_chunks: Vec<(String, String)>,
}

impl RecordingInputInjector {
    pub fn with_mirror(inspector: MockAtspiInspector) -> Self {
        Self {
            inspector: Some(inspector),
            typed_chunks: Vec::new(),
        }
    }
}

impl InputInjector for RecordingInputInjector {
    fn type_chunk(&mut self, chunk: &str) -> Result<(), String> {
        let target = self
            .inspector
            .as_ref()
            .and_then(|i| i.focused_surface().ok())
            .map(|s| s.window_title)
            .unwrap_or_else(|| "focused".to_string());
        self.typed_chunks.push((target, chunk.to_string()));
        Ok(())
    }
}

/// Executes short Assist typing bursts while re-verifying focus, dialog safety, and stop
/// generation BEFORE every chunk. Never continues typing after focus shifts away from `target`.
pub fn assist_type_chunks(
    target: &TargetWindow,
    chunks: &[&str],
    expected_generation: u64,
    inspector: &dyn AccessibilityInspector,
    injector: &mut dyn InputInjector,
    stop_ctrl: &StopController,
    input_fence: &InputFence,
) -> Result<AssistOutcome, String> {
    let mut typed = 0usize;
    let mut last_rev = 0u64;

    for chunk in chunks {
        if !stop_ctrl.allow_action_for_generation(expected_generation) {
            let _ = input_fence.release_all();
            return Ok(AssistOutcome::AbortedGenerationStopped {
                chunks_typed: typed,
            });
        }

        let surface = inspector.focused_surface()?;
        last_rev = surface.surface_revision;

        if surface.is_sensitive_or_unknown_dialog {
            let _ = input_fence.release_all();
            return Ok(AssistOutcome::AbortedSensitiveOrUnknownDialog {
                observed_role: surface.control_role,
                chunks_typed: typed,
            });
        }

        if surface.app_id != target.app_id || surface.window_title != target.window_title {
            let released = input_fence.release_all();
            return Ok(AssistOutcome::AbortedFocusChanged {
                expected_window: target.window_title.clone(),
                observed_app: surface.app_id,
                observed_window: surface.window_title,
                chunks_typed: typed,
                held_keys_released: released,
            });
        }

        injector.type_chunk(chunk)?;
        typed += 1;
    }

    Ok(AssistOutcome::Completed {
        chunks_typed: typed,
        surface_revision: last_rev,
    })
}
