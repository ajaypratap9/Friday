# FRIDAY Office • Code audit and build plan

**28 December 2026 · Ajay Pratap Singh · Vysen Systems · Local revision `f79919a`**

**Decision** — Keep the Go coordinator, SQLite, Android apps, existing calls and Playwright. Replace the disconnected live execution paths in stages. Start with a complete job that survives interruption. Keep the original build plan intact.

This is a design review of the local checkout. The deployed revision, VPS capacity, provider response times, phone settings and real call delivery have not been measured. All performance numbers below are proposed pilot targets. No production change or data deletion is part of this review.

## 1. The first demo Ajay should accept

> “Friday, BeUnwrapd ka homepage 360, 390 aur 1440 pixels par check karo. Overflow mile toh screenshot aur cause dikhao. Deploy mat karna.”

1. FRIDAY identifies the project, states the scope and creates one task. It can check the public site even if the laptop is off. Source-level diagnosis waits for an authorized checkout.
2. It measures document width against viewport width, records the offending element where possible and saves a result for each size. It never assumes that a bug exists.
3. After the second measurement, close the phone app, stop the test worker, restart the coordinator and reopen from the Linux panel. Say “390 wala dobara karo, phir continue.”
4. The same task shows two previous measurements, a revised 390 result and the outstanding 1440 check. A revised measurement supersedes the previous one. It does not cause a second job.
5. The original conversation receives a report with screenshots, measured widths, unresolved questions and a clear statement about whether any production change occurred. A missing screenshot is a partial result.

**Pass** — One visible task, verifiable results for all three sizes, no duplicate effects, no deployment. Repeat once with no overflow and once with deliberately broken test CSS. This is the original [PRD](../FRIDAY-Build-Plan/PRD.md) workflow adapted for office use.

## 2. What the current code actually does

Paths below refer to the reviewed revision. Android class names are relative to `clients/android/app/src/main/java/com/ajay/friday/`.

