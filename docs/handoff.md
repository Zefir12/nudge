# Live handoff coordinator

This internal deployments package supports one Nudge server and one Service
instance. It has no public endpoint or startup worker yet. Existing deployments
still update in place. A future caller must authorize the deployment, exclude
ordinary deploys and stack edits, provision a healthy passive target, and
supply an authenticated adapter for both releases and their route.

Call StartHandoff with immutable release identifiers and a bounded context.
Before allowing deploys after startup, enumerate PendingHandoffs and call
ResumeHandoff with each deployment ID and handoff ID. Also reconcile after
timeouts and storage errors. Use a fresh bounded context on each retry.
Only the terminal phase active means success. A recovered abort can return
aborted with no error. Keep both releases until a terminal phase is confirmed.

## Adapter contract

Each step can run more than once, including after a lost reply. Persist the
highest handoff ID and operation progress at each participant. Reject stale
commands, including delayed commands superseded by abort or restore. Recheck
ownership on replay. A restarted release must stay passive until ownership is
known. If ownership cannot be established, fail closed. SQLite tracks intent
and cannot enforce these guarantees on remote processes by itself.

| Phase | Required acknowledgement |
| --- | --- |
| prepare | Source owns writes and stops admitting new work. Target is passive. |
| freeze | Finish in-flight mutations and durably fence source writes, including background jobs. |
| transfer | Import the immutable frozen snapshot into the passive target. Keep the snapshot available for replay. |
| verify | Verify snapshot identity, compatibility and completeness against the source. |
| switch | Route to target and confirm the change. Target still rejects writes. |
| activate | Confirm the source fence and target state, grant exclusive ownership to target and confirm it. If already active, confirm ownership without reimporting. |
| restore | Undo a possibly partial switch and confirm routing to source. |
| abort | Fence and discard any passive import before allowing source writes and admissions again. Safe even after partial preparation. |

Failures through verification lead to abort. A failed switch requires restore
first. Once activation intent is durable, recovery retries activation only.
An ambiguous activation may require operator intervention. Never automatically
unfreeze the old writer on a timeout. Losing the journal or restoring a stale
backup requires manual ownership reconciliation before restarting transfers.

The journal contains release identifiers and phase metadata only. Keep secrets
out of identifiers and adapter errors. Applications handle reconnects, clocks
and snapshot durability. This protocol cannot recover state lost with the
only in-memory copy.
