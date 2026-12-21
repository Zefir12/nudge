# Live handoff coordinator

Administrators can open a local deployment and choose **Blue/green rollout → New rollout**, or use the
[deployment API](api.md#bluegreen-rollouts). Use a dedicated single-service
application that implements the private protocol below. This workflow assumes
one Nudge server. Existing CI pipelines continue to use in-place deployments
until a stack is managed by a rollout.

The worker scans pending plans every five seconds, including after a restart.
It stores each plan and its control credentials sealed with the server key.
An interrupted candidate startup stops for manual inspection. Handoffs resume
from the journal for the same unique candidate. The worker checks activity
until idle or deadline, verifies the active route again and removes the
pinned old container. A failed or aborted candidate remains available for
inspection and manual cleanup. A stuck activation or restore needs operator
attention if connectivity or ownership cannot be confirmed.

Use one concrete domain on an existing linked NPM host. Serve an uncached
GET at `/.well-known/nudge-release` through HTTPS on that domain, returning
HTTP 200 and `X-Nudge-Release` with the immutable release ID. It must work
while frozen and passive, without redirects or credentials from the Nudge
host. Keep control endpoints private. The public probe sends no tokens.
Give the candidate its generated ID through Compose interpolation, for example
`NUDGE_RELEASE_ID: "${COMPOSE_PROJECT_NAME}"`. Provide private TLS, tokens
and authenticated peer discovery separately. The rollout form supplies
Nudge's client credentials and does not inject credentials into containers.

Use the rollout endpoint for subsequent releases. Managed stacks reject
ordinary stack changes, including in-place CI runs. Direct Docker operations
and external NPM edits can still interfere. Do not mix those operations
with a rollout. Keep the original deployment and stack until decommissioning.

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

## Provisioning a local candidate

`stacks.Local.ProvisionCandidate` is an internal building block. It accepts a
dedicated application Compose definition and returns the project and service
names. Use a single local runner,
a trusted definition and a deadline on the caller's context for the entire
operation, including image pulls. Exclude concurrent edits and ordinary stack
operations on the candidate. Remote agents are outside this first version.

```yaml
services:
  app:
    image: registry.example.com/app:2
    environment:
      START_PASSIVE: "true"
    expose: ["8080"]
```

The example assumes the image implements START_PASSIVE. The application must
start without accepting writes or running jobs, and stay passive across
restarts. Compose cannot guarantee this. Keep databases, workers and shared
storage outside the definition.

Nudge renders all profiles in a temporary directory, validates the normalized
JSON and saves the rendered definition in a new random project directory.
The saved Compose file includes resolved environment values. Only use values
safe to expose to readers of that stack. Use a self-contained definition
without relative files or includes. The supported service fields are image,
command, entrypoint, environment, expose, healthcheck, restart, init and the
private default network. Extra services, mounts, published ports, fixed names,
host networking, custom networks and unknown fields fail validation.

The wait must be 1–1800 whole seconds. Compose waits for running containers
and any configured healthcheck. The caller must still check application
readiness and ownership before routing traffic. The private network does
not connect the candidate to NPM.

If startup fails with a nonempty project name, the runner may have created
resources. Keep that identity for cleanup. After confirming the candidate
never acquired ownership, call Down without removing volumes, then Remove
only after Down succeeds. Never clean up a project on a name collision.

## Switching a linked NPM proxy host

The optional internal adapter supports one enabled proxy host linked to the
deployment's environment, stack and logical service. Both releases must use
the same upstream scheme and port. Hosts with cache enabled, custom locations
or advanced directives are unsupported because those settings can bypass the
selected upstream.

1. Select an existing trusted user-defined Docker network shared with NPM.
   Call `Local.ProvisionRoutedCandidate` with that network. An empty network
   keeps the existing private-only behavior. With a network selected, Nudge
   keeps the private network and changes the Compose service name to the
   random project name before adding the external network. Use the returned
   service name for Docker DNS. No host port is published. Only attach
   trusted applications because other network members can reach the service.
2. Before freezing Blue, check candidate readiness and connectivity from the
   proxy network. Pin the saved NPM connection settings, deployment ID,
   original stack service link, source release ID, candidate project and the
   approved live host in an immutable HandoffRoute. Keep the same plan for
   recovery. The handoff journal itself stores only release IDs and phase
   metadata. The rollout worker saves the plan separately.
3. Wrap the application step with `npm.Service.WithRoute`. Supply a probe
   that sends an uncached request through the real proxy and checks the
   expected release ID while the application is still passive or frozen.
   An HTTP 200 alone is insufficient. Use the candidate project as the
   target release ID and the original stack service for the NPM association.
4. During switch and restore the adapter checks the link and compares the
   live host with the pinned configuration. It changes only forward_host,
   reads the host back, requires nginx_online and runs the probe. Repeating
   a completed step probes again without another write. A failed switch
   triggers restore. An unconfirmed restore keeps the source frozen.
   Existing WebSockets still need application-managed reconnects.

NPM updates are read/modify/write operations. The adapter cannot lock out an
external editor, fence a delayed upstream request or detect a deleted host
recreated with identical settings. Serialize changes to the host and its
connection for the entire handoff. Reconcile ambiguous writes and confirm
live routing before any manual recovery. Never retire Blue based solely on
the NPM update response.

## Application lifecycle HTTP protocol v1

`lifecycle.New` builds an outbound application step for `npm.Service.WithRoute`.
These are private endpoints implemented by each participating application.
Nudge does not expose them on its management API.

Provide two distinct trusted HTTPS origins without a path, query, user info
or fragment, separate bearer tokens, the immutable release IDs, deployment
ID and a positive per-request timeout. Each origin must reach exactly one
release throughout the handoff, even after the public route switches. Use
certificates trusted by the Nudge host. Do not expose the control endpoints
through NPM. The client bypasses environment proxies and rejects redirects.
The caller also sets an overall deadline.

Each command is a JSON POST to `/internal/nudge/v1/handoff/{action}` with
`Authorization: Bearer <release-specific token>`. For example, Nudge requests
a transfer from Blue with this body.

```json
{
  "handoff_id": 41,
  "deployment_id": 7,
  "source": "release-blue",
  "target": "release-green",
  "release": "release-blue",
  "action": "transfer",
  "snapshot": "game-set-91"
}
```

Return HTTP 200 and a single JSON object of at most 16 KiB. Echo every
request field and add `state`. Snapshot IDs are opaque, immutable references,
never snapshot contents or credentials. A freeze or status request omits
`snapshot`. Return the actual snapshot ID for a frozen, verified or activated
release. Status must inspect durable state without mutating it.

| Phase | Commands in order | Required result |
| --- | --- | --- |
| prepare | Target prepare, source prepare | Target passive, source prepared |
| freeze | Source freeze | frozen with a nonempty snapshot ID |
| transfer | Source status, source transfer with that ID | frozen, then transferred after passive import |
| verify | Source status, target verify with that ID | frozen, then verified with the same ID |
| activate | Source status, target status, then target activate only if verified | Source frozen and target verified or already active on the same snapshot. Activation must return active with that ID. |
| abort | Target abort, then source abort | Target discarded and fenced before source returns active |

Both peers must bind the release pair and immutable snapshot to the handoff
ID. Do not merely echo a proposed snapshot ID. Verify must independently check
the imported data, schema and completeness. The source resolves the target ID
through a trusted peer registry and transfers directly using application-owned
authentication. The releases must establish this mapping before preparation.
Nudge supplies neither a transfer URL nor the other release's token.

Each application must reject stale or superseded commands and implement the
durable fencing rules above. A target that never received a snapshot must
still record the abort before acknowledging discarded. An active target must
refuse abort. If activation succeeded but the reply was lost, retrying reads
both statuses and accepts a matching active target without a second activation.
A missing fence, unknown state, timeout or mismatched reply cannot confirm
activation. Keep the source frozen and reconcile. A successful response must
describe completed work. Background acceptance with HTTP 202 is unsupported.

## Admission drain and retirement

`Controller.DrainStep` keeps existing work on Blue. Prepare has the same
contract as a live transfer. The journal's freeze phase sends **drain** to
Blue, which must reply **draining** and reject new admissions while continuing
existing work. The transfer and verify phases check Blue is draining and Green
is passive. No snapshot is sent. Once routing succeeds, Nudge rechecks both
and sends **admit** to a passive Green. It must reply **active**. An already
active Green is recognized on replay. Before activation, abort fences Green
and tells Blue to accept new work again.

NPM switches new requests. A WebSocket can stay on Blue while its original
connection survives. New HTTP requests and reconnects reach Green. Applications
needing reconnect continuity must provide session routing or use live transfer.

After activation Blue's status reply must include an activity object alongside
state **draining** (admission drain) or **frozen** (live handoff).

```json
{"activity":{"sessions":0,"requests":0,"websockets":0,"jobs":0}}
```

All four counters must be explicit nonnegative integers. Zero means no work
requiring this release, excluding the status request itself. A positive or
unknown sample resets the idle grace period. A configured hard deadline can
end remaining work even if telemetry is missing. Without a deadline only
confirmed idle samples can permit retirement.

Before retiring, confirm the new application is active, read back the NPM
route without modifying it and check the release through the public host.
Retire addresses the old container by its full ID and checks project and
service labels before stopping and removing it. An already missing container
is a successful retry. Volumes, the original project definition and unrelated
services are retained.