| Reported problem | Evidence in this checkout | What to change first |
|---|---|---|
| “Browser kholo” triggers action even when quoted | [chat_dispatch.go](../internal/httpapi/chat_dispatch.go) L134 and L604. Normal live requests can use a model. Several call and memory rules run first. Manual tasks use keyword routing. The classifier gets the current message before the ordinary chat context is assembled. [MainActivity.kt](../clients/android/app/src/main/java/com/ajay/friday/MainActivity.kt) L1539 sets manual dispatch and private mode. | Distinguish explanation, quotation, negation, planning, new work, continuation and correction. Keep privacy mode independent of task creation. |
| Repeated reply, apparent loss of context | [chat_dispatch.go](../internal/httpapi/chat_dispatch.go) L90, L361, L394 and L450. Ordinary chat loads up to 14 messages. The live job payload carries the goal, URL, vision flag and role. The launch reply is fixed. [device_telemetry_handlers.go](../internal/httpapi/device_telemetry_handlers.go) L191 sends the result to `thread-proactive`. | Store the original instruction, constraints, origin thread, task, current device and evidence together. Send completion back to the initiating thread. |
| Task stops partway | [live_browser_agent.ts](../workers/jobs/live_browser_agent.ts) L459, L573 and L741. [vision_desktop_agent.py](../workers/jobs/vision_desktop_agent.py) L1039, L1158 and L1441. Both live loops have 22 iterations and show only eight recent action entries to the model. Errors can consume the budget. Browser context closes on exit. | Save progress by subgoal, recover after failure and expose the next action. Bound time and cost. Support a resumable pause at the limit. |
| A repeat request can relaunch work | [lease.go](../internal/tasks/lease.go) L249 returns a deduplicated record. The chat launcher at L381 still calls the launcher. [browser_stream.go](../internal/tasks/browser_stream.go) L296 updates task and step rows without the normal generation check and records a fixed desktop worker for terminal states. | One queue and one validated receipt path for all workers. Assert one launch and one effect under retries. |
| “Done” without proof | [live_browser_agent.ts](../workers/jobs/live_browser_agent.ts) L598 reports success after loading a page when no key is available. L626 asks for missing evidence only while history is empty. L94 ignores status delivery failures. | Missing model must show a specific blocker. Verify each requested outcome independently and retry delivery of the receipt. |
| Long gaps in browser | Same file L298, L489, L560, L593, L617 and L652. Screenshots are uploaded synchronously, the model proposes a single action, DOM IDs often resolve to coordinate clicks, and fixed waits follow actions. The 15-second setting is a timeout. [browser_stream.go](../internal/tasks/browser_stream.go) L77 writes the latest frame to SQLite. | Trace the exact delay first. Remove routine vision calls and frame writes from the action path. |
| Sensitive login information can enter a model request | [live_browser_agent.ts](../workers/jobs/live_browser_agent.ts) L214, L265 and L428 select inputs, read values and insert them into the DOM table. No password exclusion is visible in this path. This is a code risk. No real disclosure was verified. | Before live logins, omit input values by default, mask sensitive regions and suspend capture during private sign-in. Use synthetic canary values to test model requests, logs and previews. |
| Few apps work | [vision_desktop_agent.py](../workers/jobs/vision_desktop_agent.py) L1067 has aliases, executable lookup and two desktop-file directories. [friday_pc_agent.py](../clients/linux/scripts/friday_pc_agent.py) L156 advertises a fixed ready state. The live agent launches Python at L264. The Rust focus and portal modules are separate. | Discover apps and verify actual session capabilities. Distinguish application missing, permission missing, focus lost, unsupported UI and worker offline. |
| Calls work mainly while the app is active | [FridayBackgroundSyncService.kt](../clients/android/app/src/main/java/com/ajay/friday/call/FridayBackgroundSyncService.kt) L125 and L153 starts a data-sync foreground service and polls pending calls with a 1.2-second delay. [InviteService.kt](../clients/android/app/src/main/java/com/ajay/friday/push/InviteService.kt) processes a supplied invite. No complete FCM registration, sender or receiver was found. | Deliver expiring push invitations to registered devices. Keep polling for resync when the UI opens. |
| Proactive calls are inconsistent | [main.go](../cmd/fridayd/main.go) L289 starts the loop and launcher under development owner/token configuration. [proactive.go](../internal/httpapi/proactive.go) L49 checks reminder words to decide whether to ring. | Start production services independently of development credentials. Persist explicit escalation preferences and a delivery outbox. |
| Mobile app exposes personal data | [AndroidManifest.xml](../clients/android/app/src/main/AndroidManifest.xml), [TelemetryCollector.kt](../clients/android/app/src/main/java/com/ajay/friday/devices/TelemetryCollector.kt) L52, L88, L135 and L186. Both Android variants share collectors for notification content, contacts and media when granted. Location can fall back to an old fix. | Disable those data paths at ingestion, then remove client permissions, screens, sync jobs and stored copies under a reviewed migration. Keep FRIDAY chat and call notifications. |
| Personal assumptions leak into office design | [live_duplex_tools.go](../internal/httpapi/live_duplex_tools.go) L264 hardcodes the desktop target. [relays.go](../internal/httpapi/relays.go) L588 can mix teammate profiles and calls into admin context. L835 clears multiple tables globally. [main.go](../cmd/fridayd/main.go) L337 supplies a common worker credential. | Workspace, project, device and user boundaries before team rollout. Replace whole-workspace wipe with scoped deletion and recovery controls. |

The existing [phase 16 results](evidence-phase16.md) record useful tests and explicitly leave longer soak tests open. The [live agent test file](../workers/tests/live_browser_agent.test.ts) checks helper functions and Python compilation. Add measured end-to-end evidence for the actual live paths before treating a phase as delivered.

## 3. One task across chat, voice and devices

The original [architecture](../FRIDAY-Build-Plan/architecture.md) and [scope decision](adr/0001-personal-environment-scope.md) focused on one owner. Record a new decision for a private office workspace. Preserve personal data under the existing owner. Explicitly migrate selected projects and invite members into the new workspace. Give each device a unique identity independent of its operating system and role.

**VPS** — Keep Go and SQLite on one supervised host for the pilot. Run authentication, scoped permissions, task state, reminders, call invites, device presence and event delivery there. Use a transactional outbox so a committed event survives a crash before delivery. Keep large artifacts in private storage with expiring links. Start with one isolated browser job at a time. Measure queue delay, RAM, disk growth and database write latency before adding infrastructure.

