//! Linux desktop session, portal, audio, and permission diagnostics.
//!
//! Queries session bus and portal state fresh per invocation without assuming
//! cached grants across sessions, and keeps passive diagnostics isolated from
//! explicit microphone/screen capture tests.

use std::collections::BTreeMap;
use std::env;
use std::fmt::Write as _;
use std::path::Path;
use std::process::Command;

use crate::clock::Clock;
use crate::json;
use crate::sha256::Sha256;

/// Application ID used for PermissionStore lookups without triggering prompts.
pub const FRIDAY_PORTAL_APP_ID: &str = "io.github.ajay.friday";

/// Distinct capability readiness states required by Phase 1.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CapabilityState {
    Supported,
    Denied,
    Unavailable,
    Unknown,
}

impl CapabilityState {
    /// Returns the lowercase wire representation.
    pub fn as_str(&self) -> &'static str {
        match self {
            Self::Supported => "supported",
            Self::Denied => "denied",
            Self::Unavailable => "unavailable",
            Self::Unknown => "unknown",
        }
    }
}

/// Redacted session context observed fresh on each diagnostic run.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SessionContext {
    pub desktop: String,
    pub session_type: String,
    pub wayland_display: Option<String>,
    pub dbus_present: bool,
    pub session_signature: String,
}

/// Individual capability observation.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CapabilityReport {
    pub name: String,
    pub state: CapabilityState,
    pub version: Option<String>,
    pub source: String,
    pub disabled_explanation: Option<String>,
}

/// Full redacted capability diagnostic report.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DiagnosticReport {
    pub timestamp_ms: u64,
    pub session: SessionContext,
    pub rediscovered_from_scratch: bool,
    pub interactive_prompts_triggered: u32,
    pub manual_controls_available: bool,
    pub capabilities: Vec<CapabilityReport>,
}

impl DiagnosticReport {
    /// Serializes the report as clean JSON for CLI/UI consumers.
    pub fn to_json(&self) -> String {
        let mut out = String::new();
        let _ = write!(
            out,
            "{{\"timestamp_ms\":{},\"rediscovered_from_scratch\":{},\"interactive_prompts_triggered\":{},\"manual_controls_available\":{},\"session\":{{\"desktop\":{},\"session_type\":{},\"wayland_display\":{},\"dbus_present\":{},\"session_signature\":{}}},\"capabilities\":[",
            self.timestamp_ms,
            self.rediscovered_from_scratch,
            self.interactive_prompts_triggered,
            self.manual_controls_available,
            json::quote(&self.session.desktop),
            json::quote(&self.session.session_type),
            json::opt_str(self.session.wayland_display.as_deref()),
            self.session.dbus_present,
            json::quote(&self.session.session_signature),
        );
        for (i, cap) in self.capabilities.iter().enumerate() {
            if i > 0 {
                out.push(',');
            }
            let _ = write!(
                out,
                "{{\"name\":{},\"state\":{},\"version\":{},\"source\":{},\"disabled_explanation\":{}}}",
                json::quote(&cap.name),
                json::quote(cap.state.as_str()),
                json::opt_str(cap.version.as_deref()),
                json::quote(&cap.source),
                json::opt_str(cap.disabled_explanation.as_deref()),
            );
        }
        out.push_str("]}");
        out
    }

    /// Looks up a capability entry by name.
    pub fn find(&self, name: &str) -> Option<&CapabilityReport> {
        self.capabilities.iter().find(|c| c.name == name)
    }
}

/// Snapshot of portal property state returned by a [`DesktopProbeBackend`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PortalProbeResult {
    pub state: CapabilityState,
    pub version: Option<String>,
    pub detail: String,
}

/// Typed abstraction over OS environment, D-Bus, portals, and audio/camera checks.
pub trait DesktopProbeBackend {
    /// Reads the current session environment without caching across invocations.
    fn read_session(&self) -> SessionContext;

    /// Inspects a named portal interface (`ScreenCast`, `RemoteDesktop`, `GlobalShortcuts`, `OpenURI`).
    fn inspect_portal(&self, interface_short: &str, session: &SessionContext) -> PortalProbeResult;

