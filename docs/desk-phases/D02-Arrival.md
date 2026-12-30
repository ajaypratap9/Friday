# D02 · Arrival and personality

[Master plan](../FRIDAY-Desk-Plan.md) · Requires D01

**Outcome** — FRIDAY greets a returning person once, stays quiet while they work and continues the correct conversation.

## Build

1. Use local presence detection with states Away, Possible arrival, Present and Possible departure. Start with 1.5 seconds stable presence and 30 seconds of sustained absence before another arrival. Tune from tests. An unavailable camera is unknown, never a departure.
2. Keep a single greeting ID per visit across display changes and camera reconnects. Suppress duplicate speech on unlock. After a restart during an existing visit, wait for a confirmed departure before a new automatic greeting.
3. Default to “Welcome back. Continue karein?” Offer optional local owner matching for an Ajay-specific greeting after setup. Keep any approved reference template encrypted locally, deletable and separate from project memory. No guest profiles. Never unlock, establish identity for access or grant permissions through a face match.
4. While locked, with uncertain identity, or with several people present, use generic speech. After normal unlock show private results on the personal display. Speak details only when requested. No interruptions during an active call, presentation, Do Not Disturb or quiet hours. Queue a silent card instead.
5. Connect the [voice card](../../clients/linux/scripts/friday_voice_card.py), actual audio playback and local Stop. Use the latest verified event to compose a short briefing. Fall back to a local generic greeting when offline. Do not invent pending tasks or progress.

## Pass or recover

Run 20 real approaches across normal and dim lighting. Aim for at least 18 correct greetings, zero repeats in a continuous 30-minute seated test and zero private details before unlock. Test leaning away, a friend entering, another face on a screen, a blocked lens and wake after true suspend. If identity is unreliable, keep the generic greeting.
