//! Phase 5 acceptance, negative, and audio/wake/stop tests (P05-01 through P05-04).

use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;
use std::time::{SystemTime, UNIX_EPOCH};

use friday_linux::audio::session::{
    downsample_to_16k_mono, AudioBackend, AudioSessionManager, MockAudioBackend,
    PipeWireAudioBackend, SessionState,
};
use friday_linux::panel::stop::{
    check_gnome_shortcut_conflicts, InputFence, StopController, StopTrigger, DEFAULT_STOP_SHORTCUT,
};
use friday_linux::wake::detector::{
    verify_sherpa_model_dir, HoldoutCsvBuilder, KeywordProfile, ScriptedWakeDetector, WakeDetector,
    WakeError, WakeMode, ZIPFORMER_INT8_SUFFIX,
};

fn temp_dir(tag: &str) -> PathBuf {
    let nanos = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(0);
    let p = std::env::temp_dir().join(format!("friday-p5-{tag}-{nanos}"));
    fs::create_dir_all(&p).expect("create temp dir");
    p
}

#[test]
fn p05_01_offline_laptop_friday_wake_triggers_one_indicator_and_honest_offline_state() {
    let gen = Arc::new(AtomicU64::new(0));
    let mut det = ScriptedWakeDetector::new(KeywordProfile::Friday, 1200);
    det.schedule_hit(WakeMode::Idle, "FRIDAY");

    let audio = MockAudioBackend::default();
    let mut mgr = AudioSessionManager::new(det, audio, Arc::clone(&gen));
    mgr.set_network_online(false);
    mgr.enable_waiting().expect("enable waiting");

    // Push 16 kHz mono frame -> triggers single wake indicator & transitions to Active.
    let frame = vec![0.1f32; 1600];
    let hit = mgr
        .push_audio_frame(&frame, 1, 16_000, 1_000)
        .expect("push");
    assert_eq!(hit.as_deref(), Some("FRIDAY"));
    assert_eq!(mgr.indicator_activations(), 1);
    assert!(matches!(
        mgr.state(),
        SessionState::Active { generation: 1, .. }
    ));
    assert!(mgr.last_indicator().contains("offline local"));

    let outcome = mgr
        .submit_command(1, "workspace.open_sample")
        .expect("offline command handled");
    assert!(outcome.contains("offline_local_or_queued"));
}

#[test]
fn p05_02_stop_friday_during_playback_cancels_audio_and_blocks_stale_actions() {
    let gen = Arc::new(AtomicU64::new(0));
    let fence = InputFence::default();
    let stop_ctrl = StopController::new(Arc::clone(&gen), fence.clone());

    let mut det = ScriptedWakeDetector::new(KeywordProfile::Friday, 1200);
    det.schedule_hit(WakeMode::Idle, "FRIDAY");
    det.schedule_hit(WakeMode::Active, "STOP FRIDAY");

    let audio = MockAudioBackend::default();
    let playback_cancels = Arc::clone(&audio.playback_cancels);
    let mut mgr = AudioSessionManager::new(det, audio, Arc::clone(&gen));
    mgr.set_network_online(false);
    mgr.enable_waiting().expect("waiting");

    // Wake and start active playback + simulated held key.
    let _ = mgr
        .push_audio_frame(&vec![0.1f32; 1600], 1, 16_000, 200)
        .unwrap();
    let active_gen = mgr.current_generation();
    mgr.audio_mut().start_playback("tts-reply").unwrap();
    assert!(mgr.audio_mut().is_playing());
    fence.record_key_down("KEY_SHIFT");

    // Say "Stop Friday" while speaker playback is active.
    let stop_hit = mgr
        .push_audio_frame(&vec![0.1f32; 1600], 1, 16_000, 600)
        .unwrap();
    assert_eq!(stop_hit.as_deref(), Some("STOP FRIDAY"));

    let receipt = stop_ctrl.trigger_stop(StopTrigger::VoiceStopFriday, &mut mgr, true);
    assert!(receipt.playback_cancelled);
    assert_eq!(playback_cancels.load(Ordering::SeqCst), 1);
    assert!(!mgr.audio_mut().is_playing());
    assert_eq!(receipt.held_keys_released, 1);
    assert_eq!(fence.held_count(), 0);
    assert!(receipt.cutoff_us < 150_000); // Well below 150 ms local cutoff target

    // Stale action from pre-stop generation MUST be blocked.
    assert!(!stop_ctrl.allow_action_for_generation(active_gen));
    assert!(mgr.submit_command(active_gen, "late.mouse.click").is_err());

    // Trailing audio frames immediately following "Stop Friday" must NOT restart session.
    let trailing_hit = mgr
        .push_audio_frame(&vec![0.55f32; 1600], 1, 16_000, 700)
        .unwrap();
    assert!(trailing_hit.is_none());
    assert_eq!(mgr.state(), SessionState::Waiting);
}

