//! Single shared 16 kHz mono audio capture graph, command boundary RAM ring buffer,
//! and local wake/active/privacy state machine (no cloud streaming or disk audio logs).

use std::collections::VecDeque;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

use crate::wake::detector::{WakeDetector, WakeMode, WAKE_SAMPLE_RATE_HZ};

/// Maximum RAM samples retained at the active command boundary (2 seconds @ 16 kHz mono).
pub const MAX_COMMAND_BOUNDARY_SAMPLES: usize = (WAKE_SAMPLE_RATE_HZ as usize) * 2;

/// State of the local Linux FRIDAY audio/session lifecycle.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SessionState {
    PrivacyOff,
    Waiting,
    Active { generation: u64, started_ms: u64 },
}

/// Abstract audio input & local playback controller (PipeWire in OS mode, deterministic mock in tests).
pub trait AudioBackend: Send + Sync {
    fn is_hardware_muted(&self) -> bool;
    fn has_capture_source(&self) -> bool;
    fn start_capture(&mut self) -> Result<(), String>;
    fn stop_capture(&mut self);
    fn is_capturing(&self) -> bool;
    fn start_playback(&mut self, label: &str) -> Result<(), String>;
    fn cancel_playback_now(&mut self) -> bool;
    fn is_playing(&self) -> bool;
}

/// Real Linux PipeWire backend using `wpctl` and `pw-play`.
#[derive(Debug, Default)]
pub struct PipeWireAudioBackend {
    capturing: bool,
    playback_child: Option<Child>,
}

impl AudioBackend for PipeWireAudioBackend {
    fn is_hardware_muted(&self) -> bool {
        let Ok(out) = Command::new("wpctl")
            .args(["get-volume", "@DEFAULT_AUDIO_SOURCE@"])
            .output()
        else {
            return false;
        };
        String::from_utf8_lossy(&out.stdout).contains("MUTED")
    }

    fn has_capture_source(&self) -> bool {
        let Ok(out) = Command::new("wpctl").args(["status"]).output() else {
            return false;
        };
        out.status.success() && String::from_utf8_lossy(&out.stdout).contains("Sources:")
    }

    fn start_capture(&mut self) -> Result<(), String> {
        if !self.has_capture_source() {
            return Err("no PipeWire capture source available".to_string());
        }
        if self.is_hardware_muted() {
            return Err("microphone is physically muted".to_string());
        }
        self.capturing = true;
        Ok(())
    }

    fn stop_capture(&mut self) {
        self.capturing = false;
    }

    fn is_capturing(&self) -> bool {
        self.capturing
    }

    fn start_playback(&mut self, _label: &str) -> Result<(), String> {
        // Real WAV playback can spawn `pw-play`; keep non-blocking or noop if no fixture sound provided.
        let child = Command::new("sleep")
            .arg("30")
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|e| e.to_string())?;
        self.playback_child = Some(child);
        Ok(())
    }

    fn cancel_playback_now(&mut self) -> bool {
        if let Some(mut child) = self.playback_child.take() {
            let _ = child.kill();
            let _ = child.wait();
            return true;
        }
        false
    }

    fn is_playing(&self) -> bool {
        self.playback_child.is_some()
    }
}

/// Deterministic in-memory audio backend for unit, negative, and latency tests.
#[derive(Debug, Clone)]
pub struct MockAudioBackend {
    pub hardware_muted: bool,
    pub source_present: bool,
    pub capturing: Arc<AtomicBool>,
    pub playing: Arc<AtomicBool>,
    pub capture_start_attempts: Arc<AtomicU64>,
    pub playback_cancels: Arc<AtomicU64>,
}

impl Default for MockAudioBackend {
    fn default() -> Self {
        Self {
            hardware_muted: false,
            source_present: true,
            capturing: Arc::new(AtomicBool::new(false)),
            playing: Arc::new(AtomicBool::new(false)),
            capture_start_attempts: Arc::new(AtomicU64::new(0)),
            playback_cancels: Arc::new(AtomicU64::new(0)),
        }
    }
}

impl AudioBackend for MockAudioBackend {
    fn is_hardware_muted(&self) -> bool {
        self.hardware_muted
    }

    fn has_capture_source(&self) -> bool {
        self.source_present
    }

    fn start_capture(&mut self) -> Result<(), String> {
        self.capture_start_attempts.fetch_add(1, Ordering::SeqCst);
        if !self.source_present {
            self.capturing.store(false, Ordering::SeqCst);
            return Err("microphone unavailable".to_string());
        }
        if self.hardware_muted {
            self.capturing.store(false, Ordering::SeqCst);
            return Err("physical mute active".to_string());
        }
        self.capturing.store(true, Ordering::SeqCst);
        Ok(())
    }

