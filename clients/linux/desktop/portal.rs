//! Consented XDG Desktop Portal ScreenCast/RemoteDesktop lifecycle,
//! logical-to-physical display coordinate mapping, and non-blocking Guide mode.

use crate::diagnostics::{
    CapabilityState, DesktopProbeBackend, OsProbeBackend, FRIDAY_PORTAL_APP_ID,
};
use crate::panel::stop::InputFence;

/// Overlay presentation mode per PRD section 5.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OverlayMode {
    Guide,
    Assist,
    Background,
}

/// User-selected portal capture target.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PortalSource {
    Monitor { id: String },
    Window { title: String },
    VirtualWorkspace,
}

/// Per-monitor transform for mapping logical coordinates to physical display pixels.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct MonitorGeometry {
    pub logical_x: i32,
    pub logical_y: i32,
    pub logical_width: u32,
    pub logical_height: u32,
    pub scale_factor: f64,
}

impl MonitorGeometry {
    /// Converts a logical coordinate inside this monitor into clamped physical pixel coordinates.
    pub fn logical_to_physical(&self, x: i32, y: i32) -> Option<(i32, i32)> {
        if x < self.logical_x
            || y < self.logical_y
            || x >= self.logical_x + (self.logical_width as i32)
            || y >= self.logical_y + (self.logical_height as i32)
        {
            return None;
        }
        let rel_x = f64::from(x - self.logical_x) * self.scale_factor;
        let rel_y = f64::from(y - self.logical_y) * self.scale_factor;
        Some((
            self.logical_x + rel_x.round() as i32,
            self.logical_y + rel_y.round() as i32,
        ))
    }
}

/// Outcome of requesting visual screen guidance or screenshot capture through portals.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum VisualGuideOutcome {
    PortalCaptureReady {
        source: PortalSource,
        eis_supported: bool,
        non_blocking_highlight: bool,
    },
    GuideDegradedToText {
        reason: String,
        text_guidance: String,
        alternate_capture_started: bool,
    },
}

/// Typed portal controller abstraction (`OsPortalController` on Linux, mock in tests).
pub trait PortalController: Send + Sync {
    fn screenshot_permission(&self) -> CapabilityState;
    fn screencast_permission(&self) -> CapabilityState;
    fn remote_desktop_eis_supported(&self) -> bool;
}

/// Live Linux portal adapter reading read-only portal & PermissionStore state.
#[derive(Debug, Default)]
pub struct OsPortalController;

impl PortalController for OsPortalController {
    fn screenshot_permission(&self) -> CapabilityState {
        let backend = OsProbeBackend;
        let session = backend.read_session();
        if backend.permission_store_state("screenshot", FRIDAY_PORTAL_APP_ID)
            == CapabilityState::Denied
        {
            return CapabilityState::Denied;
        }
        backend.inspect_portal("Screenshot", &session).state
    }

    fn screencast_permission(&self) -> CapabilityState {
        let backend = OsProbeBackend;
        let session = backend.read_session();
        if backend.permission_store_state("screencast", FRIDAY_PORTAL_APP_ID)
            == CapabilityState::Denied
        {
            return CapabilityState::Denied;
        }
        backend.inspect_portal("ScreenCast", &session).state
    }

    fn remote_desktop_eis_supported(&self) -> bool {
        let backend = OsProbeBackend;
        let session = backend.read_session();
        backend.inspect_portal("RemoteDesktop", &session).state == CapabilityState::Supported
    }
}

/// Deterministic mock portal controller for P06-02 and screen-lock drills.
#[derive(Debug, Clone)]
pub struct MockPortalController {
    pub screenshot_state: CapabilityState,
    pub screencast_state: CapabilityState,
    pub eis_supported: bool,
}

impl Default for MockPortalController {
    fn default() -> Self {
        Self {
            screenshot_state: CapabilityState::Supported,
            screencast_state: CapabilityState::Supported,
            eis_supported: true,
        }
    }
}

impl PortalController for MockPortalController {
    fn screenshot_permission(&self) -> CapabilityState {
        self.screenshot_state
    }

    fn screencast_permission(&self) -> CapabilityState {
        self.screencast_state
    }

    fn remote_desktop_eis_supported(&self) -> bool {
        self.eis_supported
    }
}

/// Tracks an active consented portal sharing session and stops immediately on lock or grant loss.
#[derive(Debug)]
pub struct PortalSession {
    active_source: Option<PortalSource>,
    grant_valid: bool,
    screen_locked: bool,
    input_fence: InputFence,
}

impl PortalSession {
    pub fn new(input_fence: InputFence) -> Self {
        Self {
            active_source: None,
            grant_valid: true,
            screen_locked: false,
            input_fence,
        }
    }

    pub fn is_sharing(&self) -> bool {
        self.active_source.is_some() && self.grant_valid && !self.screen_locked
    }

    /// Requests visual guide / screenshot strictly through the XDG portal.
    /// When denied, degrades cleanly to text guidance and NEVER starts an alternate capture path.
    pub fn request_visual_guide(
        &mut self,
        portal: &dyn PortalController,
        chosen_source: Option<PortalSource>,
        fallback_text: &str,
    ) -> VisualGuideOutcome {
        if self.screen_locked || !self.grant_valid {
            self.stop_sharing();
            return VisualGuideOutcome::GuideDegradedToText {
                reason: "session locked or grant revoked".to_string(),
                text_guidance: fallback_text.to_string(),
                alternate_capture_started: false,
            };
        }

        let perm = match portal.screenshot_permission() {
            CapabilityState::Supported => portal.screencast_permission(),
            denied => denied,
        };
        if perm != CapabilityState::Supported {
            self.stop_sharing();
            return VisualGuideOutcome::GuideDegradedToText {
                reason: format!("portal permission {}", perm.as_str()),
                text_guidance: fallback_text.to_string(),
                alternate_capture_started: false,
            };
        }

        let Some(source) = chosen_source else {
            self.stop_sharing();
            return VisualGuideOutcome::GuideDegradedToText {
                reason: "awaiting explicit user source selection".to_string(),
                text_guidance: fallback_text.to_string(),
                alternate_capture_started: false,
            };
        };

        self.active_source = Some(source.clone());
        VisualGuideOutcome::PortalCaptureReady {
            source,
            eis_supported: portal.remote_desktop_eis_supported(),
            non_blocking_highlight: true,
        }
    }

    /// Immediately stops sharing and flushes held keys on screen lock.
    pub fn on_screen_lock(&mut self) {
        self.screen_locked = true;
        self.stop_sharing();
    }

    /// Immediately stops sharing and flushes held keys when portal grant is revoked.
    pub fn on_grant_lost(&mut self) {
        self.grant_valid = false;
        self.stop_sharing();
    }

    /// Ends portal capture and releases any held synthetic input keys.
    pub fn stop_sharing(&mut self) {
        self.active_source = None;
        let _ = self.input_fence.release_all();
    }
}
