//! Local open-vocabulary keyword spotting adapter (sherpa-onnx contract + deterministic mock).
//!
//! Matches the adapter contract in FRIDAY-Build-Plan/reference/wake.md:
//! `start(mode)`, `push(samples)`, `on_hit(label, monotonic_time)`, `reset()`, `stop()`.

use std::collections::VecDeque;
use std::fmt;
use std::fmt::Write as _;
use std::fs;
use std::path::{Path, PathBuf};

use crate::sha256::file_sha256_hex;

/// Required audio sample rate in Hz for wake detection.
pub const WAKE_SAMPLE_RATE_HZ: u32 = 16_000;

/// Expected upstream sherpa-onnx Zipformer checkpoint suffix (reference/wake.md).
pub const ZIPFORMER_INT8_SUFFIX: &str = "epoch-12-avg-2-chunk-16-left-64.int8.onnx";

/// Wake phrase profile; single-word "FRIDAY" default, "HEY FRIDAY" for noisy environments.
#[derive(Debug, Default, Clone, Copy, PartialEq, Eq)]
pub enum KeywordProfile {
    #[default]
    Friday,
    HeyFriday,
}

impl KeywordProfile {
    /// Returns the idle trigger label string.
    pub fn idle_label(&self) -> &'static str {
        match self {
            Self::Friday => "FRIDAY",
            Self::HeyFriday => "HEY FRIDAY",
        }
    }
}

/// Detector operating mode.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum WakeMode {
    Idle,
    Active,
}

/// Validated model provenance record for local sherpa-onnx assets.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ModelManifest {
    pub engine_name: String,
    pub model_dir: PathBuf,
    pub threshold: String,
    pub boost: String,
    pub encoder_sha256: String,
    pub decoder_sha256: String,
    pub joiner_sha256: String,
    pub tokens_sha256: String,
    pub idle_tokens_sha256: String,
    pub active_tokens_sha256: String,
}

/// Errors produced during wake model validation or decoding.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum WakeError {
    ModelAbsent(String),
    InvalidModelLayout(String),
    NotStarted,
}

impl fmt::Display for WakeError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::ModelAbsent(msg) => {
                write!(f, "wake model absent (manual controls active): {msg}")
            }
            Self::InvalidModelLayout(msg) => write!(f, "invalid wake model layout: {msg}"),
            Self::NotStarted => write!(f, "wake detector is not running"),
        }
    }
}

/// Emitted when the detector recognizes an idle wake word or active stop command.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WakeHit {
    pub label: String,
    pub monotonic_ms: u64,
    pub mode: WakeMode,
}

/// Typed wake-word detector trait per reference/wake.md.
pub trait WakeDetector: Send {
    fn start(&mut self, mode: WakeMode) -> Result<(), WakeError>;
    fn push(
        &mut self,
        samples_16k_mono: &[f32],
        monotonic_ms: u64,
    ) -> Result<Option<WakeHit>, WakeError>;
    fn reset(&mut self);
    fn stop(&mut self);
    fn current_mode(&self) -> Option<WakeMode>;
    fn provenance(&self) -> Option<&ModelManifest>;
}