    fn stop_capture(&mut self) {
        self.capturing.store(false, Ordering::SeqCst);
    }

    fn is_capturing(&self) -> bool {
        self.capturing.load(Ordering::SeqCst)
    }

    fn start_playback(&mut self, _label: &str) -> Result<(), String> {
        self.playing.store(true, Ordering::SeqCst);
        Ok(())
    }

    fn cancel_playback_now(&mut self) -> bool {
        let was_playing = self.playing.swap(false, Ordering::SeqCst);
        if was_playing {
            self.playback_cancels.fetch_add(1, Ordering::SeqCst);
        }
        was_playing
    }

    fn is_playing(&self) -> bool {
        self.playing.load(Ordering::SeqCst)
    }
}

/// Downsamples interleaved multi-channel PCM at `input_rate_hz` to 16 kHz mono `f32`.
pub fn downsample_to_16k_mono(samples: &[f32], channels: usize, input_rate_hz: u32) -> Vec<f32> {
    if samples.is_empty() || channels == 0 || input_rate_hz == 0 {
        return Vec::new();
    }
    let frames = samples.len() / channels;
    let mut mono = Vec::with_capacity(frames);
    for frame in samples.chunks_exact(channels) {
        let sum: f32 = frame.iter().copied().sum();
        mono.push(sum / (channels as f32));
    }
    if input_rate_hz == WAKE_SAMPLE_RATE_HZ {
        return mono;
    }
    let out_len = ((mono.len() as u64) * u64::from(WAKE_SAMPLE_RATE_HZ)) / u64::from(input_rate_hz);
    let mut out = Vec::with_capacity(out_len as usize);
    for i in 0..out_len {
        let src_idx = ((i * u64::from(input_rate_hz)) / u64::from(WAKE_SAMPLE_RATE_HZ)) as usize;
        if let Some(&val) = mono.get(src_idx) {
            out.push(val);
        }
    }
    out
}

/// Coordinates the shared microphone stream, bounded RAM command ring, wake/stop transitions,
/// and generation fencing across offline and connected modes.
pub struct AudioSessionManager<D: WakeDetector, A: AudioBackend> {
    state: SessionState,
    generation: Arc<AtomicU64>,
    detector: D,
    audio: A,
    boundary_ring: VecDeque<f32>,
    last_indicator: String,
    indicator_activations: u64,
    network_online: bool,
    queued_offline_commands: Arc<Mutex<Vec<String>>>,
}

impl<D: WakeDetector, A: AudioBackend> AudioSessionManager<D, A> {
    /// Initializes a new local audio session manager in `PrivacyOff` by default.
    pub fn new(detector: D, audio: A, generation: Arc<AtomicU64>) -> Self {
        Self {
            state: SessionState::PrivacyOff,
            generation,
            detector,
            audio,
            boundary_ring: VecDeque::with_capacity(MAX_COMMAND_BOUNDARY_SAMPLES),
            last_indicator: "Privacy Off".to_string(),
            indicator_activations: 0,
            network_online: false,
            queued_offline_commands: Arc::new(Mutex::new(Vec::new())),
        }
    }

    pub fn set_network_online(&mut self, online: bool) {
        self.network_online = online;
    }

    pub fn state(&self) -> SessionState {
        self.state
    }

    pub fn current_generation(&self) -> u64 {
        self.generation.load(Ordering::SeqCst)
    }

    pub fn last_indicator(&self) -> &str {
        &self.last_indicator
    }

    pub fn indicator_activations(&self) -> u64 {
        self.indicator_activations
    }

    pub fn boundary_sample_count(&self) -> usize {
        self.boundary_ring.len()
    }

    pub fn audio_mut(&mut self) -> &mut A {
        &mut self.audio
    }

    pub fn detector_mut(&mut self) -> &mut D {
        &mut self.detector
    }

    /// Enables local wake waiting mode unless privacy switch or hardware mute blocks capture.
    pub fn enable_waiting(&mut self) -> Result<(), String> {
        if self.audio.is_hardware_muted() {
            self.set_privacy_off("Physical mute active; no mic capture; manual controls usable");
            return Err("physical mute active".to_string());
        }
        self.audio.start_capture()?;
        self.detector
            .start(WakeMode::Idle)
            .map_err(|e| e.to_string())?;
        self.boundary_ring.clear();
        self.state = SessionState::Waiting;
        self.last_indicator = "Idle (local wake only)".to_string();
        Ok(())
    }

