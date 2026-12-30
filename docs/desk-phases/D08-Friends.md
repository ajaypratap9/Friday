# D08 · Friends, calls and companion devices

[Master plan](../FRIDAY-Desk-Plan.md) · Requires D06. Join D07 for creative and game demos.

[Implementation, setup and hardware checks](../evidence-D08.md)

**Outcome** — The desk works alone. Friends can join a shared surface without seeing private projects or needing access to the laptop.

## Build

1. Start the local admin web dashboard at sign-in. Show the actual screens, camera mode, connected devices, permissions, jobs, approvals, calls and optional live map. The VPS continues eligible jobs when the desk sleeps. A sleeping laptop is unavailable for desktop work.
2. Retain Android Admin and Team roles. Remove contacts, gallery browsing and third-party message feeds throughout both clients and backend. Keep FRIDAY chat, notifications and selected attachments. Only show actively shared location with age, accuracy, stop and expiry.
3. Deliver expiring Android call invites via Firebase with Core-Telecom and CallStyle. Add iPhone roles with PushKit and CallKit for genuine VoIP. Track actual ringing separately from provider acceptance. Reuse the [single-answer claim](../../internal/calls/claim.go). Provide missed-question fallback. Calls require suitable phone hardware to validate, never to run the desk itself.
4. Support signed enrollment for authorized Linux, Windows and macOS companion agents. Use per-device capabilities, visible support sessions, local Stop and remote revocation. No shared root credential. Friends can volunteer bounded render jobs without giving access to personal folders.
5. Add a public-safe guest canvas with mystery game, shared memories, build roulette, cinema border, recap and a cooperative puzzle. Offer keyboard turns or a QR join from an existing phone. Multiplayer input stays inside the game.

## Pass or recover

Run a locked-phone call and a two-device answer race. Test an unanswered friend, expired invitation and stopped app. Keep their status accurate. Test guest mode in extended and mirrored layouts. Verify no private cards appear. Revoke a device mid-session and verify new actions stop. Mark platforms without real hardware evidence unverified.