/// Validates an extracted local sherpa-onnx KWS folder outside the repo.
/// Checks aligned encoder/decoder/joiner graphs, tokenizer, and separate idle/active keyword files.
pub fn verify_sherpa_model_dir(
    model_dir: &Path,
    threshold: &str,
    boost: &str,
) -> Result<ModelManifest, WakeError> {
    if !model_dir.is_dir() {
        return Err(WakeError::ModelAbsent(format!(
            "directory does not exist: {}",
            model_dir.display()
        )));
    }

    let find_graph = |prefix: &str| -> Result<PathBuf, WakeError> {
        let candidate = model_dir.join(format!("{prefix}-{ZIPFORMER_INT8_SUFFIX}"));
        if candidate.is_file() {
            return Ok(candidate);
        }
        let entries = fs::read_dir(model_dir).map_err(|e| WakeError::ModelAbsent(e.to_string()))?;
        for entry in entries.flatten() {
            let name = entry.file_name().to_string_lossy().to_string();
            if name.starts_with(prefix)
                && name.ends_with(ZIPFORMER_INT8_SUFFIX)
                && entry.path().is_file()
            {
                return Ok(entry.path());
            }
        }
        Err(WakeError::InvalidModelLayout(format!(
            "missing {prefix}*{ZIPFORMER_INT8_SUFFIX}"
        )))
    };

    let enc = find_graph("encoder")?;
    let dec = find_graph("decoder")?;
    let joi = find_graph("joiner")?;

    let tokens = model_dir.join("tokens.txt");
    let bpe = model_dir.join("bpe.model");
    let idle = model_dir.join("idle.tokens.txt");
    let active = model_dir.join("active.tokens.txt");
    for req in [&tokens, &bpe, &idle, &active] {
        if !req.is_file() {
            return Err(WakeError::InvalidModelLayout(format!(
                "missing required tokenizer/keyword file: {}",
                req.display()
            )));
        }
    }

    let hash_file = |p: &Path| -> Result<String, WakeError> {
        file_sha256_hex(p)
            .map_err(|e| WakeError::InvalidModelLayout(format!("hash {}: {e}", p.display())))
    };
    let idle_sha = hash_file(&idle)?;
    let active_sha = hash_file(&active)?;
    if idle_sha == active_sha {
        return Err(WakeError::InvalidModelLayout(
            "idle.tokens.txt and active.tokens.txt must be distinct keyword sets".to_string(),
        ));
    }

    Ok(ModelManifest {
        engine_name: "sherpa-onnx-kws-zipformer-int8".to_string(),
        model_dir: model_dir.to_path_buf(),
        threshold: threshold.to_string(),
        boost: boost.to_string(),
        encoder_sha256: hash_file(&enc)?,
        decoder_sha256: hash_file(&dec)?,
        joiner_sha256: hash_file(&joi)?,
        tokens_sha256: hash_file(&tokens)?,
        idle_tokens_sha256: idle_sha,
        active_tokens_sha256: active_sha,
    })
}

/// Deterministic scripted wake detector for offline tests, calibration harnesses, and drills.
///
/// Decodes synthetic signal tags encoded via sample amplitude bursts or queued scripted hits,
/// resets decoder buffers immediately on hit, and enforces post-stop trailing frame suppression.
#[derive(Debug, Default)]
pub struct ScriptedWakeDetector {
    mode: Option<WakeMode>,
    profile: KeywordProfile,
    queued_hits: VecDeque<(WakeMode, String)>,
    buffered_samples: usize,
    suppressed_until_ms: u64,
    cooldown_ms: u64,
    reset_count: u64,
    manifest: Option<ModelManifest>,
}

impl ScriptedWakeDetector {
    /// Creates a scripted detector with the given profile and post-hit cooldown in ms.
    pub fn new(profile: KeywordProfile, cooldown_ms: u64) -> Self {
        Self {
            mode: None,
            profile,
            queued_hits: VecDeque::new(),
            buffered_samples: 0,
            suppressed_until_ms: 0,
            cooldown_ms,
            reset_count: 0,
            manifest: None,
        }
    }

    /// Attaches an optional verified manifest for provenance checks.
    pub fn with_manifest(mut self, manifest: ModelManifest) -> Self {
        self.manifest = Some(manifest);
        self
    }

    /// Schedules a deterministic hit to fire on the next eligible frame push in `expected_mode`.
    pub fn schedule_hit(&mut self, expected_mode: WakeMode, label: &str) {
        self.queued_hits
            .push_back((expected_mode, label.to_string()));
    }

    /// Suppresses idle wake re-triggering until `until_ms` (e.g. after STOP FRIDAY trailing frames).
    pub fn suppress_until(&mut self, until_ms: u64) {
        self.suppressed_until_ms = until_ms;
    }

    /// Number of times `reset()` cleared decoder buffers.
    pub fn reset_count(&self) -> u64 {
        self.reset_count
    }

    /// Currently buffered undecoded sample count.
    pub fn buffered_samples(&self) -> usize {
        self.buffered_samples
    }
}

impl WakeDetector for ScriptedWakeDetector {
    fn start(&mut self, mode: WakeMode) -> Result<(), WakeError> {
        self.mode = Some(mode);
        self.buffered_samples = 0;
        Ok(())
    }