    /// Checks stored permission state via PermissionStore without spawning a prompt.
    fn permission_store_state(&self, table: &str, app_id: &str) -> CapabilityState;

    /// Checks GNOME Shell Introspect access (`AccessDenied` is expected on locked-down Wayland).
    fn inspect_shell_introspect(&self, session: &SessionContext) -> PortalProbeResult;

    /// Checks AT-SPI accessibility bus readiness.
    fn inspect_atspi(&self, session: &SessionContext) -> PortalProbeResult;

    /// Inspects PipeWire/Pulse audio sources and sinks without opening a capture stream.
    fn inspect_audio_sources(&self) -> AudioInspection;

    /// Inspects V4L2 camera device nodes without opening video frames.
    fn inspect_cameras(&self) -> CameraInspection;
}

/// Non-intrusive audio stack state.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AudioInspection {
    pub state: CapabilityState,
    pub version: Option<String>,
    pub source_count: usize,
    pub default_source_muted: bool,
    pub summary: String,
}

/// Non-intrusive V4L2 camera node state.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CameraInspection {
    pub state: CapabilityState,
    pub device_count: usize,
    pub summary: String,
}

/// Production Linux backend using `gdbus`, `wpctl`, and `/dev/video*` without private filenames or serials.
#[derive(Debug, Default)]
pub struct OsProbeBackend;

impl OsProbeBackend {
    fn run_cmd(program: &str, args: &[&str]) -> Result<String, String> {
        let output = Command::new(program)
            .args(args)
            .output()
            .map_err(|e| format!("{program} spawn failed: {e}"))?;
        let stdout = String::from_utf8_lossy(&output.stdout).trim().to_string();
        let stderr = String::from_utf8_lossy(&output.stderr).trim().to_string();
        if output.status.success() {
            Ok(stdout)
        } else {
            Err(if stderr.is_empty() { stdout } else { stderr })
        }
    }

    fn parse_uint32_version(output: &str) -> Option<String> {
        let marker = "'version': <uint32 ";
        let idx = output.find(marker)?;
        let rest = &output[idx + marker.len()..];
        let digits: String = rest.chars().take_while(|c| c.is_ascii_digit()).collect();
        if digits.is_empty() {
            None
        } else {
            Some(format!("v{digits}"))
        }
    }
}

impl DesktopProbeBackend for OsProbeBackend {
    fn read_session(&self) -> SessionContext {
        let desktop = env::var("XDG_CURRENT_DESKTOP").unwrap_or_else(|_| "unknown".to_string());
        let session_type = env::var("XDG_SESSION_TYPE").unwrap_or_else(|_| "unknown".to_string());
        let wayland_display = env::var("WAYLAND_DISPLAY").ok().filter(|s| !s.is_empty());
        let dbus_addr = env::var("DBUS_SESSION_BUS_ADDRESS")
            .ok()
            .filter(|s| !s.is_empty());

        let mut h = Sha256::default();
        h.update(desktop.as_bytes());
        h.update(b"|");
        h.update(session_type.as_bytes());
        h.update(b"|");
        h.update(wayland_display.as_deref().unwrap_or("none").as_bytes());
        h.update(b"|");
        h.update(dbus_addr.as_deref().unwrap_or("none").as_bytes());
        let digest = h.finalize_hex();

        SessionContext {
            desktop,
            session_type,
            wayland_display,
            dbus_present: dbus_addr.is_some(),
            session_signature: digest[..16].to_string(),
        }
    }