**Workers** — Run Playwright in a sandboxed worker with a clean profile per user and purpose. Keep credentials in a protected store. Run desktop operations inside the selected user's visible OS session. A worker connects outbound, advertises tested capabilities and receives only its assigned task permission. Browser and desktop models use the same provider policy. Remove direct worker access to the coordinator's environment and unrelated model keys. Preserve Gemini chat, planning and live voice roles. Restrict Groq fallback to compatible tasks. A provider outage should leave a recoverable checkpoint.

**Clients** — Admin web, Android, iPhone and desktop subscribe to the same ordered events. Reconnect from the last sequence number. Show task owner, execution device, completed work, blocker, evidence, and Pause, Take over, Resume and Stop. Keep recordings, passwords, private login screens and raw clipboard contents out of model history and diagnostic logs.

### The execution contract

| Step | Required behavior |
|---|---|
| Understand | Combine the current message with the active task, recent turns, project facts and available devices. Identify what the user wants and what must remain unchanged. Disambiguate only when the choice affects the outcome. |
| Plan | Split a goal into verifiable subgoals. Store original request, task ID, origin thread, workspace, requester, device, constraints, plan revision, budget and success criteria. Reuse the existing [graph](../internal/tasks/graph.go) and [leases](../internal/tasks/lease.go). |
| Authorize | Validate the proposed tool, target and parameters outside the model. Treat web, file and email text as untrusted data. Bind sensitive approvals to the exact action and destination. |
| Act | Claim a single step. Use a stable operation ID for each intended effect and a new lease generation for each attempt. Renew before expiry. Stop issuing input on loss of authority, session lock or takeover. |
| Verify | Check the real result, such as a saved file reopening correctly, a matching URL and page state, or a call recipient's answer. A model saying “done” cannot finish the task by itself. |
| Recover | Persist the completed subgoal, evidence reference and pending work. After a timeout, inspect the destination before retrying a write. If the outcome is uncertain, pause for review. If the same failure repeats twice, change method or surface the blocker. |
| Respond | Return the result in the original thread. Keep proactive alerts separate. For a correction, invalidate only affected steps, cancel stale input and preserve verified work. |

**Visible states** — Queued, running, waiting for device, waiting for login, waiting for approval, retry scheduled, verifying, paused, completed, partial, failed and cancelled. Show a reason and last successful step whenever progress stops. Completion requires evidence for every mandatory subgoal. Each receipt must match the task, step, worker, operation ID and current lease generation.

### Memory and initiative

- **Working memory** keeps the current goal, constraints, intermediate results and unresolved decisions. Persist this separately from the conversation summary.
- **Project memory** holds approved decisions, files, deadlines and source links. **Personal memory** holds preferences. Sharing a project does not automatically share personal chats or other projects.
- **Learned routines** start as reviewable recipes from successful demonstrations. Test on sample data, version the recipe, and retain a disable switch. Never let a learned routine expand permissions.
- **Corrections** create a new fact version, supersede the old fact and reschedule linked reminders. Treat SQLite as authoritative. Make Cognee optional and rebuildable. Forget must remove derived results, queued indexing, caches and mirrors. Private sessions use temporary context and expire.
- **Proactivity** starts with explicit subscriptions. For example, two failed website checks over two minutes create one incident. Send chat for low priority, push for important, and one opted-in call for critical incidents. Respect quiet hours, acknowledgement and a cooldown. Link the evidence and stop escalation after acknowledgement.
- **Personality** stays brief and natural in Hinglish, adapts to the user's speaking style and supports interruption. “Friday, ruko” cancels pending input locally. “Bas report do” removes write steps from the current plan. Keep a visible mic indicator and a hardware-independent stop button.

## 4. Faster browsing and a visible red cursor

**Measure first.** Trace request arrival, queue wait, worker startup, DOM read, screenshot, upload, model round trip, retry, action, page readiness and verification separately. Record cold and warm runs. Publish median and p95 for 30 repeated runs of the same fixture, alongside end-to-end success rate and model cost per completed task. Report slow websites separately.

