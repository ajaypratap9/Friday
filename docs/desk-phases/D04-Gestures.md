# D04 · Gesture preview

[Master plan](../FRIDAY-Desk-Plan.md) · Requires D01–D03

**Outcome** — A red cursor follows the index finger across FRIDAY's two canvases. No OS input is generated in this phase.

## Build

1. Benchmark a compatible local MediaPipe Hand Landmarker runtime. Start at 640×480 and 15–24 inference frames per second while active. Process the freshest frame only. Fall back to one hand and lower resolution if CPU is constrained.
2. Offer a five-target reach calibration, left/right hand selection and a mirrored camera preview. Draw raw and smoothed pointers during calibration. Keep the final red pointer stable near targets without a long smoothing delay.
3. Start in passive mode. Voice or a keyboard shortcut arms input. Bind it to one hand and one layout revision. Track pinch distance relative to palm width. Require a complete release before the next click. Use an initial 350 ms hold with movement for drag and an adjustable open-palm pause.
4. Give gesture-specific visual feedback for hover, press, drag, screen switch, zoom, pause and lost tracking. A two-hand mode must be deliberately selected in the model viewer. Ignore unrelated hands.
5. If the active tracking result goes stale, cancel the gesture. Start with a 250 ms timeout and validate it on hardware. No delayed gesture replay. Return to low-rate detection after inactivity.

## Pass or recover

Use a practice board of 40-pixel targets on both screens. Aim for at least 45 correct selections in 50 attempts, no duplicate clicks and p95 motion-to-pointer latency under 150 ms measured on the laptop. Test 30 minutes of ordinary talking, typing and drinking water while unarmed. Expect zero actions. If tracking is weak, offer re-calibration and keyboard fallback. Keep all native input disabled until this passes.