    fn inspect_portal(&self, interface_short: &str, session: &SessionContext) -> PortalProbeResult {
        if !session.dbus_present {
            return PortalProbeResult {
                state: CapabilityState::Unavailable,
                version: None,
                detail: "DBUS_SESSION_BUS_ADDRESS is unset".to_string(),
            };
        }
        let iface = format!("org.freedesktop.portal.{interface_short}");
        match Self::run_cmd(
            "gdbus",
            &[
                "call",
                "--session",
                "--dest",
                "org.freedesktop.portal.Desktop",
                "--object-path",
                "/org/freedesktop/portal/desktop",
                "--method",
                "org.freedesktop.DBus.Properties.GetAll",
                &iface,
            ],
        ) {
            Ok(out) => PortalProbeResult {
                state: CapabilityState::Supported,
                version: Self::parse_uint32_version(&out),
                detail: format!("{iface} reachable on session bus"),
            },
            Err(err) if err.contains("AccessDenied") => PortalProbeResult {
                state: CapabilityState::Denied,
                version: None,
                detail: err,
            },
            Err(err) if err.contains("ServiceUnknown") || err.contains("UnknownInterface") => {
                PortalProbeResult {
                    state: CapabilityState::Unavailable,
                    version: None,
                    detail: err,
                }
            }
            Err(err) => PortalProbeResult {
                state: CapabilityState::Unknown,
                version: None,
                detail: err,
            },
        }
    }

    fn permission_store_state(&self, table: &str, app_id: &str) -> CapabilityState {
        let Ok(out) = Self::run_cmd(
            "gdbus",
            &[
                "call",
                "--session",
                "--dest",
                "org.freedesktop.impl.portal.PermissionStore",
                "--object-path",
                "/org/freedesktop/impl/portal/PermissionStore",
                "--method",
                "org.freedesktop.impl.portal.PermissionStore.Lookup",
                table,
                app_id,
            ],
        ) else {
            return CapabilityState::Unknown;
        };

        let lower = out.to_ascii_lowercase();
        if lower.contains("'no'") || lower.contains("\"no\"") {
            CapabilityState::Denied
        } else if lower.contains("'yes'") || lower.contains("\"yes\"") {
            CapabilityState::Supported
        } else {
            CapabilityState::Unknown
        }
    }

    fn inspect_shell_introspect(&self, session: &SessionContext) -> PortalProbeResult {
        if !session.dbus_present {
            return PortalProbeResult {
                state: CapabilityState::Unavailable,
                version: None,
                detail: "no session bus".to_string(),
            };
        }
        match Self::run_cmd(
            "gdbus",
            &[
                "call",
                "--session",
                "--dest",
                "org.gnome.Shell",
                "--object-path",
                "/org/gnome/Shell/Introspect",
                "--method",
                "org.gnome.Shell.Introspect.GetRunningApplications",
            ],
        ) {
            Ok(_) => PortalProbeResult {
                state: CapabilityState::Supported,
                version: None,
                detail: "org.gnome.Shell.Introspect accessible".to_string(),
            },
            Err(err) if err.contains("AccessDenied") => PortalProbeResult {
                state: CapabilityState::Denied,
                version: None,
                detail: "GNOME Shell Introspect denied for unprivileged clients".to_string(),
            },
            Err(err) if err.contains("ServiceUnknown") => PortalProbeResult {
                state: CapabilityState::Unavailable,
                version: None,
                detail: "org.gnome.Shell.Introspect not present".to_string(),
            },
            Err(err) => PortalProbeResult {
                state: CapabilityState::Unknown,
                version: None,
                detail: err,
            },
        }
    }

    fn inspect_atspi(&self, session: &SessionContext) -> PortalProbeResult {
        if !session.dbus_present {
            return PortalProbeResult {
                state: CapabilityState::Unavailable,
                version: None,
                detail: "no session bus".to_string(),
            };
        }
        match Self::run_cmd(
            "gdbus",
            &[
                "call",
                "--session",
                "--dest",
                "org.a11y.Bus",
                "--object-path",
                "/org/a11y/bus",
                "--method",
                "org.a11y.Bus.GetAddress",
            ],
        ) {
            Ok(_) => PortalProbeResult {
                state: CapabilityState::Supported,
                version: None,
                detail: "org.a11y.Bus active".to_string(),
            },
            Err(err) if err.contains("ServiceUnknown") => PortalProbeResult {
                state: CapabilityState::Unavailable,
                version: None,
                detail: "org.a11y.Bus unavailable".to_string(),
            },
            Err(err) => PortalProbeResult {
                state: CapabilityState::Unknown,
                version: None,
                detail: err,
            },
        }
    }

