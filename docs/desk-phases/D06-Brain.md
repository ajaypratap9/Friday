# D06 · A task that remembers its place

[Master plan](../FRIDAY-Desk-Plan.md) · D00 permits parallel backend work. Integrate after D05.

[Local implementation, tests and live acceptance](../evidence-D06.md)

**Outcome** — Ajay can point at an item, say “Iska second version dikhao”, leave, come back and continue from the same result.

## Build

1. Resolve “ye”, “left wala” and “pehle wala” from the selected object, active window, current display revision, thread and project. Capture an expiring reference at speech start. If the object changed, ask once rather than guessing. Distinguish explanation, negation, quotation and requests to act.
2. Unify [chat](../../internal/httpapi/chat_dispatch.go) and [voice](../../internal/httpapi/live_duplex_tools.go) behind the same planner, authorization checks and [task graph](../../internal/tasks/graph.go). Carry original constraints, subgoals, selected device, attempts, evidence and origin thread.
3. Replace the live 22-step hard stop with saved checkpoints, time and cost budgets, cancellation and resumable pauses. Enforce [lease generations](../../internal/tasks/lease.go), deduplicate launch and reconcile uncertain effects. Missing model, offline agent and unavailable permission each get a separate status. Never infer success from a page load alone.
4. Use the [Playwright controller](../../workers/web/controller.ts) for direct operations. Minimize model round trips and separate preview delivery from action latency. Prefer fresh DOM evidence. Stop capture for private login. Return verified results to the original conversation.
5. Keep short-lived selections separate from long-term personal and shared project facts. Support correction, expiry, forgetting across indexes and named workspace snapshots. Proactive actions need explicit triggers, quiet hours and deduplication.

## Pass or recover

Complete a 35-action fixture with coordinator and worker restarts. Verify one effect per request and no false completion. Repeat the BeUnwrapd three-width demo described in the [audit](../FRIDAY-Office-Plan.md). Measure 30 cold and warm runs. Confirm “browser mat kholo” causes zero launches. If the monitor or selected object changes, suppress the stale action.