#[test]
fn p05_03_weekday_negative_material_and_noisy_hey_friday_profile() {
    let mut det = ScriptedWakeDetector::new(KeywordProfile::HeyFriday, 1200);
    det.start(WakeMode::Idle).unwrap();

    // Simulate benign weekday conversation below trigger band -> 0 false wakes.
    let mut csv = HoldoutCsvBuilder::default();
    let mut false_wakes = 0u64;
    for ms in (0..10_000).step_by(500) {
        let benign = vec![0.12f32; 800];
        if det.push(&benign, ms).unwrap().is_some() {
            false_wakes += 1;
        }
    }
    assert_eq!(false_wakes, 0);
    csv.record_negative("weekday_office", 72.0, false_wakes);

    // Noisy Hey Friday hit -> emits "HEY FRIDAY" label.
    let trigger = vec![0.55f32; 1600];
    let hit = det.push(&trigger, 12_000).unwrap().expect("hey friday hit");
    assert_eq!(hit.label, "HEY FRIDAY");
    csv.record_wake("fan", true, Some(410));
    csv.record_stop("playback", true, Some(340), Some(42));

    let rendered = csv.to_csv();
    assert!(rendered.starts_with("kind,condition,hit,latency_ms,cutoff_ms,hours,false_alarms\n"));
    assert!(rendered.contains("negative,weekday_office,,,,72,0"));
}

#[test]
fn p05_04_physical_mute_blocks_capture_while_manual_controls_remain_usable() {
    let gen = Arc::new(AtomicU64::new(0));
    let det = ScriptedWakeDetector::new(KeywordProfile::Friday, 1200);
    let audio = MockAudioBackend {
        hardware_muted: true,
        ..Default::default()
    };
    let attempts = Arc::clone(&audio.capture_start_attempts);
    let mut mgr = AudioSessionManager::new(det, audio, Arc::clone(&gen));

    // Attempt voice waiting while physically muted -> refused without capturing mic.
    assert!(mgr.enable_waiting().is_err());
    assert_eq!(attempts.load(Ordering::SeqCst), 0);
    assert!(!mgr.audio_mut().is_capturing());
    assert_eq!(mgr.state(), SessionState::PrivacyOff);

    // Manual button / panel activation and command execution remain usable.
    let manual_gen = mgr.manual_activate(5_000);
    assert!(mgr
        .submit_command(manual_gen, "workspace.open_sample")
        .is_ok());

    // Independent manual Stop also works while muted and offline.
    let stop_ctrl = StopController::new(Arc::clone(&gen), InputFence::default());
    let receipt = stop_ctrl.trigger_stop(StopTrigger::PanelButton, &mut mgr, false);
    assert!(!stop_ctrl.allow_action_for_generation(manual_gen));
    assert_eq!(receipt.new_generation, manual_gen + 1);
}

#[test]
fn downsample_48k_stereo_and_sherpa_model_manifest_verification() {
    // 48 kHz stereo -> 16 kHz mono (factor 3 downsampling across 2 channels).
    let input = vec![
        0.2f32, 0.4, 0.2, 0.4, 0.2, 0.4, 0.8, 0.8, 0.8, 0.8, 0.8, 0.8,
    ];
    let mono16 = downsample_to_16k_mono(&input, 2, 48_000);
    assert_eq!(mono16.len(), 2);
    assert!((mono16[0] - 0.3).abs() < 1e-5);
    assert!((mono16[1] - 0.8).abs() < 1e-5);

    // Missing model folder fails closed with ModelAbsent (never panics).
    let missing = temp_dir("missing-model").join("nope");
    assert!(matches!(
        verify_sherpa_model_dir(&missing, "0.35", "1.5"),
        Err(WakeError::ModelAbsent(_))
    ));

    // Aligned model files + distinct idle/active tokens verify SHA-256 digests cleanly.
    let model_dir = temp_dir("valid-sherpa");
    for prefix in ["encoder", "decoder", "joiner"] {
        fs::write(
            model_dir.join(format!("{prefix}-{ZIPFORMER_INT8_SUFFIX}")),
            b"onnx",
        )
        .unwrap();
    }
    fs::write(model_dir.join("tokens.txt"), b"tok").unwrap();
    fs::write(model_dir.join("bpe.model"), b"bpe").unwrap();
    fs::write(model_dir.join("idle.tokens.txt"), b"F R I D A Y\n").unwrap();
    fs::write(
        model_dir.join("active.tokens.txt"),
        b"S T O P F R I D A Y\n",
    )
    .unwrap();

    let manifest = verify_sherpa_model_dir(&model_dir, "0.35", "1.5").expect("valid manifest");
    assert_eq!(manifest.encoder_sha256.len(), 64);
    assert_ne!(manifest.idle_tokens_sha256, manifest.active_tokens_sha256);

    // Verify real host PipeWire & shortcut conflict check do not crash.
    let _ = PipeWireAudioBackend::default().has_capture_source();
    let _ = check_gnome_shortcut_conflicts(DEFAULT_STOP_SHORTCUT);

    let _ = fs::remove_dir_all(model_dir);
    let _ = fs::remove_dir_all(missing.parent().unwrap());
}
