//! Independent Stop path (voice, panel button, and global shortcut) that cancels
//! playback, releases held keys, invalidates active session generations, and operates
//! 100% offline even during VPS or model outages.

use std::process::Command;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Instant;

use crate::audio::session::{AudioBackend, AudioSessionManager};
use crate::wake::detector::WakeDetector;

/// Suggested configurable global emergency stop shortcut (`PRD.md` & `phase5.md`).
pub const DEFAULT_STOP_SHORTCUT: &str = "<Super><Shift>f";

/// Origin of a stop cancellation trigger.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StopTrigger {
    VoiceStopFriday,
    PanelButton,
    GlobalShortcut,
}

/// Receipt emitted whenever any stop path fires, including cutoff latency.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StopReceipt {
    pub trigger: StopTrigger,
    pub previous_generation: u64,
    pub new_generation: u64,
    pub playback_cancelled: bool,
    pub held_keys_released: usize,
    pub cutoff_us: u64,
}

/// Tracks held synthetic keys/inputs so stop releases everything immediately.
#[derive(Debug, Default, Clone)]
pub struct InputFence {
    held_keys: Arc<Mutex<Vec<String>>>,
}

impl InputFence {
    pub fn record_key_down(&self, key: &str) {
        if let Ok(mut keys) = self.held_keys.lock() {
            keys.push(key.to_string());
        }
    }

    pub fn record_button_down(&self, button: u32) {
        self.record_key_down(&format!("BTN_{button}"));
    }

    pub fn release_all(&self) -> usize {
        if let Ok(mut keys) = self.held_keys.lock() {
            let n = keys.len();
            keys.clear();
            return n;
        }
        0
    }

    pub fn held_count(&self) -> usize {
        self.held_keys.lock().map(|k| k.len()).unwrap_or(0)
    }
}

/// Coordinates independent cancellation across voice, UI button, and keyboard shortcut.
#[derive(Debug, Clone)]
pub struct StopController {
    generation: Arc<AtomicU64>,
    input_fence: InputFence,
}

impl StopController {
    pub fn new(generation: Arc<AtomicU64>, input_fence: InputFence) -> Self {
        Self {
            generation,
            input_fence,
        }
    }

    pub fn current_generation(&self) -> u64 {
        self.generation.load(Ordering::SeqCst)
    }

    /// Rejects any late UI/action dispatch belonging to an invalidated generation.
    pub fn allow_action_for_generation(&self, action_generation: u64) -> bool {
        action_generation == self.generation.load(Ordering::SeqCst)
    }

    /// Atomically bumps session generation, cuts playback, flushes held keys, and clears
    /// audio buffers without touching the network or AI models.
    pub fn trigger_stop<D: WakeDetector, A: AudioBackend>(
        &self,
        trigger: StopTrigger,
        session: &mut AudioSessionManager<D, A>,
        resume_waiting: bool,
    ) -> StopReceipt {
        let t0 = Instant::now();
        let prev = self.generation.fetch_add(1, Ordering::SeqCst);
        let new_gen = prev + 1;
        let playback_cancelled = session.audio_mut().cancel_playback_now();
        let held_keys_released = self.input_fence.release_all();
        session.transition_after_stop(resume_waiting);
        let cutoff_us = u64::try_from(t0.elapsed().as_micros()).unwrap_or(u64::MAX);

        StopReceipt {
            trigger,
            previous_generation: prev,
            new_generation: new_gen,
            playback_cancelled,
            held_keys_released,
            cutoff_us,
        }
    }
}

/// Checks GNOME desktop keybinding schemas for conflicts before suggesting `shortcut` (`<Super><Shift>f`).
pub fn check_gnome_shortcut_conflicts(shortcut: &str) -> Vec<String> {
    let schemas = [
        "org.gnome.desktop.wm.keybindings",
        "org.gnome.settings-daemon.plugins.media-keys",
        "org.gnome.shell.keybindings",
    ];
    let target = shortcut.to_ascii_lowercase();
    let mut conflicts = Vec::new();
    for schema in schemas {
        let Ok(out) = Command::new("gsettings")
            .args(["list-recursively", schema])
            .output()
        else {
            continue;
        };
        if !out.status.success() {
            continue;
        }
        let text = String::from_utf8_lossy(&out.stdout);
        for line in text.lines() {
            if line.to_ascii_lowercase().contains(&target) {
                conflicts.push(line.trim().to_string());
            }
        }
    }
    conflicts
}
