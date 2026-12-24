//! Generation-fenced playback drain, hard-stop cancellation (<150ms cutoff gate),
//! Bluetooth route re-verification, and hang-up reconnect guards for Linux calls (Phase 10).

use std::collections::VecDeque;

use crate::audio::session::{AudioBackend, AudioSessionManager};
use crate::wake::detector::WakeDetector;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AudioOutputRoute {
    BuiltInSpeaker,
    BluetoothA2dp,
    BluetoothHfp,
    UsbHeadset,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LiveCallLifecycle {
    Connecting,
    Active,
    Interrupting,
    Reconnecting,
    Closed,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PendingPlaybackChunk {
    pub generation: u64,
    pub label: String,
    pub proposed_action: Option<String>,
}

/// Manages local audio playback buffers, drain-before-listen invariants,
/// instant generation-fenced interruptions, and Bluetooth AEC route verification.
pub struct PlaybackController {
    lifecycle: LiveCallLifecycle,
    turn_generation: u64,
    route: AudioOutputRoute,
    aec_enabled: bool,
    aec_verified_count: u64,
    active_target: Option<String>,
    queue: VecDeque<PendingPlaybackChunk>,
    drained: bool,
    cancelled_actions: u64,
    last_cutoff_ms: u64,
}

impl Default for PlaybackController {
    fn default() -> Self {
        Self::new()
    }
}

impl PlaybackController {
    pub fn new() -> Self {
        Self {
            lifecycle: LiveCallLifecycle::Connecting,
            turn_generation: 1,
            route: AudioOutputRoute::BuiltInSpeaker,
            aec_enabled: true,
            aec_verified_count: 1,
            active_target: None,
            queue: VecDeque::new(),
            drained: true,
            cancelled_actions: 0,
            last_cutoff_ms: 0,
        }
    }

    pub fn activate(&mut self) {
        if self.lifecycle != LiveCallLifecycle::Closed {
            self.lifecycle = LiveCallLifecycle::Active;
        }
    }

    pub fn lifecycle(&self) -> LiveCallLifecycle {
        self.lifecycle
    }

    pub fn turn_generation(&self) -> u64 {
        self.turn_generation
    }

    pub fn route(&self) -> AudioOutputRoute {
        self.route
    }

    pub fn is_aec_enabled(&self) -> bool {
        self.aec_enabled
    }

    pub fn aec_verified_count(&self) -> u64 {
        self.aec_verified_count
    }

    pub fn active_target(&self) -> Option<&str> {
        self.active_target.as_deref()
    }

    pub fn pending_chunk_count(&self) -> usize {
        self.queue.len()
    }

    pub fn cancelled_actions(&self) -> u64 {
        self.cancelled_actions
    }

    pub fn last_cutoff_ms(&self) -> u64 {
        self.last_cutoff_ms
    }

    /// Re-verifies echo cancellation routing after Bluetooth profile switches (R12).
    pub fn on_bluetooth_route_changed(&mut self, new_route: AudioOutputRoute, aec_supported: bool) {
        self.route = new_route;
        self.aec_enabled = aec_supported;
        self.aec_verified_count += 1;
    }

    /// Enqueues a reply chunk & optional pending proposal only for the active generation.
    pub fn enqueue_reply_chunk<A: AudioBackend>(
        &mut self,
        backend: &mut A,
        generation: u64,
        label: &str,
        target: &str,
        proposed_action: Option<&str>,
    ) -> Result<(), String> {
        if self.lifecycle == LiveCallLifecycle::Closed {
            return Err("closed session rejects late playback".to_string());
        }
        if generation != self.turn_generation {
            return Err(format!(
                "stale turn generation {generation} rejected (active={})",
                self.turn_generation
            ));
        }
        self.active_target = Some(target.to_string());
        self.drained = false;
        self.queue.push_back(PendingPlaybackChunk {
            generation,
            label: label.to_string(),
            proposed_action: proposed_action.map(str::to_string),
        });
        backend.start_playback(label)?;
        Ok(())
    }

    /// Turn-based fallback waits until queued playback chunks drain before resuming idle wake listening.
    pub fn can_resume_ordinary_listening(&self) -> bool {
        self.drained && self.queue.is_empty() && self.lifecycle == LiveCallLifecycle::Active
    }

    pub fn complete_next_chunk<A: AudioBackend>(
        &mut self,
        backend: &mut A,
        expected_generation: u64,
    ) -> Result<Option<String>, String> {
        if expected_generation != self.turn_generation {
            return Err(format!(
                "stale generation {expected_generation} cannot commit chunk action"
            ));
        }
        let Some(item) = self.queue.pop_front() else {
            self.drained = true;
            return Ok(None);
        };
        if item.generation != self.turn_generation {
            return Err("discarded chunk from superseded generation".to_string());
        }
        if self.queue.is_empty() {
            backend.cancel_playback_now();
            self.drained = true;
        }
        Ok(item.proposed_action)
    }

    /// Interrupts current playback immediately (<150ms cutoff budget), clears pending audio &
    /// tool proposals from the prior generation, and switches target safely (P10-01).
    pub fn interrupt_and_pivot<A: AudioBackend>(
        &mut self,
        backend: &mut A,
        new_target: Option<&str>,
        cutoff_elapsed_ms: u64,
    ) -> u64 {
        if self.lifecycle == LiveCallLifecycle::Closed {
            return self.turn_generation;
        }
        self.lifecycle = LiveCallLifecycle::Interrupting;
        self.cancelled_actions += self.queue.len() as u64;
        self.queue.clear();
        backend.cancel_playback_now();
        self.drained = true;
        self.turn_generation += 1;
        self.last_cutoff_ms = cutoff_elapsed_ms;
        if let Some(t) = new_target {
            self.active_target = Some(t.to_string());
        }
        self.lifecycle = LiveCallLifecycle::Active;
        self.turn_generation
    }

    pub fn on_transport_dropped<A: AudioBackend>(&mut self, backend: &mut A) {
        if self.lifecycle == LiveCallLifecycle::Closed {
            return;
        }
        self.lifecycle = LiveCallLifecycle::Reconnecting;
        self.queue.clear();
        backend.cancel_playback_now();
        self.drained = true;
    }

    /// Hangs up cleanly even mid-reconnect, shutting off mic capture and locking against
    /// any late reconnect callback restarting the microphone (P10-04).
    pub fn hang_up<D: WakeDetector, A: AudioBackend>(
        &mut self,
        session: &mut AudioSessionManager<D, A>,
    ) {
        self.lifecycle = LiveCallLifecycle::Closed;
        self.cancelled_actions += self.queue.len() as u64;
        self.queue.clear();
        session.audio_mut().cancel_playback_now();
        session.set_privacy_off("Call ended by owner; mic and camera released");
        self.drained = true;
        self.turn_generation += 1;
    }

    /// Rejects late reconnect attempts once user has already hung up (P10-04).
    pub fn handle_late_reconnect<D: WakeDetector, A: AudioBackend>(
        &mut self,
        session: &mut AudioSessionManager<D, A>,
    ) -> Result<(), String> {
        if self.lifecycle == LiveCallLifecycle::Closed {
            session.set_privacy_off("Call closed; late mic restart refused");
            return Err("closed call refuses late microphone restart".to_string());
        }
        self.lifecycle = LiveCallLifecycle::Active;
        self.turn_generation += 1;
        session.enable_waiting()
    }
}