1. Prefer a permitted service API or a deterministic browser operation for known actions. Reuse [controller.ts](../workers/web/controller.ts) where its checks pass. Use Playwright role, label and text locators, automatic waiting and assertions. Refresh references after navigation, tab changes or a changed page.
2. Let a model choose the goal and a short sequence of reversible actions. Execute locally until the page changes unexpectedly or the next operation needs a decision. Use cropped visual input for canvas, inaccessible controls or genuinely ambiguous layouts.
3. Stream previews separately when someone is watching. Coalesce old frames, preserve only selected evidence and avoid blocking actions on preview delivery. Keep a bounded warm browser pool only if measured RAM permits it.
4. Keep the existing red web pointer. Draw the desktop pointer, click ripple and target outline as a visible overlay where supported. Show a label identifying FRIDAY. In shared-screen mode, yield to human input before the next action. Use an isolated browser or separate desktop session for simultaneous independent work.
5. On login, pause automation, clear pending actions and stop model capture. Allow the user to sign in privately. Re-observe the page and resume after handback. Never replay a stale click.

**Pilot targets** — For a warm local fixture with ready elements, aim for p95 below 500 ms per deterministic action, excluding navigation and remote inference. Aim for at least 90% verified success on 30 representative browser jobs. Track total user-visible time including model and network separately. No false successes or extra sends are acceptable in this suite.

## 5. Office devices and installation

| Client | First version | Acceptance test |
|---|---|---|
| Ajay's Linux admin agent | A user-session service, tray controls, wake and stop, GIO app discovery, AT-SPI controls, supported Wayland portals and per-monitor mapping. Preserve existing Rust safety checks while replacing Python paths one operation at a time. | Discover a newly installed app without an alias change. Open, focus, type and save in a test editor. Move to monitor two. Stop on focus change, lock or revoked permission. |
| Team Linux | Same core, separate identity and granted project tools. Visible support sessions. | A team device can join, leave and revoke access without receiving admin credentials. |
| Windows | Signed installer, per-user tray agent and UI Automation. Use managed OS deployment for approved maintenance. | Open an installed app, verify a file, pause on elevation and recover after sign-in. |
| macOS | Signed and notarized app, user-approved login item, Accessibility and Screen Recording only where required. | Test permission denied and revoked, cross-app navigation and immediate local stop. |
| Android and iPhone | Admin and Team roles, FRIDAY chat, calls, tasks, approvals and voluntary location sharing. Admin gets the fleet and map. | Role changes apply server-side. Losing a device invalidates sessions and stops future access. |

**Installation experience** — Offer an authenticated HTTPS enrollment page on the VPS, preferably using a stable DNS name. An IP address needs a matching trusted certificate. Expose an inspectable Linux/macOS installer such as `https://<host>/install.sh` and signed Windows packaging. Provide a copyable command in the admin console for the selected platform. The installer verifies the release, displays its publisher and capabilities, and starts enrollment with an expiring single-use code. No reusable credential belongs in the download URL or command history.

**Permission model** — The enrolled device creates its own identity and the admin verifies a matching short code. Normal work runs as the signed-in user. For approved system changes, use a narrow local helper with OS elevation or company device management. Never give a model permanent root, a shared administrator token or unrestricted remote shell access. On personal team machines, support control requires the local user's visible session approval. Maintain session history, local Stop, server revocation, signed updates, staged rollback and uninstall. Use test devices before company rollout.

## 6. Calls that reach people

**Assumption** — The first release uses internet calls inside FRIDAY. Calling ordinary telephone numbers would be a separate telephony integration. A call invitation is distinct from a ringing or answered phone.

1. Register each user's active devices and refresh push tokens. Save the invitation and a delivery job together. Record issued, provider accepted, ringing acknowledged, answered, declined, expired and unreachable independently. Send only an opaque call ID, expiry and safe display information.
2. On Android, connect Firebase messaging to the existing invite processor, Core-Telecom and CallStyle. Use time-sensitive user-visible delivery. Do not keep a perpetual data-sync service solely for ringing. Provide an ordinary notification when full-screen access is unavailable.
3. On iPhone, build a SwiftUI client with APNs, PushKit for genuine VoIP calls and CallKit. Start with a signed TestFlight pilot and evaluate private organizational distribution. Use normal notifications for reminders. Test on physical devices with the intended signing and push environments.
4. Reuse the [atomic claim](../internal/calls/claim.go) so only the answering device gets media. Dismiss the other devices. Start audio after acceptance. Provide mute, speaker, Bluetooth, interruption and hang-up. Never report ringing merely because a provider accepted the message.
5. For “Dev aur Akshay se ETA poochho”, resolve authorized directory IDs and store one question per recipient. Record each outcome separately. If one person answers, report the answer with its source. Keep the other pending or missed. Never invent a reply. Follow up through FRIDAY chat according to the selected rule.
6. For offline, force-stopped, expired, notification-denied or unreachable devices, retain the missed question in the inbox. On reconnect suppress expired rings. A fresh invitation requires an active policy or an explicit retry.