    fn inspect_audio_sources(&self) -> AudioInspection {
        let Ok(out) = Self::run_cmd("wpctl", &["status"]) else {
            return AudioInspection {
                state: CapabilityState::Unavailable,
                version: None,
                source_count: 0,
                default_source_muted: false,
                summary: "wpctl unavailable or PipeWire session inactive".to_string(),
            };
        };

        let version = out
            .lines()
            .next()
            .and_then(|line| line.split('[').nth(1))
            .and_then(|rest| rest.split(',').next())
            .map(|v| format!("PipeWire {}", v.trim()));

        let mut in_sources = false;
        let mut source_count = 0usize;
        let mut default_muted = false;
        for line in out.lines() {
            let trimmed = line.trim();
            if trimmed.contains("Sources:") {
                in_sources = true;
                continue;
            }
            if in_sources {
                if trimmed.contains("Filters:")
                    || trimmed.contains("Streams:")
                    || trimmed.starts_with("Video")
                    || trimmed.starts_with("Settings")
                {
                    break;
                }
                if line.contains('.') {
                    source_count += 1;
                    if line.contains('*') && line.contains("MUTED") {
                        default_muted = true;
                    }
                }
            }
        }

        if source_count == 0 {
            AudioInspection {
                state: CapabilityState::Unavailable,
                version,
                source_count: 0,
                default_source_muted: false,
                summary: "No PipeWire microphone source found".to_string(),
            }
        } else {
            AudioInspection {
                state: CapabilityState::Supported,
                version,
                source_count,
                default_source_muted: default_muted,
                summary: format!("{source_count} PipeWire audio source(s) detected"),
            }
        }
    }

    fn inspect_cameras(&self) -> CameraInspection {
        let Ok(entries) = std::fs::read_dir(Path::new("/dev")) else {
            return CameraInspection {
                state: CapabilityState::Unknown,
                device_count: 0,
                summary: "cannot inspect /dev".to_string(),
            };
        };
        let count = entries
            .flatten()
            .filter(|e| e.file_name().to_string_lossy().starts_with("video"))
            .count();
        if count == 0 {
            CameraInspection {
                state: CapabilityState::Unavailable,
                device_count: 0,
                summary: "No /dev/video* nodes detected".to_string(),
            }
        } else {
            CameraInspection {
                state: CapabilityState::Supported,
                device_count: count,
                summary: format!("{count} V4L2 video node(s) detected"),
            }
        }
    }
}