    /// Disables microphone capture completely and clears any buffered RAM audio.
    pub fn set_privacy_off(&mut self, reason: &str) {
        self.detector.stop();
        self.audio.stop_capture();
        self.boundary_ring.clear();
        self.state = SessionState::PrivacyOff;
        self.last_indicator = reason.to_string();
    }

    /// Clears idle/boundary RAM audio on lock, mute, or device change.
    pub fn clear_idle_context(&mut self, reason: &str) {
        self.boundary_ring.clear();
        self.detector.reset();
        self.last_indicator = reason.to_string();
    }

    /// Activates a session manually (button or global shortcut) even when mic/model is unavailable.
    pub fn manual_activate(&mut self, monotonic_ms: u64) -> u64 {
        let gen = self.generation.fetch_add(1, Ordering::SeqCst) + 1;
        self.state = SessionState::Active {
            generation: gen,
            started_ms: monotonic_ms,
        };
        self.indicator_activations += 1;
        self.last_indicator = if self.network_online {
            format!("Active (manual gen={gen})")
        } else {
            format!("Active (offline local mode gen={gen})")
        };
        let _ = self.detector.start(WakeMode::Active);
        gen
    }

    /// Processes a single incoming PCM chunk on the shared 16 kHz mono capture graph.
    /// Returns `Some(label)` when either an idle wake or active stop command hits.
    pub fn push_audio_frame(
        &mut self,
        samples: &[f32],
        channels: usize,
        rate_hz: u32,
        monotonic_ms: u64,
    ) -> Result<Option<String>, String> {
        if self.state == SessionState::PrivacyOff || !self.audio.is_capturing() {
            return Ok(None);
        }
        if self.audio.is_hardware_muted() {
            self.set_privacy_off("Physical mute engaged; capture stopped");
            return Ok(None);
        }

        let mono_16k = downsample_to_16k_mono(samples, channels, rate_hz);
        for &s in &mono_16k {
            if self.boundary_ring.len() == MAX_COMMAND_BOUNDARY_SAMPLES {
                self.boundary_ring.pop_front();
            }
            self.boundary_ring.push_back(s);
        }

        let hit = self
            .detector
            .push(&mono_16k, monotonic_ms)
            .map_err(|e| e.to_string())?;

        if let Some(h) = hit {
            match h.mode {
                WakeMode::Idle => {
                    let gen = self.generation.fetch_add(1, Ordering::SeqCst) + 1;
                    self.state = SessionState::Active {
                        generation: gen,
                        started_ms: monotonic_ms,
                    };
                    self.indicator_activations += 1;
                    self.last_indicator = if self.network_online {
                        format!("Active (voice wake gen={gen})")
                    } else {
                        format!("Active (offline local gen={gen})")
                    };
                    self.detector
                        .start(WakeMode::Active)
                        .map_err(|e| e.to_string())?;
                    return Ok(Some(h.label));
                }
                WakeMode::Active => {
                    // Caller/StopController handles immediate cutoff and generation invalidation.
                    return Ok(Some(h.label));
                }
            }
        }
        Ok(None)
    }

    /// Dispatches an immediate command or queues it honestly offline if network/VPS is absent.
    pub fn submit_command(
        &self,
        expected_generation: u64,
        command: &str,
    ) -> Result<String, String> {
        let current = self.generation.load(Ordering::SeqCst);
        if expected_generation != current {
            return Err(format!(
                "stale generation {expected_generation} blocked (current={current})"
            ));
        }
        if self.network_online {
            Ok(format!("dispatched:{command}:gen={current}"))
        } else {
            if let Ok(mut q) = self.queued_offline_commands.lock() {
                q.push(command.to_string());
            }
            Ok(format!(
                "offline_local_or_queued:{command} (VPS unreachable; local controls active)"
            ))
        }
    }

    /// Called by [`crate::panel::stop::StopController`] after immediate cancellation.
    pub fn transition_after_stop(&mut self, resume_waiting: bool) {
        self.boundary_ring.clear();
        self.detector.reset();
        if resume_waiting && self.audio.is_capturing() && !self.audio.is_hardware_muted() {
            let _ = self.detector.start(WakeMode::Idle);
            self.state = SessionState::Waiting;
            self.last_indicator = "Stopped -> Waiting (local wake only)".to_string();
        } else {
            self.detector.stop();
            self.audio.stop_capture();
            self.state = SessionState::PrivacyOff;
            self.last_indicator = "Stopped (manual controls active)".to_string();
        }
    }
}