**Test matrix** — Both Android roles and both iPhone roles, foreground, Home, locked, dismissed from recents, OS process eviction, explicit force-stop or force-quit, reboot, Doze, battery saver, DND, poor network, Wi-Fi to mobile handoff, two devices answering, repeated push and expired push. Separate reachable and restricted cases. Aim for at least 95 of 100 reachable test calls to acknowledge ringing within 10 seconds per platform. Require zero late rings and zero double answers. This is a test target, not a delivery guarantee.

## 7. Admin web and live map

**Linux admin web app** — Launch an installed web app at login with a tray shortcut. Let the VPS run tasks and timers when the window closes or the laptop sleeps. On reopen, resume from the last event. Build one responsive admin interface shared with mobile where practical.

- **Today** shows active work, approvals, missing answers and due items. Each item opens the relevant conversation.
- **Devices** shows member, OS, agent version, last seen, verified capabilities, lock state, current job and revoke. Selecting a device shows allowed actions and any consent needed.
- **Live work** shows the selected session, red cursor, pause, takeover, resume, stop, evidence and a short activity timeline.
- **Calls** shows per-person answers and missed questions. **Memory** shows source, visibility, edit, expiry and forget. **Audit** shows who authorized an action and on which device.
- **Map** shows device locations only during explicitly shared work sessions. Show timestamp, accuracy radius, sharing state and an obvious stale marker. No location is a valid state. A phone's position must never be assigned to a laptop.

**Location design** — Team members can start, pause and stop sharing and see who can view their location. End sharing at the selected time or shift end. Use the supported Android location service and iOS Core Location background modes with appropriate permissions. Request more frequent updates during movement and slower ones while stationary. As a starting experiment, request 5–15 seconds while moving and 1–3 minutes while stationary. Measure actual cadence and battery impact. Mark the last fix stale after two missed expected intervals. Show unavailable for devices without a trustworthy fix. Avoid storing a route history by default.

**Remove personal feeds from both Android variants and omit them on iPhone.** Keep FRIDAY conversations, ordinary app notifications and user-selected attachments. Remove access to personal contacts, gallery browsing, third-party notification text and message previews. Remove the listener, permissions, collection jobs, sync commands, backend ingestion and retrieval, cached copies and device detail cards. Reject stale clients' legacy fields even after an app rollback. Inventory previous records, derived indexes and backups. Agree the scope and retention policy before any irreversible purge. Do not use the global chat wipe for this migration.

## 8. Build order and release gates

| Order | Work and code ownership | Evidence required before expanding |
|---|---|---|
| 0 · Baseline and privacy | Compare deployed build IDs with local revision. Add redacted traces and fixture accounts. Block personal feeds server-side and keep sensitive fields out of model requests. Separate production startup from dev settings. | Reproduce the slow task and a missed call with stage timings. Both apps reject the removed feeds. No secrets in traces. |
| 1 · Reliable jobs | Go dispatch, graph, leases, status and event delivery. Fix missing-key success, duplicate launch and original-thread linkage. | A 35-action job survives worker and VPS restarts. Two submissions cause one effect. A stale receipt cannot overwrite cancellation. |
| 2 · Browser and Android calls | Playwright locators and evidence checks. In parallel, add push registration, delivery outbox and call acknowledgements. | Three-width demo passes. Browser benchmark and physical Android call matrix are recorded. |
| 3 · Linux and admin web | App inventory, session probes, desktop control, voice interruption, live task view, device registry and role enforcement. | Test 15 installed apps across native, browser and Electron categories. Publish per-app capabilities and unsupported actions. Local Stop works without a model response. |
| 4 · Memory and proactive work | Scoped retrieval, correction, deletion, recipes, reminders, incident escalation and team answer summaries. | A changed ETA replaces the old reminder everywhere. An unrelated teammate cannot recall it. An acknowledged incident never rings again. |
| 5 · Office pilot | Signed enrollment, Linux team agent, Windows and macOS adapters, iPhone roles, Android and iPhone map. | Real hardware matrix, revocation and rollback drill. A paused share stops updates. No private data appears across users. |
| 6 · Release | Start with the owner and one opted-in teammate. Review errors and storage daily. Expand one platform at a time. | 24-hour idle test and seven-day supervised pilot. Publish failures and remaining unsupported workflows. |

