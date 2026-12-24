use std::sync::atomic::AtomicU64;
use std::sync::Arc;

use friday_linux::audio::playback::{AudioOutputRoute, LiveCallLifecycle, PlaybackController};
use friday_linux::audio::session::{AudioBackend, AudioSessionManager, MockAudioBackend};
use friday_linux::wake::detector::ScriptedWakeDetector;

#[test]
fn p10_01_interrupt_and_target_pivot_cancels_stale_audio_and_action() {
    let gen = Arc::new(AtomicU64::new(0));
    let mut sess = AudioSessionManager::new(
        ScriptedWakeDetector::default(),
        MockAudioBackend::default(),
        gen,
    );
    sess.set_network_online(true);
    sess.enable_waiting().expect("waiting");
    sess.manual_activate(100);

    let mut ctrl = PlaybackController::new();
    ctrl.activate();
    let gen1 = ctrl.turn_generation();
    ctrl.enqueue_reply_chunk(
        sess.audio_mut(),
        gen1,
        "presentation-reply.pcm",
        "Presentation",
        Some("open:Presentation"),
    )
    .expect("enqueue gen 1");
    assert!(sess.audio_mut().is_playing());
    assert!(!ctrl.can_resume_ordinary_listening());

    // User interrupts playback and switches target to BeUnwrapd within 12ms cutoff (<150ms gate).
    let gen2 = ctrl.interrupt_and_pivot(sess.audio_mut(), Some("BeUnwrapd"), 12);
    assert_eq!(gen2, gen1 + 1);
    assert!(!sess.audio_mut().is_playing());
    assert_eq!(ctrl.pending_chunk_count(), 0);
    assert_eq!(ctrl.active_target(), Some("BeUnwrapd"));
    assert_eq!(ctrl.cancelled_actions(), 1);
    assert!(ctrl.last_cutoff_ms() <= 150);

    // Late chunk or completion carrying gen 1 is blocked cleanly.
    assert!(ctrl
        .enqueue_reply_chunk(
            sess.audio_mut(),
            gen1,
            "late-chunk.pcm",
            "Presentation",
            Some("open:Presentation")
        )
        .is_err());
    assert!(ctrl.complete_next_chunk(sess.audio_mut(), gen1).is_err());

    // Gen 2 commits cleanly against BeUnwrapd.
    ctrl.enqueue_reply_chunk(
        sess.audio_mut(),
        gen2,
        "beunwrapd-reply.pcm",
        "BeUnwrapd",
        Some("preview:BeUnwrapd"),
    )
    .expect("enqueue gen 2");
    let committed = ctrl
        .complete_next_chunk(sess.audio_mut(), gen2)
        .expect("complete gen 2");
    assert_eq!(committed.as_deref(), Some("preview:BeUnwrapd"));
    assert!(ctrl.can_resume_ordinary_listening());
}

#[test]
fn p10_04_hang_up_during_reconnect_prevents_late_mic_restart() {
    let gen = Arc::new(AtomicU64::new(0));
    let mut sess = AudioSessionManager::new(
        ScriptedWakeDetector::default(),
        MockAudioBackend::default(),
        gen,
    );
    sess.set_network_online(true);
    sess.enable_waiting().expect("waiting");
    sess.manual_activate(200);
    assert!(sess.audio_mut().is_capturing());

    let mut ctrl = PlaybackController::new();
    ctrl.activate();
    ctrl.on_transport_dropped(sess.audio_mut());
    assert_eq!(ctrl.lifecycle(), LiveCallLifecycle::Reconnecting);

    // User hangs up before reconnect completes -> mic stops immediately.
    ctrl.hang_up(&mut sess);
    assert_eq!(ctrl.lifecycle(), LiveCallLifecycle::Closed);
    assert!(!sess.audio_mut().is_capturing());
    assert!(!sess.audio_mut().is_playing());

    // Late network reconnect arrives -> MUST refuse microphone restart!
    assert!(ctrl.handle_late_reconnect(&mut sess).is_err());
    assert!(!sess.audio_mut().is_capturing());
}

#[test]
fn bluetooth_route_switch_rechecks_aec_without_dropping_safety() {
    let mut ctrl = PlaybackController::new();
    ctrl.activate();
    assert_eq!(ctrl.route(), AudioOutputRoute::BuiltInSpeaker);
    assert!(ctrl.is_aec_enabled());

    ctrl.on_bluetooth_route_changed(AudioOutputRoute::BluetoothA2dp, true);
    assert_eq!(ctrl.route(), AudioOutputRoute::BluetoothA2dp);
    assert!(ctrl.is_aec_enabled());
    assert_eq!(ctrl.aec_verified_count(), 2);
}
