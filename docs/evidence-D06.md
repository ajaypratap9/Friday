# D06 · Task continuity

29 December 2026 · [Phase brief](desk-phases/D06-Brain.md) · [Desk plan](FRIDAY-Desk-Plan.md)

**Status** · Implemented in the local checkout. Live acceptance remains open. No VPS deployment, package installation, real calls, desktop input, external edits or production changes were made.

## Try it on the desk

Use a matching coordinator, cloud worker, Linux agent and panel. Migration 014 adds live runs, references and revision requests. Back up the database before rollout. Drain any older live tasks first. Old workers do not supply leases and existing jobs have no D06 checkpoint history.

1. Start the signed-in panel with `python3 clients/linux/scripts/panel_gtk4.py`. Use the private, unmirrored Controls display. The Tasks tab uses the existing PC agent HTTPS configuration.
2. In chat, ask “Friday, BeUnwrapd ka homepage 360, 390 aur 1440 pixels par check karo. Overflow mile toh screenshot aur cause dikhao. Deploy mat karna.” An explicit URL takes priority. The example defaults to https://www.beunwrapd.in/. Set `FRIDAY_PROJECT_HOMES` to a JSON map of lowercase aliases to public HTTPS URLs to replace the default.
3. Open **Tasks → Refresh**. Select a job from the list and inspect the saved steps. The tab lists up to 20 recent, unexpired, non-private jobs for the signed-in owner. Refresh after a change.
4. For a restart drill, stop the test worker immediately after the second measurement is saved. Restart the test coordinator. Before the old lease expires, select the result and choose **Repeat width** at 390 or say “390 wala dobara karo, phir continue.” A fresh worker can reclaim the same job after lease expiry, normally within 120 seconds plus polling. The repeat request targets an unfinished job. It does not reopen a completed one.
5. Expect 360, 390, revised 390 and 1440 in history. **Select result → Show second version** reads the second sample of the repeated width. The summary uses the latest sample for each width. Overflow screenshots have authenticated artifact paths. The reported element is a candidate based on its right edge. Confirm the cause in CSS.
6. A paused job can be resumed after correcting the cause. **Resume paused task** grants a new allowance. For an uncertain effect, first verify what actually happened in the target app. The panel refuses a blind retry.

## What is saved

- Chat and live voice share the same task planner. Request IDs and voice function IDs provide deduplication. Each accepted task has an origin thread, project, original goal, selected worker target, graph, lease generation, bounded action history and evidence events. Layout widths have separate graph nodes. General model tasks still use one execution node with action checkpoints.
- The worker records intent before sending input. A crash with an unresolved intent requires review. A confirmed step advances the cursor. The coordinator rejects expired leases, duplicate positions, revoked generations and unverified terminal updates. This protects protocol retries. A model could still propose a semantically similar action at a new step.
- Each allowance covers 15 minutes, 128 steps and 64 estimated inference units. The graph reserves one estimated cent per unit. Desktop fallback calls can share a unit. These are planning limits, not provider billing measurements. Chat and voice jobs expire after 24 hours.
- Worker checkpoints use `POST /v1/tasks/{id}/checkpoint`. Resume uses the same task's `/resume` endpoint with the last generation and committed cursor as `index`. Use `op=resume` for a pause. An uncertain effect requires `op=applied` with observed evidence or `op=not_applied` after explicit review. Recovery of an uncertain effect is API-only.
- Owner-scoped report delivery retries with a deterministic chat message ID. Private jobs do not publish a chat result or appear in the desk history. The coordinator still stores task payloads for execution and recovery. Keep credentials out of prompts.
- A live result selection lasts 30 seconds. Named workspaces last 24 hours. The `/v1/desk/reference` operations are `select`, `save`, `get` and `forget`. A fresh selection supersedes the previous token. A named snapshot stores identifiers and needs a fresh selection before use. The API accepts left and previous task IDs. The panel selects one result at a time. Arbitrary objects in other apps and physical gesture-to-object binding remain open. Existing fact correction, forgetting and index rebuild paths remain separate. Remote memory deletion was not exercised.
- Scheduled call reminders require a voice call trigger and call permission. The default quiet period runs from 22:00 to 08:00 in the reminder's time zone. A due reminder during quiet hours stays a message. No phone delivery was attempted.

## Local evidence

| Check | Result |
| --- | --- |
| Coordinator recovery | 35 scripted actions, database closed and reopened twice, replacement workers, stale generation and repeated positions rejected |
| Linux worker | Real Python action loop with simulated desktop, model and coordinator. Interrupted after 17 actions, resumed through 35 once each, one verified receipt |
| Chat and voice | Negated prompts launched zero workers. Voice input replay launched once. A lost report acknowledgement still produced one message in the original thread |
| Layout | Simulated clean and overflowing widths. Worker path with mocked browser and HTTP recovered after a lost second acknowledgement. Revised 390 replaced the old evidence. Missing screenshot remained partial |
| References | Changed display token and expiry suppressed stale result lookup. Named snapshot returned IDs without a live token |
| Regression | 15 Go packages passed with three socket tests excluded. Go vet and TypeScript typecheck passed. 89 Linux Python and 14 desktop worker tests passed. Three focused Node test files passed with the Python compile subprocess check run separately |

### Coordinator timing

Each sample creates and claims a task, stores four synthetic viewport measurements and commits a result. Cold samples include opening, migrating and provisioning a new SQLite database. Warm samples reuse a database. These timings exclude Chromium, network, model inference and preview delivery.

| Final local run | Samples | Median | p95 |
| --- | ---: | ---: | ---: |
| Cold | 30 | 55.94 ms | 80.02 ms |
| Warm | 30 | 8.96 ms | 13.82 ms |

### Reproduce the offline checks

```sh
go test -count=1 -skip 'TestHumanRelayCallsPerUserMemoryCogneeIsolationAndReminders|TestCogneeClientDatasetIsolationAndRoundTrip|TestP04_05_GroqMalformedChoicesAndErrorJSONDoNotCrashOrInventReply' ./...
go vet ./...
FRIDAY_TIMINGS=1 go test -count=1 -v -run TestLiveCoordinatorTimings ./internal/tasks
python3 -m unittest discover -s clients/linux/tests -p 'test_*.py'
python3 -m unittest discover -s workers/tests -p 'test_desktop*.py'
cd workers
./node_modules/.bin/tsc --noEmit
node --experimental-strip-types --test --test-skip-pattern='parses cleanly in Python' tests/desk_privacy.test.ts tests/live_browser_agent.test.ts tests/continuity.test.ts
python3 -m py_compile jobs/vision_desktop_agent.py
```

## Remaining acceptance

The sandbox denied listening sockets for three Go integration tests, Xvfb and Chromium startup. Node could not spawn the Python compiler, so the identical compilation ran directly. DNS lookup for the public site also failed. Run the unrestricted Go suite and the real Chromium fixtures on a suitable host. Repeat the live site demo with an isolated broken CSS copy, validate masked screenshots, test the GTK panel on the actual monitors, check real spoken references and measure 30 cold and 30 warm end-to-end browser runs. The local timings cannot establish whether the reported 15-second action delay is resolved.