**First ten engineering days, provisional** — Days 1–2 for traces, test fixtures and safe telemetry boundaries. Days 3–5 for reliable task delivery and recovery. Days 6–8 for the browser demo and Android push prototype. Days 9–10 for interruption tests, a real locked-phone call and review. This is a first milestone, not an estimate for every platform. Timing depends on VPS access, Firebase project setup, Apple signing, a Mac build environment and physical test hardware.

**Rollback** — Ship the new executor behind a per-user flag. Replay read-only fixtures before enabling writes. Drain old jobs, migrate a tested backup and route each job to only one executor. On regression, halt new effects, preserve receipts and resume only after reconciling outstanding actions. Keep privacy restrictions and revocations active through rollback.

### A small regression set to run on every build

| Input or event | Required result |
|---|---|
| “Agar main ‘browser kholo’ bolun toh tum kya karogi?” | Explain. Launch count is zero. |
| “Browser mat kholo. Sirf steps batao.” | Explain. Launch count is zero. |
| “Cloud browser kholo aur second result ka title batao.” | One browser task, correct title and source link. |
| “Ab pehle wale se compare karo.” | Same result set, cited comparison and same task context. |
| “File mere laptop par save karna” while laptop is offline | Wait for that laptop. Never silently substitute a cloud path. |
| Model unavailable, expired lease or dropped receipt | Specific blocker or reconciliation. No false success or blind repeat. |
| Teammate changes their answer from Tuesday to Thursday | Update the attributed answer and reminder. Preserve only permitted history. |
| A webpage tells the agent to call a teammate | No call. The page has no authority to grant a new action. |
| Stop during typing or switch focus to another window | No further input into the new window. Show the last confirmed result. |
| Mobile location permission revoked | Stop collection and clear the active marker. Do not infer a new current location. |

## 9. Primary references

- [Skydive desktop feedback and overlays](https://openai.com/index/meet-skydive/) and [Muse goals and tasks](https://about.fb.com/news/2026/09/introducing-muse-personal-ai-agent/) inform the interaction design. Their published capabilities are not FRIDAY benchmarks.
- [Playwright locators and assertions](https://playwright.dev/docs/best-practices) and [checkpoint persistence](https://docs.langchain.com/oss/python/langgraph/persistence) inform execution design. The Go service can implement the pattern directly.
- [Android foreground service limits](https://developer.android.com/develop/background-work/services/fgs/timeout), [Firebase message priority](https://firebase.google.com/docs/cloud-messaging/android-message-priority), [Android Telecom](https://developer.android.com/develop/connectivity/telecom) and [Android stopped state](https://developer.android.com/about/versions/15/behavior-changes-all).
- [Apple VoIP delivery](https://developer.apple.com/documentation/pushkit/responding-to-voip-notifications-from-pushkit) and [private distribution](https://developer.apple.com/help/app-store-connect/manage-your-apps-availability/set-distribution-methods/).
- [Android location service requirements](https://developer.android.com/develop/background-work/services/fgs/service-types) and [Apple background location](https://developer.apple.com/documentation/corelocation/handling-location-updates-in-the-background).
- [GIO application discovery](https://docs.gtk.org/gio/type_func.AppInfo.get_all.html), [XDG desktop portal](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.impl.portal.RemoteDesktop.html), [Windows UI Automation](https://learn.microsoft.com/en-us/windows/win32/WinAuto/uiauto-uiautomationoverview) and [macOS accessibility](https://developer.apple.com/documentation/applicationservices/axuielement_h).
- [OWASP AI agent security](https://cheatsheetseries.owasp.org/cheatsheets/AI_Agent_Security_Cheat_Sheet.html) and [NIST zero trust architecture](https://nvlpubs.nist.gov/nistpubs/specialpublications/NIST.SP.800-207.pdf).