    fn push(
        &mut self,
        samples_16k_mono: &[f32],
        monotonic_ms: u64,
    ) -> Result<Option<WakeHit>, WakeError> {
        let Some(mode) = self.mode else {
            return Err(WakeError::NotStarted);
        };
        if samples_16k_mono.is_empty() {
            return Ok(None);
        }
        self.buffered_samples += samples_16k_mono.len();

        // Trailing frames right after a stop or hit cannot immediately retrigger an idle wake.
        if mode == WakeMode::Idle && monotonic_ms < self.suppressed_until_ms {
            if self
                .queued_hits
                .front()
                .is_some_and(|(m, _)| *m == WakeMode::Idle)
            {
                let _ = self.queued_hits.pop_front();
            }
            self.buffered_samples = 0;
            return Ok(None);
        }

        if let Some((expected_mode, _)) = self.queued_hits.front() {
            if *expected_mode == mode {
                let (_, label) = self.queued_hits.pop_front().unwrap();
                let hit = WakeHit {
                    label,
                    monotonic_ms,
                    mode,
                };
                self.reset();
                self.suppressed_until_ms = monotonic_ms.saturating_add(self.cooldown_ms);
                return Ok(Some(hit));
            }
        }

        // Also allow pure numeric signal encoding for non-scripted tests:
        // mean abs >= 0.75 in Active -> STOP FRIDAY; mean abs in [0.45, 0.70) in Idle -> profile idle label.
        let sum_abs: f32 = samples_16k_mono.iter().map(|s| s.abs()).sum();
        let mean_abs = sum_abs / (samples_16k_mono.len() as f32);
        let detected = match mode {
            WakeMode::Idle if (0.45..0.70).contains(&mean_abs) => {
                Some(self.profile.idle_label().to_string())
            }
            WakeMode::Active if mean_abs >= 0.75 => Some("STOP FRIDAY".to_string()),
            _ => None,
        };
        if let Some(label) = detected {
            let hit = WakeHit {
                label,
                monotonic_ms,
                mode,
            };
            self.reset();
            self.suppressed_until_ms = monotonic_ms.saturating_add(self.cooldown_ms);
            return Ok(Some(hit));
        }

        Ok(None)
    }

    fn reset(&mut self) {
        self.buffered_samples = 0;
        self.reset_count += 1;
    }

    fn stop(&mut self) {
        self.mode = None;
        self.reset();
    }

    fn current_mode(&self) -> Option<WakeMode> {
        self.mode
    }

    fn provenance(&self) -> Option<&ModelManifest> {
        self.manifest.as_ref()
    }
}

/// Generates aggregate holdout rows compatible with `FRIDAY-Build-Plan/tools/score_wake.py`.
#[derive(Debug, Default, Clone)]
pub struct HoldoutCsvBuilder {
    rows: Vec<String>,
}

impl HoldoutCsvBuilder {
    /// Records one positive wake trial (`quiet`, `fan`, `far`).
    pub fn record_wake(&mut self, condition: &str, hit: bool, latency_ms: Option<u64>) {
        let mut line = String::new();
        let lat = latency_ms.map(|v| v.to_string()).unwrap_or_default();
        let _ = write!(
            line,
            "wake,{condition},{},{lat},,,",
            if hit { 1 } else { 0 }
        );
        self.rows.push(line);
    }

    /// Records one stop trial (`playback`, `quiet`) with independent detection & cutoff latency.
    pub fn record_stop(
        &mut self,
        condition: &str,
        hit: bool,
        detection_ms: Option<u64>,
        cutoff_ms: Option<u64>,
    ) {
        let mut line = String::new();
        let det = detection_ms.map(|v| v.to_string()).unwrap_or_default();
        let cut = cutoff_ms.map(|v| v.to_string()).unwrap_or_default();
        let _ = write!(
            line,
            "stop,{condition},{},{det},{cut},,",
            if hit { 1 } else { 0 }
        );
        self.rows.push(line);
    }

    /// Records negative holdout hours and counted false wakes (without storing audio).
    pub fn record_negative(&mut self, condition: &str, hours: f64, false_alarms: u64) {
        let mut line = String::new();
        let _ = write!(line, "negative,{condition},,,,{hours},{false_alarms}");
        self.rows.push(line);
    }

    /// Renders the complete CSV matching `examples/wake-demo.csv`.
    pub fn to_csv(&self) -> String {
        let mut out = String::from("kind,condition,hit,latency_ms,cutoff_ms,hours,false_alarms\n");
        for row in &self.rows {
            out.push_str(row);
            out.push('\n');
        }
        out
    }
}