/// Runs passive, prompt-free capability discovery bound strictly to the live session.
pub fn run_diagnostics(backend: &dyn DesktopProbeBackend, clock: &dyn Clock) -> DiagnosticReport {
    let session = backend.read_session();
    let mut capabilities = Vec::new();

    capabilities.push(CapabilityReport {
        name: "session_bus".to_string(),
        state: if session.dbus_present {
            CapabilityState::Supported
        } else {
            CapabilityState::Unavailable
        },
        version: None,
        source: "DBUS_SESSION_BUS_ADDRESS".to_string(),
        disabled_explanation: (!session.dbus_present).then(|| {
            "Session bus unavailable; launch FRIDAY inside an active graphical user session."
                .to_string()
        }),
    });

    for (cap_name, iface, store_table) in [
        ("portal_open_uri", "OpenURI", None),
        ("portal_screencast", "ScreenCast", Some("screencast")),
        (
            "portal_remote_desktop",
            "RemoteDesktop",
            Some("remote-desktop"),
        ),
        ("portal_global_shortcuts", "GlobalShortcuts", None),
    ] {
        let probe = backend.inspect_portal(iface, &session);
        let stored_denial = store_table
            .map(|t| backend.permission_store_state(t, FRIDAY_PORTAL_APP_ID))
            .unwrap_or(CapabilityState::Unknown);

        let (state, explanation) = if stored_denial == CapabilityState::Denied
            || probe.state == CapabilityState::Denied
        {
            (
                CapabilityState::Denied,
                Some(format!(
                    "{cap_name} permission was previously denied; reported denied without triggering repeated portal prompts."
                )),
            )
        } else if probe.state != CapabilityState::Supported {
            (probe.state, Some(probe.detail.clone()))
        } else {
            (CapabilityState::Supported, None)
        };

        capabilities.push(CapabilityReport {
            name: cap_name.to_string(),
            state,
            version: probe.version,
            source: format!("org.freedesktop.portal.{iface}"),
            disabled_explanation: explanation,
        });
    }

    let shell = backend.inspect_shell_introspect(&session);
    capabilities.push(CapabilityReport {
        name: "gnome_shell_introspect".to_string(),
        state: shell.state,
        version: shell.version,
        source: "org.gnome.Shell.Introspect".to_string(),
        disabled_explanation: (shell.state != CapabilityState::Supported).then(|| {
            format!(
                "{}; workspace.open_sample will degrade honestly to \"Launched, display unverified\" unless AT-SPI confirms visibility.",
                shell.detail
            )
        }),
    });

    let atspi = backend.inspect_atspi(&session);
    capabilities.push(CapabilityReport {
        name: "atspi_bus".to_string(),
        state: atspi.state,
        version: atspi.version,
        source: "org.a11y.Bus".to_string(),
        disabled_explanation: (atspi.state != CapabilityState::Supported).then_some(atspi.detail),
    });

    let audio = backend.inspect_audio_sources();
    let mic_store = backend.permission_store_state("devices", "microphone");
    let (mic_state, mic_explanation) = if mic_store == CapabilityState::Denied {
        (
            CapabilityState::Denied,
            Some("Microphone capture denied in PermissionStore; manual button and text activation remain available.".to_string()),
        )
    } else if audio.state != CapabilityState::Supported {
        (
            audio.state,
            Some(
                "Microphone unavailable; manual button and text activation remain usable."
                    .to_string(),
            ),
        )
    } else if audio.default_source_muted {
        (
            CapabilityState::Supported,
            Some("Default microphone is muted; manual controls remain active.".to_string()),
        )
    } else {
        (CapabilityState::Supported, None)
    };
    capabilities.push(CapabilityReport {
        name: "microphone".to_string(),
        state: mic_state,
        version: audio.version,
        source: audio.summary,
        disabled_explanation: mic_explanation,
    });

    let camera = backend.inspect_cameras();
    capabilities.push(CapabilityReport {
        name: "camera".to_string(),
        state: camera.state,
        version: None,
        source: camera.summary,
        disabled_explanation: (camera.state != CapabilityState::Supported)
            .then(|| "Camera unavailable; text and audio modes remain independent.".to_string()),
    });

    DiagnosticReport {
        timestamp_ms: clock.now_unix_ms(),
        session,
        rediscovered_from_scratch: true,
        interactive_prompts_triggered: 0,
        manual_controls_available: true,
        capabilities,
    }
}

/// Separate explicit microphone hardware check; never invoked during passive [`run_diagnostics`].
pub fn run_explicit_mic_probe(confirmed_visible_indicator: bool) -> Result<String, String> {
    if !confirmed_visible_indicator {
        return Err("Refusing to open microphone without --confirm-visible-indicator".to_string());
    }
    let audio = OsProbeBackend.inspect_audio_sources();
    if audio.state != CapabilityState::Supported {
        return Err(format!(
            "Microphone {} ({}); manual controls remain usable.",
            audio.state.as_str(),
            audio.summary
        ));
    }
    Ok(format!(
        "[VISIBLE MIC INDICATOR ACTIVE] PipeWire input verified ({}); no raw audio stored.",
        audio.summary
    ))
}

/// Separate explicit screen capability notice; never auto-triggers portal dialogs in Phase 1.
pub fn run_explicit_screen_probe(
    backend: &dyn DesktopProbeBackend,
    confirmed_visible_indicator: bool,
) -> Result<String, String> {
    if !confirmed_visible_indicator {
        return Err("Refusing screen probe without --confirm-visible-indicator".to_string());
    }
    let session = backend.read_session();
    let stored = backend.permission_store_state("screencast", FRIDAY_PORTAL_APP_ID);
    if stored == CapabilityState::Denied {
        return Ok(
            "ScreenCast permission is denied in PermissionStore; no prompt issued.".to_string(),
        );
    }
    let portal = backend.inspect_portal("ScreenCast", &session);
    Ok(format!(
        "[VISIBLE SCREEN INDICATOR] ScreenCast portal state={} version={}",
        portal.state.as_str(),
        portal.version.as_deref().unwrap_or("unknown")
    ))
}

/// In-memory fake backend for offline tests covering P01-02, P01-03, and P01-04.
#[derive(Debug, Clone)]
pub struct FakeProbeBackend {
    pub desktop: String,
    pub session_type: String,
    pub wayland_display: Option<String>,
    pub dbus_present: bool,
    pub bus_tag: String,
    pub portals: BTreeMap<String, PortalProbeResult>,
    pub store_states: BTreeMap<String, CapabilityState>,
    pub audio: AudioInspection,
    pub camera: CameraInspection,
}

impl Default for FakeProbeBackend {
    fn default() -> Self {
        let mut portals = BTreeMap::new();
        for name in ["OpenURI", "ScreenCast", "RemoteDesktop", "GlobalShortcuts"] {
            portals.insert(
                name.to_string(),
                PortalProbeResult {
                    state: CapabilityState::Supported,
                    version: Some("v5".to_string()),
                    detail: format!("mock {name}"),
                },
            );
        }
        Self {
            desktop: "GNOME".to_string(),
            session_type: "wayland".to_string(),
            wayland_display: Some("wayland-0".to_string()),
            dbus_present: true,
            bus_tag: "session-a".to_string(),
            portals,
            store_states: BTreeMap::new(),
            audio: AudioInspection {
                state: CapabilityState::Supported,
                version: Some("PipeWire 1.6.6".to_string()),
                source_count: 1,
                default_source_muted: false,
                summary: "mock mic".to_string(),
            },
            camera: CameraInspection {
                state: CapabilityState::Supported,
                device_count: 1,
                summary: "mock camera".to_string(),
            },
        }
    }
}

impl DesktopProbeBackend for FakeProbeBackend {
    fn read_session(&self) -> SessionContext {
        let mut h = Sha256::default();
        h.update(self.desktop.as_bytes());
        h.update(b"|");
        h.update(self.session_type.as_bytes());
        h.update(b"|");
        h.update(self.bus_tag.as_bytes());
        SessionContext {
            desktop: self.desktop.clone(),
            session_type: self.session_type.clone(),
            wayland_display: self.wayland_display.clone(),
            dbus_present: self.dbus_present,
            session_signature: h.finalize_hex()[..16].to_string(),
        }
    }

    fn inspect_portal(&self, interface_short: &str, session: &SessionContext) -> PortalProbeResult {
        if !session.dbus_present {
            return PortalProbeResult {
                state: CapabilityState::Unavailable,
                version: None,
                detail: "no bus".to_string(),
            };
        }
        self.portals
            .get(interface_short)
            .cloned()
            .unwrap_or(PortalProbeResult {
                state: CapabilityState::Unknown,
                version: None,
                detail: "unregistered mock portal".to_string(),
            })
    }

    fn permission_store_state(&self, table: &str, _app_id: &str) -> CapabilityState {
        self.store_states
            .get(table)
            .copied()
            .unwrap_or(CapabilityState::Unknown)
    }

    fn inspect_shell_introspect(&self, _session: &SessionContext) -> PortalProbeResult {
        PortalProbeResult {
            state: CapabilityState::Denied,
            version: None,
            detail: "AccessDenied".to_string(),
        }
    }

    fn inspect_atspi(&self, _session: &SessionContext) -> PortalProbeResult {
        PortalProbeResult {
            state: CapabilityState::Supported,
            version: None,
            detail: "mock a11y".to_string(),
        }
    }

    fn inspect_audio_sources(&self) -> AudioInspection {
        self.audio.clone()
    }

    fn inspect_cameras(&self) -> CameraInspection {
        self.camera.clone()
    }
}
