# API

Base path `/api/v1`. JSON in and out; errors are `{"error": "message"}` with a matching
status code. Unknown paths and wrong methods under `/api/` return a JSON 404 to a
logged-in client and a JSON 401 otherwise. A JSON request body must arrive within
30 seconds (at most 64 KiB); a slower one is cut off with `400`.
Streams (logs, exec, events, agent tunnel) use WebSocket.

Auth: the `nudge_session` cookie set by login or setup, or `Authorization: Bearer <token>`
with an API token (see Tokens). When an `Authorization` header is present it alone
decides; the cookie is ignored. Routes marked *public* need neither; every other route
answers `401 {"error":"authentication required"}` without a valid session or token.
Users have a role, `admin` or `user` (see Users). Every authenticated route is for admins
only and answers `403 {"error":"admins only"}` to a user's session or API token, except
the routes marked *user* below: `GET /auth/me`, logout, the user's own API tokens, the
deployments (whose handlers check the user's role on each deployment) and, in the
environments an admin gave them, their own containers, volumes and networks (see
Ownership). An API token has its owner's role.

Cross-origin writes are refused with `403`: a `POST`/`PUT`/`PATCH`/`DELETE` must carry
`Sec-Fetch-Site: same-origin`, or an `Origin` whose host matches `Host`, or neither header
(non-browser clients). Requests with an `Authorization` header skip this check.

## Endpoints

| Method | Path | Auth | Description |
|---|---|---|---|
| GET | `/api/v1/health` | public | `{"status":"ok","version":"v1.2.3"}` |
| GET | `/api/v1/setup` | public | `{"needed":true}` while no user exists |
| POST | `/api/v1/setup` | public | create the admin and log in; see below |
| POST | `/api/v1/auth/login` | public | log in; see below |
| POST | `/api/v1/auth/password` | user, session only | change your own password `{"current", "new"}`; `204`, other sessions end; see Setup and login |
| POST | `/api/v1/auth/logout` | public | end the session and clear the cookie; `204` (a no-op for API tokens), or `200 {"logout_url": "..."}` for a single sign-on user: the provider's sign-out page to visit next |
| GET | `/api/v1/auth/me` | user | the logged-in user |
| GET | `/api/v1/auth/methods` | public | the login page's ways to sign in; see Single sign-on |
| GET | `/api/v1/auth/oidc/{provider}/login` | public | start a single sign-on login through a provider (a browser navigation); see Single sign-on |
| GET | `/api/v1/auth/oidc/{provider}/callback` | public | that provider's redirect back; starts the session |
| GET | `/api/v1/auth/oidc/login`, `/api/v1/auth/oidc/callback` | public | the same for the `NUDGE_OIDC_*` provider, whose registered redirect URI this is |
| GET | `/api/v1/oidc-providers` | admin | `{"callback_prefix": "...", "providers": [...]}`; see SSO providers |
| POST | `/api/v1/oidc-providers` | admin, session only | add a provider; `201` |
| GET | `/api/v1/oidc-providers/{id}` | admin | one provider |
| PUT | `/api/v1/oidc-providers/{id}` | admin, session only | replace a provider's settings, or disable it |
| DELETE | `/api/v1/oidc-providers/{id}` | admin, session only | delete a provider; `204` |
| GET | `/api/v1/tokens` | user | the user's API tokens, oldest first; see below |
| POST | `/api/v1/tokens` | user, session only | create an API token `{"name": "ci"}`; `201` |
| DELETE | `/api/v1/tokens/{id}` | user | revoke one of the user's tokens; `204`, or `404` |
| GET | `/api/v1/users` | admin | every user by name; see Users |
| POST | `/api/v1/users` | admin, session only | create a local user `{"username", "password", "role"}`; `201` |
| PATCH | `/api/v1/users/{id}` | admin, session only | change `{"role", "disabled", "password"}` (each optional); `200` with the user; a password reset ends their sessions and deletes their API tokens |
| DELETE | `/api/v1/users/{id}` | admin | delete a user with their sessions, tokens and webhooks; `204` |
| POST | `/api/v1/users/{id}/relink` | admin, session only | re-link SSO identity: merge `{"duplicate": <id>}` into this SSO user; `200` with the user (see Users) |
| GET | `/api/v1/users/{id}/environments` | admin | the environments a user may use `{"environments": [1, 3]}`; see Ownership |
| PUT | `/api/v1/users/{id}/environments` | admin | replace them `{"environments": [1, 3]}`; `200` with the stored list |
| GET | `/api/v1/audit` | session | the audit log, newest first, paged and filtered; see Audit log |
| POST | `/api/v1/backup` | admin, session only | download an encrypted backup of the server's data `{"passphrase"}`; see Backup |
| GET | `/api/v1/registries` | session | registry credentials for pulls, by name; see below |
| POST | `/api/v1/registries` | session | add registry credentials; `201` |
| GET | `/api/v1/registries/{id}` | session | one registry, without its password |
| PUT | `/api/v1/registries/{id}` | session | change a registry; a missing password keeps the stored one |
| DELETE | `/api/v1/registries/{id}` | session | delete a registry's credentials; `204` |
| GET | `/api/v1/registries/{id}/repositories` | session | the registry's repositories, paged (`?q=`, `?cursor=`); see Registry browsing |
| GET | `/api/v1/registries/{id}/tags` | session | a repository's tags (`?repository=`), sorted |
| GET | `/api/v1/registries/{id}/manifest` | session | a tag's digest, size, platforms and the tags sharing its digest (`?repository=&tag=`) |
| DELETE | `/api/v1/registries/{id}/tags` | admin | delete a tag (`?repository=&tag=&digest=`); `204` |
| GET | `/api/v1/webhooks` | session | notification webhooks, by name; see Notifications |
| POST | `/api/v1/webhooks` | session | add a webhook; `201` |
| GET | `/api/v1/webhooks/{id}` | session | one webhook, without its URL path or header value |
| PUT | `/api/v1/webhooks/{id}` | session | change a webhook; a missing `url` or `header_value` keeps the stored one |
| DELETE | `/api/v1/webhooks/{id}` | session | delete a webhook; `204` |
| POST | `/api/v1/webhooks/{id}/test` | session | send a test notification now; `{"ok": true}` or `{"ok": false, "error": "..."}` |
| POST | `/api/v1/environments/{env}/containers` | session | create (and start) a container; `201`; see Container create and recreate |
| GET | `/api/v1/environments/{env}/containers/{id}/spec` | session | a container's settings in the create shape |
| POST | `/api/v1/environments/{env}/containers/{id}/recreate` | session | replace a container, optionally pulling first or with changed settings |
| POST | `/api/v1/environments/{env}/user-containers` | user | create (and start) a container from a tenant spec; `201`; see User containers |
| GET | `/api/v1/environments/{env}/user-containers/{id}/spec` | user | an owned container's settings as a tenant spec |
| POST | `/api/v1/environments/{env}/user-containers/{id}/recreate` | user | pull the spec's image and replace an owned container with one built from the spec |
| POST | `/api/v1/environments/{env}/containers/{id}/update` | user | pull the container's image and recreate it if that brought a newer one; see Image updates |
| GET | `/api/v1/environments/{env}/containers/{id}/logs` | user | WebSocket: a container's logs, one JSON frame per line; see Container logs |
| GET | `/api/v1/environments/{env}/containers/{id}/stats` | user | WebSocket: a running container's usage, a sample about every second; see Stats |
| GET | `/api/v1/environments/{env}/containers/{id}/exec` | user | WebSocket: a command with a terminal in a running container (audited); see Container exec |
| GET | `/api/v1/environments/{env}/stats` | user | one usage sample of every running container, with totals; see Stats |
| GET | `/api/v1/environments/{env}/stats/summary` | user | the environment's CPU and memory totals from the latest collection; see Stats |
| GET | `/api/v1/environments/{env}/metrics` | user | the environment's usage history (a user's: of their containers); see Metrics |
| GET | `/api/v1/environments/{env}/containers/{id}/metrics` | user | one container's usage history; see Metrics |
| GET | `/api/v1/environments/{env}/metrics/live` | user | WebSocket: the environment's usage as each sample is taken (a user's: of their containers); see Metrics |
| GET | `/api/v1/environments/{env}/activity` | user | container events per hour for the last days (a user's: of their containers); see Activity |
| GET | `/api/v1/environments/{env}/allowance` | user | a user's allowance with what they use and what is left (admin: `?user=`); see Allowances |
| PUT | `/api/v1/environments/{env}/allowance?user={id}` | session | set a user's allowance in the environment; see Allowances |
| DELETE | `/api/v1/environments/{env}/allowance?user={id}` | session | remove it; `204`, `404` if there was none |
| GET | `/api/v1/environments/{env}/events` | user | WebSocket: the environment's Docker events as they happen; see Events |
| POST | `/api/v1/environments/{env}/images/pull` | session | pull `{"image": "nginx:1.29"}`, progress as JSON lines; see Image actions |
| POST | `/api/v1/environments/{env}/images/prune` | session | remove untagged images, or with `?all=true` every unused one |
| DELETE | `/api/v1/environments/{env}/images/{id}` | session | remove an image or tag (`?force=true`); `204` |
| POST | `/api/v1/environments/{env}/volumes` | user | create a volume; `201`; see Volume and network actions (users: Ownership) |
| POST | `/api/v1/environments/{env}/volumes/prune` | session | remove unused anonymous volumes, or with `?all=true` named ones too |
| POST | `/api/v1/environments/{env}/volumes/usage` | session | measure the volume sizes now; `204` once stored |
| GET | `/api/v1/environments/{env}/disk` | session | Docker's disk usage by kind and the disk's size; see Disk usage |
| POST | `/api/v1/environments/{env}/disk` | session | measure the disk usage now (at most once a minute); `204` once stored |
| DELETE | `/api/v1/environments/{env}/volumes/{name}` | user | remove a volume (`?force=true`); `204` |
| POST | `/api/v1/environments/{env}/networks` | user | create a network; `201` (users: Ownership) |
| POST | `/api/v1/environments/{env}/networks/prune` | session | remove custom networks no container uses |
| DELETE | `/api/v1/environments/{env}/networks/{id}` | user | remove a network by ID or name; `204` |
| POST | `/api/v1/stacks/check` | session | compose's errors for stack files `{"compose", "env"}` (writes nothing); see Stacks |
| GET | `/api/v1/environments/{env}/stacks` | session | the environment's compose stacks with container counts; see Stacks |
| POST | `/api/v1/environments/{env}/stacks` | session | create a stack `{"name", "compose", "env"}` (not deployed); `201` |
| GET | `/api/v1/environments/{env}/stacks/{name}` | session | a stack's files, container counts and containers by service |
| PUT | `/api/v1/environments/{env}/stacks/{name}` | session | replace a stack's files `{"compose", "env"}`; `204` |
| DELETE | `/api/v1/environments/{env}/stacks/{name}` | session | delete a stack that is down; `204` |
| POST | `/api/v1/environments/{env}/stacks/{name}/up` | session | deploy `{"pull": bool}`, compose output as JSON lines |
| POST | `/api/v1/environments/{env}/stacks/{name}/down` | session | stop and remove the containers `{"volumes": bool}`, output as JSON lines |
| POST | `/api/v1/environments/{env}/stacks/{name}/update` | session | pull the images and deploy, output as JSON lines; recorded in the update history |
| PUT | `/api/v1/environments/{env}/stacks/{name}/git` | session | take the compose file from a repository and read it now; see Stacks from git |
| DELETE | `/api/v1/environments/{env}/stacks/{name}/git` | session | detach from the repository, keeping the files; `204` |
| POST | `/api/v1/environments/{env}/stacks/{name}/git/pull` | session | get the files from the repository and deploy them, output as JSON lines |
| POST | `/api/v1/environments/{env}/git/test` | session | try a git source with a saved or entered credential, saving nothing → `{"commit"}`; see Stacks from git |
| POST | `/api/v1/environments/{env}/git/scan` | session | a git source's branches, tags and compose/env files at the head of its ref, saving nothing; see Stacks from git |
| GET | `/api/v1/git-credentials` | session | the git tokens and keys the user saved, without secrets; see Stacks from git |
| GET | `/api/v1/environments/{env}/stacks/{name}/git/env-example` | session | the repository's env example or env file (`env_example_path`, `env_path`, or else a `.env.example`) at the head of the ref, for the .env editor; see Stacks from git |
| GET | `/api/v1/environments/{env}/stacks/{name}/icon` | session | the stack's icon (PNG or SVG), `404` if none is set; see Icons |
| PUT | `/api/v1/environments/{env}/stacks/{name}/icon` | session | set the stack's icon: the file's bytes as the body → `{"icon": hash}`; see Icons |
| DELETE | `/api/v1/environments/{env}/stacks/{name}/icon` | session | remove the stack's icon (the UI shows the default) |
| GET | `/api/v1/environments/{env}/updates` | session | the last image update check; see Image updates |
| POST | `/api/v1/environments/{env}/updates/check` | session | check the environment's images now |
| GET | `/api/v1/environments/{env}/updates/history` | session | updates made through nudge, with the image each replaced |
| GET | `/api/v1/system/update` | admin | the server's version and update state; see Self-update |
| POST | `/api/v1/system/update/check` | admin | check the server's image now |
| POST | `/api/v1/system/update` | admin | update the server to the newest image of its tag |
| GET | `/api/v1/environments/{env}/agent/update` | admin | the agent's version and update state |
| POST | `/api/v1/environments/{env}/agent/update/check` | admin | check the agent's image now |
| POST | `/api/v1/environments/{env}/agent/update` | admin | update the agent to the newest image of its tag |
| GET | `/api/v1/environments/{env}/webhooks` | session | the deploy webhooks the user may see (`?container=` / `?stack=` name); see Webhooks |
| POST | `/api/v1/environments/{env}/webhooks` | session only | create a deploy webhook `{"name", "container" or "stack", "tag_filter"}`; `201` with its secret |
| DELETE | `/api/v1/environments/{env}/webhooks/{id}` | session | delete a deploy webhook and its runs; `204` |
| POST | `/api/v1/environments/{env}/webhooks/{id}/secret` | session only | new secret for a deploy webhook; the old one stops working at once |
| GET | `/api/v1/environments/{env}/webhooks/{id}/runs` | session | a deploy webhook's runs, newest first |
| POST | `/api/v1/hooks/{id}` | public (webhook secret) | trigger a deploy webhook: pull and redeploy its target; see Webhooks |
| GET | `/api/v1/deployments` | session | the deployments you may view (`?environment=` narrows), by name; see Deployments |
| POST | `/api/v1/deployments` | admin | create a deployment on a stack; `201`, you become its owner |
| GET | `/api/v1/deployments/{name}` | session | one deployment, with your `role` and what you `can` do |
| PATCH | `/api/v1/deployments/{name}` | session | change `description`, `variables` or `health` (maintainer) |
| DELETE | `/api/v1/deployments/{name}` | session | delete a deployment with its tokens and runs (owner); the stack stays; `204` |
| GET | `/api/v1/deployments/{name}/members` | session | members and their roles |
| POST | `/api/v1/deployments/{name}/members` | session | `{"username", "role"}` adds a member or changes their role (owner) |
| DELETE | `/api/v1/deployments/{name}/members/{user}` | session | remove a member by user id (owner); `204` |
| GET | `/api/v1/deployments/{name}/tokens` | session | deploy tokens, without their values (maintainer) |
| POST | `/api/v1/deployments/{name}/tokens` | session only | create a deploy token `{"name", "scopes", "expires_at"}`; `201` with its value, shown once |
| DELETE | `/api/v1/deployments/{name}/tokens/{id}` | session | revoke a deploy token; `204` |
| POST | `/api/v1/deployments/{name}/deploys` | session or deploy token (`deploy`) | queue a run `{"variables": {...}}`; `?wait=1` waits for it, `?stream=1` streams its progress; see Deployments |
| GET | `/api/v1/deployments/{name}/deploys` | session or deploy token (`runs:read`) | runs, newest first (the last 100) |
| GET | `/api/v1/deployments/{name}/deploys/{run}` | session or deploy token (`runs:read`) | one run |
| GET | `/api/v1/deployments/{name}/icon` | session (`view`) | the deployment's icon, `404` if none is set; see Icons |
| PUT | `/api/v1/deployments/{name}/icon` | session (`edit`) | set the deployment's icon: the file's bytes as the body → `{"icon": hash}`; see Icons |
| DELETE | `/api/v1/deployments/{name}/icon` | session (`edit`) | remove the deployment's icon |
| GET | `/api/v1/deployments/{name}/stack-icon` | session (`view`) | the icon of the deployment's stack, `404` if none is set; see Icons |

"session" means a session cookie or an API token.

Add a row (and a section below, for anything non-trivial) with every new endpoint.

### Single sign-on
With OpenID Connect providers configured (docs/config/server.md, Single sign-on):

- `GET /api/v1/auth/methods` answers
  `{"password": true, "providers": [{"id": "authestra", "name": "Authestra"}]}`, the enabled
  providers with the `NUDGE_OIDC_*` one (id `env`) first; `password` is false with
  `NUDGE_PASSWORD_LOGIN=false`.
- `GET /api/v1/auth/oidc/{provider}/login?redirect=/path` sets a binding cookie `nudge_oidc`
  (`HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/api/v1/auth/oidc`, 10 minutes) and
  answers `302` to the provider. `redirect` must be a path on this site, else `/`.
- `GET /api/v1/auth/oidc/{provider}/callback?state=...&code=...` needs the state (one use, 10
  minutes, of a login started at this provider, unchanged since) and the binding cookie of
  the browser that started the login. Success sets the
  session cookie and answers `302` to the saved path. A failure answers `302` to
  `/login?error=sso`; a valid sign-in without the admin or user role (or without `mfa` in `amr`
  when MFA is required) answers a `403` page. Both are audited under the route with
  the subject as target. A sign-in refused for having
  no role also ends every session and deletes every API token, deploy webhook and deploy
  token of that SSO user (if they signed in before); its audit entry names the nudge user
  and says how many were revoked.
  Every attempt counts against the per-IP credential limit until it succeeds.
- `GET /api/v1/auth/oidc/login` and `GET /api/v1/auth/oidc/callback` do the same for the
  `NUDGE_OIDC_*` provider.
- The session cookie stays `SameSite=Strict`: the callback's redirect follows the
  provider's cross-site navigation, so the cookie isn't sent with that one request, but it
  loads only the web UI, whose own API calls are same-site.
- With any provider enabled, `POST /api/v1/setup` answers `403`, and `GET /api/v1/setup`
  always `{"needed":false}`.
- The `oidc` routes of an unknown or disabled provider are `404`.

### SSO providers
Admin only. The writes need a session (API tokens get `403`, like other routes that decide
who can sign in) and are audited; the audit target names the provider and, when users lost
access, how much was revoked.

A provider is
`{"id": "authestra", "name": "Authestra", "issuer": "https://auth.example.net", "client_id": "nudge", "admin_role": "admin", "user_role": "user", "require_mfa": false, "session_ttl_minutes": 720, "enabled": true, "read_only": false, "secret_unreadable": false, "callback_url": "https://nudge.example.net/api/v1/auth/oidc/authestra/callback", "created_at": "...", "updated_at": "..."}`.
`client_secret` is write-only: no answer ever has it. `read_only` marks the `NUDGE_OIDC_*`
provider (id `env`, no timestamps), which `PUT` and `DELETE` refuse with `409`.
`secret_unreadable` means the stored secret can't be decrypted (another `secret.key`): the
provider is out of use until a `PUT` gives the secret again.

- `GET /api/v1/oidc-providers` also has `callback_prefix`, what a new provider's callback URL
  starts with (its id and `/callback` follow), empty without an `https://` public URL.
- `POST` takes `name`, `issuer` (`https://`), `client_id`, `client_secret`, `admin_role` (all
  required), `id` (lowercase letters, digits and dashes, up to 40; by default from the name;
  fixed from then on, as it is in the callback URL), `user_role` (empty signs in admins only),
  `require_mfa`, `session_ttl_minutes` (5 to 43200, default 720) and `enabled` (default true).
  `400` on invalid input or without an `https://` public URL; `409` if another provider has
  the id, the name or the issuer: there is one provider per issuer.
- `PUT` takes the same without `id`. A missing `client_secret` keeps the stored one (`400` if
  `issuer` or `client_id` changes: the secret must be given again); a missing `enabled` keeps
  the state; a missing `session_ttl_minutes` is 720.
- `enabled: false`, another `issuer` and `DELETE` take the provider away from its users: in
  one transaction all their sessions end and their API tokens are deleted. Their accounts
  stay. `409` if that would leave no enabled admin able to sign in (a local admin with a
  password, or an SSO admin of a provider still enabled), or no enabled provider with
  `NUDGE_PASSWORD_LOGIN=false`. Other changes apply from the next login.

### Setup and login
`POST /api/v1/setup` and `POST /api/v1/auth/login` take
`{"username": "admin", "password": "..."}` (setup also `"token"`, see below) and answer with the user
`{"id": 1, "username": "admin", "created_at": "2026-10-24T12:00:00Z", "role": "admin", "admin": true, "sso": false}`
(`201` for setup,
`200` for login) plus the session cookie: `HttpOnly`, `SameSite=Strict`, `Path=/`,
`Secure` when nudge serves TLS or `NUDGE_PUBLIC_URL` is `https://`, else when the request
came over HTTPS (or with `X-Forwarded-Proto: https` from a trusted proxy,
`NUDGE_TRUSTED_PROXIES`),
valid for 7 days. `GET /api/v1/auth/me` returns the same user object. `admin` says
whether the user may use the admin routes (`role` is `admin`); the web UI hides
admin-only pages and actions when it is false. `sso` says the user signs in through
single sign-on and has no password in nudge. Setup creates an admin.

- Setup needs `"token"`: the setup token the server logs at start while no user exists
  (docs/config/server.md, First user). A missing or wrong token is
  `403 {"error":"wrong setup token: the server logs it at start"}`, checked before anything else.
- Setup works only while no user exists, else `409`. The username is 1 to 64 bytes
  without control characters or surrounding spaces; the password at least 8 characters
  (at most 1024 bytes). Invalid input is `400` with the reason.
- Usernames are case-insensitive. A wrong password and an unknown user both get
  `401 {"error":"invalid username or password"}`.
- Failed logins block nobody: nudge has no lockout and no login rate limit, so an attacker
  can't lock an account or learn from the answer that a username exists. Limits and bans
  belong in front of nudge (a reverse proxy, fail2ban): a failure is logged as `login
  failed` with the client IP. That IP is the TCP peer, or behind a proxy listed in
  `NUDGE_TRUSTED_PROXIES` the client it names in `X-Forwarded-For` (docs/config/server.md,
  Trusted proxies); behind an unlisted proxy all clients share the proxy's IP.
- When too many logins wait for a password check, login answers `503` with
  `Retry-After: 1`.

`POST /api/v1/auth/password` with `{"current": "...", "new": "...", "revoke_tokens": true}`
changes the signed-in user's own password and answers `204`. It ends the user's other
sessions; the one that asked stays. With `"revoke_tokens": true` it also deletes the user's
API tokens (a stolen session could have minted one); without it they keep working. The web
UI sends `true` unless the user unticks it. Session only: an API token gets `403`, so a
leaked token can't take over the account. A wrong current password is
`403 {"error":"the current password is wrong"}` and, like a failed login, blocks nobody; a new password that breaks the rules above, or an
SSO user (no password in nudge), is `400`; `409` if an admin reset the password while it
was checked. Audited without the passwords.

### Tokens
`POST /api/v1/tokens` with `{"name": "ci"}` answers `201` with
`{"id": 1, "name": "ci", "prefix": "nudge_AB12", "created_at": "2026-10-24T12:00:00Z",
"last_used_at": null, "token": "nudge_AB12..."}`. `token` appears only in this response;
nudge stores its SHA-256 hash. `GET /api/v1/tokens` lists the same objects without
`token`.

- A token acts as the user who created it, on every route except the session-only ones;
  there are no scopes. Creating a token is session-only: with an API token
  `POST /api/v1/tokens` answers `403 {"error":"API tokens can't do this; sign in to the
  web UI"}` (an unknown token is still `401`), so a leaked token can't mint one that
  outlives its revocation. The refusal shows up in the audit log under the token's name.
  Listing and revoking tokens work with a token.
- Names are 1 to 64 bytes without control characters or surrounding spaces, unique per
  user (`409` otherwise). A user can hold at most 100 tokens (`409` beyond that).
- `last_used_at` is updated at most once a minute.
- Deleting a user deletes their tokens.

### Users
`GET /api/v1/users` lists
`{"id": 2, "username": "bob", "role": "user", "disabled": false, "sso": false,
"display_name": "", "email": "", "created_at": "..."}` by username.

- `POST /api/v1/users` creates a local user with a password (the rules of setup) and a
  role, `admin` or `user`; a taken name is `409`.
- `PATCH /api/v1/users/{id}` changes the given fields only. Disabling ends the user's
  sessions; their API tokens, deploy tokens and deploy webhooks stop working until they
  are enabled again, and they can't log in (`401`, as for a wrong password). A password
  reset ends their sessions too.
- SSO users get their role from the provider on every login: changing it, or setting a
  password, is `400`; they can be disabled (their next login gets a 403 page).
- With password login off (`NUDGE_PASSWORD_LOGIN=false`) the local break-glass `admin`
  can't be demoted, disabled or deleted either (`409`); its password can be reset.
- The last enabled admin can't be demoted, disabled or deleted: `409`. Concurrent changes
  can't get around this (each change checks it in the statement that writes).
- Creating a user and changing one are session-only, as a password is a credential.
  So are the other routes that mint a credential: creating an agent environment or a join
  token, creating a deploy webhook or rotating its secret, and creating a deploy token.
- `DELETE /api/v1/users/{id}` removes the user and everything they own: sessions, API
  tokens, deploy tokens, deploy webhooks and deployment memberships.
- `POST /api/v1/users/{id}/relink` `{"duplicate": 7}` re-links an SSO identity: when
  the provider's issuer or subject changed (a new provider), the next login created a
  duplicate (`name-2`). In one transaction the duplicate is deleted (its sessions end,
  so an admin signed in as the duplicate logs in again) and `{id}` takes its issuer,
  subject, display name, email and role; `{id}` keeps its name, disabled flag and
  everything it owns. The admin picks both users; nudge never matches them by email.
  - Both must be SSO users and different (else `400`; an unknown `{id}` is `404`, an
    unknown duplicate `400`).
  - Nothing the duplicate owns is moved: a duplicate with API tokens, environment
    access, allowances, pulled images, deployment memberships, deploy tokens or deploy
    webhooks is `409` naming them; remove them first. (Containers, volumes and networks
    carry their creator's owner key and can't be moved; a user only creates them while it
    has environment access.)
  - A merge that leaves no enabled admin is `409`.
  - Session-only: it decides whose login signs in as the user. Audited with the target
    `<duplicate> into <user>`.
- Every change is in the audit log with the username as the target.

### Environments
An environment is a Docker host; `{env}` in paths is its numeric `id`.
`GET /api/v1/environments` answers
`[{"id": 1, "name": "local", "kind": "local", "online": true, "created_at": "...", "last_seen_at": "..."}]`.
`kind` is `local` (the server's own Docker socket) or `agent` (a remote host running
`nudge agent`). Agent environments also carry `"agent": {"enrolled": true, "version":
"..."}`: whether an agent holds credentials, and the version it reported. While its tunnel
is up, `agent` also has `address` (the IP the tunnel came from; behind
`NUDGE_TRUSTED_PROXIES` the forwarded client IP; answered to admins only) and `rtt_ms`
(round trip of the last yamux ping, taken at connect and every 30 s, in ms to 0.1; kept
in memory only, absent until the first ping answers). `online` comes
from pinging each host (3 s timeout) during the request; `last_seen_at` is the last time
the host answered (updated at most once a minute, `null` if it never did).

`GET /api/v1/environments/{env}` adds the host's details under `docker`:
`{"name": "host1", "version": "28.5.1", "api_version": "1.51", "min_api_version": "1.24",
"os": "Debian GNU/Linux 13", "os_type": "linux", "kernel_version": "6.8.0",
"architecture": "x86_64", "ncpu": 8, "mem_total": 17179869184, "containers": 5,
"containers_running": 3, "containers_paused": 0, "containers_stopped": 2, "images": 7,
"storage_driver": "overlay2", "docker_root_dir": "/var/lib/docker"}`
(`mem_total` in bytes). Only these fields are passed on; Docker's proxy and registry
settings are not.

### Nginx Proxy Manager connections

Admin only. The nudge server contacts NPM directly, including for agent environments.
Use the management origin reachable from the server. Prefer HTTPS because plain HTTP
exposes credentials to anyone able to observe the connection. Supported NPM version
is 2.17.1. Use a dedicated email/password account without an interactive second factor.

- `GET /api/v1/environments/{env}/npm` returns the saved `url` and `identity` (both
  empty before setup). It does not contact NPM.
- `PUT /api/v1/environments/{env}/npm` takes
  `{"url":"https://npm.example.org","identity":"bot@example.org","password":"..."}`.
  Only HTTP(S) origins without embedded credentials, path, query or fragment are accepted.
  The server checks the version before logging in and saves only after success.
- `POST /api/v1/environments/{env}/npm/test` accepts the same body, checks the
  connection and leaves storage unchanged.

Both writes return the tested URL and identity with `200`. Omit the password or send an
empty value to reuse the saved password for the same environment, URL and account.
A change of URL or account requires a fresh password. Redirects are refused.
Passwords, JWTs and raw upstream errors are never returned. Errors include `400` for
invalid settings or missing credentials, `404` for an unknown environment, `502` for
version mismatch, authentication failure or invalid upstream response, and `504` for timeout.

### NPM proxy hosts

Admin only. All paths below start with
`/api/v1/environments/{env}/npm/proxy-hosts`. nudge reads the configured NPM instance
on each request. The service account needs proxy host management and permission to
read certificates and access lists.

- `GET` lists hosts, and `GET /{id}` returns a single host. Each includes the writable
  fields below plus `id`, `enabled` and `meta.nginx_online` when reported by NPM.
- `GET /choices` returns `certificates` (ID, `nice_name`, `domain_names`) and
  `access_lists` (ID and `name`). No private keys, provider credentials or access
  list users are included.
- `POST` creates a host (`201`). `PUT /{id}` replaces its editable settings (`200`).
  Both return the host. A minimal body is
  `{"domain_names":["app.example.org"],"forward_scheme":"http","forward_host":"web","forward_port":8080}`.
  Ports are 1–65535 and schemes are `http` or `https`. Send the full settings on
  update. Omitted options default to false, zero or empty.
- `POST /{id}/enable`, `POST /{id}/disable` and `DELETE /{id}` return `204`.

Set `access_list_id` and `certificate_id` to existing numeric IDs or zero for
public access and no certificate respectively. Switches are `ssl_forced`,
`http2_support`, `hsts_enabled`, `hsts_subdomains`, `trust_forwarded_proto`,
`block_exploits`, `caching_enabled` and `allow_websocket_upgrade`. Only trust forwarded
protocol headers behind a proxy that overwrites them. `advanced_config` contains
nginx directives applied by NPM. Each entry in `locations` needs a `path` and the
three forward fields. It may have an `id`, `forward_path`, `access_list_id` and
its own `advanced_config`.

Invalid settings yield `400`, missing resources `404`, conflicts or an unconfigured
connection `409`, upstream failures `502` and timeouts `504`. After a timeout, refresh
the list before retrying a write. NPM may already have applied it.

### NPM routing

Admin only. Use `/api/v1/environments/{env}/npm/routing/{kind}` with one of
the following resource names. The management server never opens listener ports.

- `redirection-hosts` takes `domain_names`, `forward_scheme` (auto, http or https),
  `forward_domain_name`, `forward_http_code` (300–308), `preserve_path` and `block_exploits`.
- `dead-hosts` takes `domain_names` and serves HTTP 404. Both web types accept
  `ssl_forced`, `http2_support`, `hsts_enabled`, `hsts_subdomains` and `advanced_config`.
- `streams` takes `incoming_port`, `forwarding_host`, `forwarding_port`, `tcp_forwarding`
  and `udp_forwarding`. Ports range from 1 to 65535. Enable at least one protocol.
  Publish the desired TCP or UDP port on the NPM host separately.

All three support an existing `certificate_id` or zero. `GET` reads the live list
with IDs and enabled status. `POST` creates a rule (201). `PUT /{id}` replaces
the editable fields (200). Send the full settings on edit. Both writes return the
rule. `DELETE /{id}` removes it (204). Unsupported kinds and invalid settings return
400. The remaining errors follow the proxy host API.

### NPM certificates

Admin only. Paths below start with
`/api/v1/environments/{env}/npm/certificates`. NPM 2.17.1 handles ACME, key storage
and renewals. Use HTTPS between the browser, nudge and NPM. nudge passes uploaded PEMs
and DNS credentials through memory without writing them to its database or returning
them to the client.

- `GET` lists live certificates. Each has `id`, `nice_name`, `provider`, `domain_names`
  and `expires_on` (UTC RFC3339, empty if unknown). Zone-less NPM timestamps are
  interpreted as UTC. Configure NPM for UTC to avoid ambiguity.
- `GET /dns-providers` returns the instance's provider list. Each item contains
  `id`, `name` and `fields` (recognized DNS option names from its template).
- `POST` creates a certificate and returns `201` with `{"id":7}`. The JSON limit is 64 KiB.
  For Let's Encrypt HTTP challenges send
  `{"provider":"letsencrypt","domain_names":["example.org"]}`. NPM uses the service
  account email. Port 80 must reach NPM. Wildcard names require DNS.
- For DNS add `dns_provider` (for example `cloudflare`), `dns_provider_credentials`
  (the provider configuration as a string, e.g. `dns_cloudflare_api_token = <token>`)
  and optionally `propagation_seconds` (nonnegative integer). NPM retains credentials
  for future renewals.
- For uploads use `provider` = `other`, `nice_name`, `certificate`, `certificate_key`
  and optionally `intermediate_certificate`. The latter three are PEM strings.
  The private key must match and be unencrypted. NPM creates an entry before the
  upload. If the second step fails, inspect the reported ID before retrying.
- `POST /{id}/renew` requests a Let's Encrypt renewal. `DELETE /{id}` removes a certificate.
  Both return `204` on success.

Invalid inputs and rejected challenges can return `400`. Missing resources return
`404`, conflicts and missing connections `409`, other upstream failures `502` and
timeouts `504`. Issuance and renewal may take minutes. If a request times out,
refresh before retrying because NPM can finish after the client disconnects.

### User containers
Users create and change containers only through a tenant spec, which the server turns into
Docker's settings itself (api/tenant.go). Admins may use these routes too; the admin spec
above stays admin-only.

```json
{"image": "nginx:1.29", "name": "web", "command": [], "entrypoint": [], "env": ["MODE=prod"],
 "cpus_milli": 500, "memory_bytes": 268435456,
 "ports": [{"host_port": 0, "container_port": 80, "protocol": "tcp"}],
 "mounts": [{"volume": "u3-data", "target": "/data", "read_only": false}],
 "networks": ["u3-front"], "restart_policy": "unless-stopped",
 "healthcheck": {"command": ["/bin/check"], "interval_seconds": 30, "timeout_seconds": 5,
                 "start_period_seconds": 10, "retries": 3},
 "labels": {"app": "web"}}
```

- The JSON is decoded strictly: any other field (`privileged`, `cap_add`, `binds`,
  `network_mode`, `pid`, `devices`, `security_opt`, `runtime`, `cgroup_parent`,
  `volumes_from`, a mount's `type`, …) is `400 unknown field "…"`. Invalid values are `400`
  with a message per field, like the admin spec.
- `image` is a reference, never an image ID. `name` is required on create and gets the
  user's `u<id>-` prefix; on a recreate an empty one keeps the name. `cpus_milli` (at most
  1000000) and `memory_bytes` (6 MiB to 1 TiB) are required. At most 64 ports, mounts,
  networks and labels and 256 environment entries; labels in Docker's `com.docker.`
  namespace (compose projects) are refused like nudge's own, and so are labels starting
  with a prefix of `NUDGE_TENANT_DENIED_LABELS` (reverse proxies, updaters; see
  docs/config/server.md), also when the image sets them (400). `host_port` 0 takes the lowest free port of
  the user's range. `mounts` name the user's own volumes; `networks` the user's own
  networks by name (empty: their default network). `healthcheck` runs its command in exec
  form; null keeps the image's.
- The server sets, and nobody can change: capabilities Docker's default without
  `NET_RAW`, `no-new-privileges`, 512 processes, the `json-file` log driver with
  `max-size` 10m and `max-file` 3, an init process, a private IPC namespace, swap no larger
  than the memory limit, no binds, no devices, the default seccomp and AppArmor profiles,
  and the owner label. With the server's tenant settings (docs/config/server.md, "Hosting
  other users") also the user's cgroup parent, the sandboxed runtime and a disk cap on
  the writable layer (where the storage driver supports it).
- With a runtime configured, a daemon that doesn't list it is `409` on create, recreate
  and update. Starting or restarting a user's container is `409` when the daemon lacks
  the runtime, or the container wasn't made with the current tenant settings (its runtime,
  cgroup parent or, where the storage driver can set one, disk cap differ): recreate it.
- The image is always pulled first, without any stored registry credentials (so only
  public images), and must fit the allowance (its image patterns and disk). An image that
  sets a label in the `net.zefirlabs.nudge.` namespace is refused, and so is one with a
  `VOLUME` no mount covers (`fields.mounts` names the paths): Docker would make an
  anonymous volume nobody owns. An image from a registry outside the server's
  `NUDGE_USER_REGISTRIES` is `403` and never pulled (docs/config/server.md, "Registries
  users can pull from"); this holds for every user's pull, also updates and deploy webhooks.
- Someone else's volume or network is `400` on its field; going over the allowance or
  outside the port range is `409`.
- `POST .../user-containers` with a spec plus `"start": true` answers `201` with
  `{"id", "warnings"}`. `POST .../user-containers/{id}/recreate` with a spec pulls, then
  replaces the container like the admin recreate (stop, rename aside, create, start,
  remove; rolled back on failure) and answers `200`.
- A user's container is always rebuilt by the builder, whatever the path: an image update
  (`.../containers/{id}/update`, deploy webhooks) and an admin recreate without a spec read
  its settings back as a tenant spec and build it again. An admin recreate with the admin
  spec is `409` for a user's container. The tenant spec and recreate routes answer `409` for an admin's
  container (the builder would drop its binds, capabilities and devices), and an update
  of a user's container whose old image is gone is `409` (recreate it with its spec).

### Ownership
Users (role `user`) reach only what is theirs; admins reach everything.

- **Environments.** An admin chooses the environments each user may use
  (`PUT /api/v1/users/{id}/environments` with every id; an unknown id is `400` and
  changes nothing; the Users page has an Environments form). `GET /api/v1/environments`
  lists only those to the user, and every route under any other environment is `404
  environment not found`. Deleting an environment or the user removes the grant.
- **Owner label.** A container, volume or network a user creates carries the label
  `net.zefirlabs.nudge.owner=<owner key>`, set by the server. The owner key is random per
  user (not the user id, which SQLite can hand to a later user). Objects without it
  (created by an admin, by a stack or outside nudge) are the admins'. Labels starting
  with `net.zefirlabs.nudge.` are reserved: a create that sets one is `400` (for
  containers a field error on `labels`). The container spec leaves them out, and a
  recreate keeps the old container's.
- **What a user reaches**, marked *user* in the table: the container, volume and network
  lists, details and removal, container start/stop/restart/kill, update, logs, stats and
  exec, the environment's stats, summary and events, and the environment's details. Lists
  hold only their objects; another user's or an admin's object is `404 ... not found`,
  as if it did not exist. A container counts as theirs only if its image sets no owner
  label (Docker copies an image's labels onto its containers, so an image could otherwise
  hand a user a container an admin runs from it). Creating containers, recreating,
  images, stacks, prunes, updates checks and webhooks stay with admins for now. Their own allowance
  (see Allowances) is open to them too.
- **Networks and volumes.** Giving a user an environment creates their default bridge
  network `nudge-u-<user id>` there (best effort: an offline environment, or a network of
  that name they don't own, is logged and the access is kept). Users create more through
  the usual create routes, with limits: networks are `bridge` only, without `options`,
  `subnet`/`gateway`/`ip_range` (Docker picks the subnet), `ipv6` or `attachable`, and
  at most 8 per environment, the default one included (each takes a subnet from the
  daemon's pools; `409` past it). The server names the Linux bridge of every user's
  network `nudge` and ten hex digits (driver option `com.docker.network.bridge.name`) so
  the host's firewall can match users' traffic (docs/config/server.md, "Network");
  volumes are `local` only, without `options` (`o=bind` with `device=` would mount a host
  path). `name` is required, and the server prefixes it with `u<user id>-`, so `{"name":
  "data"}` from user 7 creates `u7-data` (the prefixed name is what the lists, details and
  removal use). A refused field is `400` before Docker is asked; a volume of that name
  someone else owns (a deleted user's leftover, user ids can come back) is `409`, never
  handed over. Removing a user removes none of their objects; an admin sees what's left.
- **Totals.** For a user, `GET /api/v1/environments/{env}` counts only their containers
  (`images` is `0`, `name` and `docker_root_dir` are empty), the stats overview and
  summary add up only their containers, and a network's detail lists only their
  containers attached to it.
- **Events.** A user's event stream has only the events of their own containers: no
  volume, network, image or daemon events (they carry no owner), and none of a container
  that was already gone when the stream first saw it.

### Allowances
An admin gives each user (role `user`) an allowance per environment: what all their
containers there may take together. Admins and their containers have none.

`PUT /api/v1/environments/{env}/allowance?user={id}` takes and answers
`{"cpus_milli": 1000, "memory_bytes": 8589934592, "disk_bytes": 21474836480,
"max_containers": 5, "port_min": 8000, "port_max": 8009, "images": []}` (the answer adds
`updated_at`). Every field is required and not negative; `port_min`..`port_max` are the
host ports the user may publish (both `0`: none). `images` are patterns (`path.Match`
syntax) of the images they may run, matched against the reference or its repository
(`nginx` allows `nginx:1.29`, `ghcr.io/me/*` everything under it); empty allows any. An
invalid allowance is `400` with `fields` (`port_max`, `images.0`), an admin as the user is
`400 admins have no allowance`.

`GET /api/v1/environments/{env}/allowance` answers a user's own (an admin passes
`?user=`; a user asking for someone else is `403`): `{"user": 2, "limits": {...} | null,
"used": {"cpus_milli", "memory_bytes", "disk_bytes", "containers"}, "left": {...} | null}`.
It asks the environment's Docker host, so an offline one answers like any Docker call.

**The check.** Before a user's container is created, recreated, updated (the API or a
deploy webhook), started or restarted, nudge adds up the CPU and memory limits of all
their containers in the environment, running or not (a stopped container can start), and
refuses with `409 over your allowance: ...` if the new total is over:
- Without an allowance a user's container can't be created or started (`409 you have no
  allowance in this environment`).
- The container needs a CPU and a memory limit; an existing one without counts as the
  whole allowance. A recreate leaves the old container out, so a bigger limit counts as
  the difference.
- The container count includes it.
- A user's container can't run an image that sets a `com.docker.compose.` label (`400`), which
  would count it as part of an admin's stack.
- A user's container can't run an image that sets a `net.zefirlabs.nudge.` label (`400`):
  it would make the container the admins' and escape every later check.
- Host ports must be in the range; a binding without a host port gets the lowest one in
  the range that no container uses.
- Disk: the writable layers of their containers, the volumes they own or their containers
  mount (anonymous ones from an image's `VOLUME` too; sizes from the last volume
  measurement) and the images their pulls brought. Once that reaches the allowance, creates,
  recreates and pulls are refused (a start is not). An image a user's pull brings counts
  toward their disk (an image already on the host does not); if it takes them over it is
  removed again and the change refused. A user's pulls run one at a time.
  After an update, the image the container ran before is removed if their pull brought it
  and nothing else uses it. Disk is not enforced by the kernel (yet).
- Checks of one user in one environment run one at a time, through the create or start
  they allow, so two parallel creates can't both fit in what is left for one.

### Agent environments
- `POST /api/v1/environments` `{"name": "nas", "kind": "agent"}` creates an agent
  environment (`kind` must be `agent`: the local one is created automatically) and answers
  `201` with the environment plus its join token:
  `"join_token": {"token": "nudge_join_…", "expires_at": "...", "docker_run": "docker run -d … nudge-agent:latest agent", "compose": "services:\n  nudge-agent: …"}`.
  `docker_run` starts the agent on the remote host, and `compose` is the same agent as a
  compose file (deploy/agent.compose.yml with the values filled in, quoted and with `$`
  escaped). In both, `NUDGE_SERVER_URL` is
  `NUDGE_PUBLIC_URL`, or when that is unset the request's host (`https://` over TLS or
  with `X-Forwarded-Proto: https` from a trusted proxy). Names follow the token
  rules (1 to 64 bytes, no control characters or surrounding spaces); `409` if taken.
- `POST /api/v1/environments/{env}/join-tokens` replaces the environment's join token
  (`201`, same object as `join_token`), for an agent that never enrolled or lost its
  credentials. Existing credentials keep working until a new agent enrolls.
- Creating an agent environment and creating a join token are session-only: an API token
  gets `403`, since an agent enrolled with the join token keeps its credentials after the
  API token is revoked.
- `DELETE /api/v1/environments/{env}/credentials` revokes the agent: deletes its
  credentials and any pending join token (`204`). The environment stays.
  Both answer `409` for a non-agent environment.
- `DELETE /api/v1/environments/{env}`, admins only (`403` otherwise), removes an agent
  environment from nudge (`204`): its agent is disconnected and its credentials, join
  token, stack files, deploy webhooks and update results are deleted. Nothing on the
  host changes; its containers keep running. `409` for the local environment or while a
  stack change runs there.
- `POST /api/v1/agents/enroll` `{"join_token": "nudge_join_…"}`, public (the join token is
  the credential), answers `201` `{"environment_id": 2, "agent_id": "agt_…", "agent_secret":
  "nudge_agent_…"}` and replaces any credentials the environment had. The secret is shown
  only this once. Unknown, used and expired tokens all answer `401`.
- `GET /api/v1/agents/connect` (WebSocket), public: the agent authenticates with HTTP
  Basic auth, its agent ID as the user name and its secret as the password, checked
  before the upgrade (missing or wrong credentials answer `401`). Then the tunnel
  handshake runs (docs/architecture.md) and the request lasts as long as the tunnel. One
  tunnel per agent: a new connection closes the previous one, and revoking the
  credentials or enrolling again closes it too. While the tunnel is up the environment is
  `"online": true` and every environment endpoint works as for `local`; without one,
  Docker endpoints answer `503` `{"error": "the environment is offline"}`. The agent's
  version (`agent.version`) and `last_seen_at` are recorded at connect, `last_seen_at`
  again at disconnect.

Join tokens and agent secrets are 32 random bytes; nudge stores their SHA-256. A join
token works once, within 24 h.

### Containers, images, volumes and networks
Read-only lists and details of an environment's resources. Responses are nudge's own
types, stable across Docker versions; times are RFC 3339 in UTC, or `null` when Docker
doesn't know them (a container that never started has `"started_at": null`). Lists and
maps are `[]` and `{}`, never `null`.

`{id}` is an ID or a name; image references may contain `/`, encoded as `%2F`
(`/images/ghcr.io%2Forg%2Fapp:1.2`). An `{id}` with other characters, or an object that
doesn't exist, answers `404` `{"error": "container not found"}` (or `image`, `volume`,
`network`).

- `GET /api/v1/environments/{env}/containers` lists every container, running or not;
  `?state=running` (or `created`, `paused`, `restarting`, `removing`, `exited`, `dead`)
  filters by state, other values answer `400`. Each item:
  `{"id": "abc123…", "name": "web", "image": "nginx:1.29", "image_id": "sha256:…",
  "command": "nginx -g 'daemon off;'", "created_at": "...", "state": "running",
  "status": "Up 2 hours", "health": "healthy", "ports": [{"private_port": 80,
  "protocol": "tcp", "host_ip": "0.0.0.0", "public_port": 8080}], "labels": {},
  "networks": ["front"], "mounts": [{"type": "volume", "name": "data", "source": "...",
  "destination": "/data", "rw": true}]}`. `health` is `""` without a health check; an
  unpublished port has `"host_ip": ""` and `"public_port": 0`.
- `GET /api/v1/environments/{env}/containers/{id}`:
  `{"id", "name", "image", "image_id", "created_at", "state": {"status", "running",
  "paused", "restarting", "oom_killed", "dead", "pid", "exit_code", "error", "started_at",
  "finished_at", "health"}, "restart_count", "path", "args", "config": {"hostname",
  "user", "env", "cmd", "entrypoint", "working_dir", "exposed_ports", "labels", "tty"},
  "restart_policy": {"name", "maximum_retry_count"}, "network_mode", "privileged",
  "ports", "mounts", "networks": [{"name", "network_id", "ip_address", "gateway",
  "mac_address", "aliases"}]}`. `config.env`, `path`, `args`, `config.cmd` and labels are
  returned as Docker reports them, values included: anyone with API access sees secrets
  passed that way (as they could through the Docker socket).
- `GET /api/v1/environments/{env}/images`: `[{"id": "sha256:…", "tags": ["nginx:1.29"],
  "digests": ["nginx@sha256:…"], "created_at": "...", "size": 1000, "labels": {},
  "dangling": false}]`; `dangling` images have no tag.
- `GET /api/v1/environments/{env}/images/{id}`: `{"id", "tags", "digests", "created_at",
  "size", "author", "comment", "architecture", "variant", "os", "config": {"user", "env",
  "cmd", "entrypoint", "working_dir", "exposed_ports", "volumes", "labels"}, "layers"}`.
- `GET /api/v1/environments/{env}/volumes` and `/volumes/{name}`, sorted by name:
  `{"name": "data", "driver": "local", "mountpoint": "/var/lib/docker/volumes/data/_data",
  "scope": "local", "created_at": "...", "labels": {}, "size": 4096, "size_measured_at":
  "..."}`. Driver options are left out: CIFS and NFS volumes keep their mount credentials
  there. `size` (bytes) is the last background measurement (`-usage-interval`): `null`
  with a null `size_measured_at` before the first one, `null` with a time when the driver
  can't report sizes. Volumes created since are not measured yet.
- `GET /api/v1/environments/{env}/networks`, sorted by name: `{"id", "name", "driver",
  "scope", "created_at", "internal", "attachable", "ingress", "ipam": [{"subnet":
  "172.18.0.0/16", "ip_range": "", "gateway": "172.18.0.1"}], "labels"}`.
  `/networks/{id}` adds `"options": {}` (driver options such as the bridge name or
  macvlan parent; unlike volume options they hold no credentials) and `"containers": [{"id",
  "name", "ipv4_address", "ipv6_address", "mac_address"}]` (addresses with prefix length).

### Container actions
Each answers `204` with no body once Docker has done it (a request whose client goes away
still completes), `404` for an unknown container
(as above), and `409` with the reason when the container's state doesn't allow it.

- `POST /api/v1/environments/{env}/containers/{id}/start`.
- `POST .../containers/{id}/stop` and `.../restart`: `?timeout=` (0 to 600 seconds) is how
  long Docker waits before killing the container; without it the container's own stop
  timeout applies (10 s unless it sets another). The request waits up to the timeout plus
  10 s, or 2 minutes without one, then answers `504` (Docker carries on).
- `POST .../containers/{id}/kill`: sends `?signal=` (a name such as `SIGHUP` or `HUP`, or
  a number; default `SIGKILL`), `400` for a signal Docker doesn't know. `409` if the
  container isn't running.
- `DELETE /api/v1/environments/{env}/containers/{id}`: `?force=true` kills a running
  container first (without it a running container answers `409`), `?volumes=true` also
  removes its anonymous volumes. Invalid `timeout`, `signal`, `force` or `volumes` values
  answer `400`.

### Container create and recreate
A container spec is nudge's own subset of Docker's settings:

```json
{"image": "nginx:1.29", "name": "web", "command": ["nginx", "-g", "daemon off;"],
 "env": ["MODE=prod"],
 "ports": [{"host_ip": "", "host_port": 8080, "container_port": 80, "protocol": "tcp"}],
 "mounts": [{"type": "volume", "source": "data", "target": "/data", "read_only": false},
            {"type": "bind", "source": "/srv/conf", "target": "/etc/app", "read_only": true}],
 "networks": ["front", "back"], "restart_policy": "unless-stopped", "labels": {"app": "web"}}
```

Only `image` (a reference or an image ID) is required. An empty `command` uses the image's;
`host_ip` empty publishes on every address and `host_port` 0 picks a free port; `protocol`
defaults to `tcp`; a volume mount without `source` gets a new anonymous volume; empty
`networks` means Docker's default bridge (or, on a recreate, the container's own networks);
`restart_policy` is `no`, `always`, `unless-stopped` or `on-failure`. Invalid settings
answer `400` with a message per field: `{"error": "invalid container settings", "fields":
{"ports.0.host_port": "must be 0 (any free port) to 65535"}}`.

When Docker refuses a create or a start, the answer is `400` (`409` for a name in use) with
Docker's message, such as "port is already allocated" or "No such image", with the
container's environment values masked.

- `POST /api/v1/environments/{env}/containers` with a spec plus `"start": true` to start
  it. Answers `201` with `{"id": "…", "warnings": []}`. A container that doesn't start is
  removed again.
- `GET /api/v1/environments/{env}/containers/{id}/spec`: the container's settings as a
  spec, to edit and send to recreate. What the image sets (its environment, command,
  labels) is left out, so the spec shows the container's own settings.
- `POST /api/v1/environments/{env}/containers/{id}/recreate` with `{"pull": true, "spec":
  {...}}`, both optional. It starts from the container's full Docker settings, so the ones
  a spec doesn't cover (capabilities, devices, resource limits, …) are kept; a `spec`
  replaces the ones it covers, and mounts it keeps keep their options (such as `:z`).
  What the old image set (environment, command, labels, volumes, ports, healthcheck) is
  left to the image, so a pulled newer image brings its own. `pull` pulls the image first with its registry's stored
  credentials (errors as for an image pull; `400` if the image is an ID). Then the old
  container is stopped, renamed to `<name>-nudge-old`, the new one created with the
  original name (or the spec's), started if the old one ran, and the old one removed.
  Its anonymous volumes are mounted in the new container, so their data stays. If the
  create or start fails, the new container is removed and the old one gets its name back
  and is started again (the answer says if that failed too). Answers `200` with the new
  container's `{"id", "warnings"}`; `409` while another recreate of the container runs or
  when a `<name>-nudge-old` container is left from an earlier one.

### Container logs
`GET /api/v1/environments/{env}/containers/{id}/logs` upgrades to a WebSocket (the browser
sends the session cookie; a script sends `Authorization: Bearer <token>`). A session
upgrade is refused (`403`) unless its `Origin` matches the `Host`. Query options:
`follow=true` keeps the stream open for new output, `tail=N` starts with the last N lines
(default `all`), `timestamps=true` adds the daemon's time to each line.

Errors before the upgrade are ordinary JSON errors: `400` invalid option, `404` unknown
environment or container, `429` too many streams open (see Stream limit), `503`/`504`/`502`
as for other Docker calls. Then each line is a
text frame `{"stream": "stdout"|"stderr", "time": "2026-10-01T12:00:00.5Z", "line": "..."}`
(`time` only with `timestamps`; a container with a TTY has no stderr, all its output is
`stdout`; lines over 16 KiB are split). The last frame is `{"done": true}` when the stream
ended (the container stopped, or without `follow` every line was sent) or `{"error":
"..."}`, then the server closes the socket normally. Closing the socket stops the stream
on the Docker host. The server pings every 30 s and ends a stream whose client doesn't
answer. Every minute it also checks the
stream again as when it opened (the session or API token still valid, the same role, the
environment still the user's) and, when that fails, closes the socket with code 1008
(policy violation, reason `access revoked`): logout, a disabled or deleted account, a
deleted token, a role change or a withdrawn environment ends open streams within a
minute.

### Container exec
`GET /api/v1/environments/{env}/containers/{id}/exec` runs a command with a TTY in a
running container (`docker exec -it`) and upgrades to a WebSocket, authenticated and
origin-checked like the log stream. Query options: `cmd` is the command and its arguments
split on whitespace, without shell quoting (default `/bin/sh`, at most 1024 characters);
`cols` and `rows` (both or neither, 1 to 1000) are the terminal's initial size. The
process gets `TERM=xterm-256color`.

Errors before the upgrade are JSON errors: `400` invalid option, `404` unknown
environment or container, `409` container not running, `429` too many streams open (see
Stream limit; checked before the process is created), `503`/`504`/`502` as for other
Docker calls. Every session is recorded in the audit log when it opens (status `101`), or
with the status it was refused with.

Then binary frames carry the terminal: the client's are its input (at most 32 KiB each),
the server's its output. A text frame `{"type": "resize", "cols": 120, "rows": 40}` from
the client resizes the terminal; other text frames are ignored. When the process exits the
server sends a text frame `{"done": true, "exit_code": 0}` (`exit_code` when the host
reports it) or `{"error": "..."}`, then closes the socket normally. Closing the socket
closes the process's terminal, which ends a shell. The server pings every 30 s and ends a
session whose client doesn't answer. Like a log stream, the session is checked again every minute and
closed with code 1008 when its credential or access is gone.

### Stream limit
Log, container stats and exec streams, and running `GET .../stats` requests, count against a
limit per user and environment: 32 open at once (an admin 128). Over it the request is
refused with `429` `{"error": "too many log, stats and exec streams open in this
environment"}` before the upgrade; closing a stream frees its slot.

### Stats
Usage is computed on the server from the daemon's counters. A sample:
`{"time": "...", "cpu_percent": 12.5, "memory_usage": 268435456, "memory_limit": 1073741824,
"memory_percent": 25, "network_rx": 1024, "network_tx": 256, "block_read": 8192,
"block_write": 512, "pids": 7}`. `cpu_percent` is a percentage of one CPU (like `docker
stats`, it can pass 100 on several CPUs); memory leaves out the inactive page cache, and
the limit is the host's memory when the container has none (Windows containers report no
limit). Network and block I/O are byte totals since the container started; rates come
from two samples.

`GET /api/v1/environments/{env}/containers/{id}/stats` upgrades to a WebSocket like the
log stream (same authentication, `Origin` check, pings and close behaviour). Before the
upgrade: `404` unknown environment or container, `409` container is not running, `429`
too many streams open (see Stream limit), and the usual Docker errors. Then each sample is a text frame (the daemon's first reading, which
has no previous one to compute CPU from, is skipped); the last frame is `{"done": true}`
when the container stopped or `{"error": "..."}`.

`GET /api/v1/environments/{env}/stats` answers `{"time": "...", "containers": [{"id", "name",
...sample}], "skipped": 0, "total": {"cpu_percent", "memory_usage", "network_rx", "network_tx",
"block_read", "block_write"}}`, sorted by name. While usage is collected it is the metrics
collector's latest tick (see Metrics) when there is one from the last three collection
intervals, and `time` is when that tick was taken; it then asks the daemon nothing. Else
it samples now and leaves `time` out: that takes about a second (the daemon waits for a
second reading) and samples 8 containers at a time, for at most a minute. A container that
stops meanwhile, or isn't sampled in time, is left out and counted in `skipped`.
While it samples it holds a stream slot (`429` when none is free, see Stream limit).

`GET /api/v1/environments/{env}/stats/summary` answers `{"sampled_at": "...", "cpu_percent":
200, "memory_usage": 536870912, "containers": 2, "host": {"cpu_percent": 23.5,
"memory_usage": 3221225472, "memory_total": 8589934592}}`: the totals of the metrics
collector's latest tick (see Metrics) and how many containers it sampled; for a user, of
their own containers. `host` is the whole machine's load at that tick, for an admin only:
CPU as a percentage of every CPU (0-100, unlike the containers' percentage of one CPU),
memory in use (MemTotal minus MemAvailable) and all of it, read from /proc on the server
for the local environment and from the agent otherwise. It is left out when it can't be
told: an agent from before it, or the first tick after the server started. It reads the database only, so it is cheap to ask for often (the global
dashboard asks for every environment's). `404` `no recent usage sample` when there is
none from the last three collection intervals: collection is off, it hasn't run yet, or
the environment is offline.

### Metrics
The server collects every environment's usage in the background (`-metrics-interval`,
every minute by default; docs/config/server.md) into `<data>/metrics.db`: one sample of
every running container per tick, and the environment's totals. Raw samples are kept for
48 hours, hourly rollups (average and maximum) for `-metrics-retention` (30 days).

`GET /api/v1/environments/{env}/metrics?since=24h&resolution=15m` answers the
environment's history: of every container for an admin, the sum of their own containers
for a user (a tick where they ran nothing has no point). `GET
/api/v1/environments/{env}/containers/{id}/metrics` answers one container's; the container
must exist and, for a user, be theirs (`404` otherwise, `503` when the environment is
offline). Parameters:

- `since`: a duration back (`24h`, `90m`) or an RFC 3339 time; default `24h`, clamped to
  the retention.
- `resolution`: the bucket size, a duration of at least `1s` (`15m`); default the
  collection interval for raw samples, an hour for rollups.

Raw samples answer while `since` is within 48 hours and the resolution is under an hour;
otherwise the hourly rollups do, in whole hours. A finer resolution than 3000 buckets
over the span is coarsened. `400` for an unreadable `since` or `resolution`. The answer:

```json
{"source": "raw", "step": 900, "points": [{"time": "2026-10-27T11:45:00Z",
  "cpu_percent": 12.5, "cpu_max": 30.1, "memory_usage": 268435456, "memory_max": 301989888,
  "network_rx": 1024, "network_tx": 256, "block_read": 8192, "block_write": 512,
  "host": {"cpu_percent": 23.5, "memory_usage": 3221225472, "memory_total": 8589934592}}]}
```

`source` is `raw` or `hourly`, `step` the bucket size in seconds; points are oldest first,
each `time` the start of its bucket. CPU (a percentage of one CPU) and memory are averaged
over the bucket and at their maximum (`cpu_max`, `memory_max`; for a user's rollups the
sum of their containers' maximums, an upper bound). Network and block I/O are byte
counters since each container started, at their largest in the bucket. `host` (an
admin's environment history only, as in the summary) is the whole machine's load averaged
over the samples in the bucket that had it, the memory total at its largest; left out of
a bucket with none.

`GET /api/v1/environments/{env}/metrics/live` upgrades to a WebSocket like the event
stream (same auth, keep-alive pings) and sends a frame per sample of the environment:
every container for an admin, their own for a user. While at least one client watches,
the environment is sampled every `-metrics-live-interval` (5 s) instead of every
`-metrics-interval`; those extra samples are only streamed, not stored, so the history
keeps its cadence. The latest sample, if it is recent, comes at once. A frame is the
environment overview's shape with the sample's time, containers sorted by name:

```json
{"time": "2026-10-27T12:00:05Z", "containers": [{"id": "3f2a…", "name": "web",
  "time": "2026-10-27T12:00:04Z", "cpu_percent": 12.5, "memory_usage": 268435456,
  "memory_limit": 1073741824, "memory_percent": 25, "network_rx": 1024, "network_tx": 256,
  "block_read": 8192, "block_write": 512, "pids": 7}], "skipped": 0,
  "total": {"cpu_percent": 12.5, "memory_usage": 268435456, "network_rx": 1024,
  "network_tx": 256, "block_read": 8192, "block_write": 512},
  "host": {"cpu_percent": 23.5, "memory_usage": 3221225472, "memory_total": 8589934592}}
```

`host` is as in the summary: for an admin, when it can be told.

Before the upgrade: `404` when collection is off (`-metrics-interval 0`) or for an
unknown environment, `503` past 100 live streams of one environment. A client that falls
behind gets `{"error": "the usage stream fell behind; reconnect to resume"}` and is
disconnected; every client gets an error frame when collection of the environment stops
(it was removed, or the server is shutting down). An offline environment simply sends
nothing until it is back.

### Activity
The server counts every environment's container events per hour (all container events
except `exec_*`, which health checks fire every interval) into `<data>/metrics.db`, kept
as long as the usage rollups (`-metrics-retention`, 30 days). Events while the server is
down, or an environment is offline, are not counted. A user's counts are only their own
containers' events; the events of a container that was gone before the server first saw
it (a `destroy` right after a restart) count only toward the environment's total.

`GET /api/v1/environments/{env}/activity?days=7&tz=Europe/Warsaw` answers the last
`days` days (1 to 30, 7 if absent) in the time zone `tz` (an IANA name, UTC if absent),
oldest first, today last and still counting, 24 counts each, by local hour:

```json
{"days": [{"date": "2026-10-21", "counts": [0, 2, 0, …, 14]}, …]}
```

An hour is filed under the local hour it starts in: on the day the clocks go forward one
hour stays 0, on the day they go back one hour holds two. `400` for a bad `days` or `tz`.

### Events
`GET /api/v1/environments/{env}/events` upgrades to a WebSocket like the log stream (same
authentication, `Origin` check, pings and close behaviour). `type=container,image` (or
repeated `type` params) keeps only those object types: `container`, `image`, `volume`,
`network`, `daemon`, `plugin`; without it every event is sent. Before the upgrade: `400`
unknown type, `404` unknown environment, `503` when 100 streams are already open for the
environment. Only live events are sent, none from before the connection.

Each event is a text frame `{"time": "2026-10-24T12:00:00.123456789Z", "type":
"container", "action": "start", "id": "<container ID>", "name": "web", "attributes":
{...}}`: `id` is a container or image ID or reference, or a volume or network name;
`name` is there when the event has one; `attributes` are Docker's (labels, image, exit
code, ...). Exec events carry only the action (`exec_start`), not the command. All clients
of an environment share one Docker event stream. The stream has no natural end: it ends
with `{"error": "..."}` when the Docker host ends it (unreachable, agent disconnected) or
when the client falls more than 64 events behind; clients reconnect.

### Image actions
- `POST /api/v1/environments/{env}/images/pull` with `{"image": "ghcr.io/org/app:1.2"}`
  (a reference without a tag pulls `latest`). If a registry under `/registries` has the
  image's host as its address (Docker Hub for images without a host), its credentials are
  sent to the daemon. Answers `200` with `Content-Type: application/x-ndjson`, one JSON
  object per line as Docker reports progress: `{"id": "a1b2c3d4e5f6", "status":
  "Downloading", "current": 1048576, "total": 3145728}` (`id` is a layer, or the tag on
  the first line; lines about the whole image have none). The last line is `{"done":
  true}`, or `{"error": "..."}` if the pull failed; a stream without either was cut off.
  Errors before the pull starts are ordinary JSON errors: `400` invalid reference, `404`
  unknown image or no access, `403` the registry refused the credentials, `502` other
  daemon errors. Unlike other routes these show Docker's message (the only explanation of
  a failed pull), with the registry password masked. The pull is cancelled when the
  client disconnects and after one hour.
- `POST /api/v1/environments/{env}/images/prune`: removes untagged (dangling) images, or
  with `?all=true` every image no container uses. Answers `{"deleted": ["sha256:…"],
  "untagged": ["old:1"], "space_reclaimed": 1234}`: `deleted` holds images and their
  layers. `409` while another prune runs.
- `DELETE /api/v1/environments/{env}/images/{id}`: `{id}` is an image ID or reference;
  removing a reference of an image with several tags only untags it. `409` when
  containers use the image or it has several tags and is removed by ID; `?force=true`
  removes it anyway, except while a running container uses it.

### Volume and network actions
- `POST /api/v1/environments/{env}/volumes` with `{"name": "media", "driver": "local",
  "options": {"type": "nfs", "o": "addr=10.0.0.5,rw", "device": ":/export"}, "labels":
  {"app": "web"}}`, every field optional (no name: Docker picks one; no driver: `local`).
  Answers `201` with the volume as in the list (without its options, which may hold mount
  credentials). An existing volume with the same name and driver is answered as is, like
  `docker volume create`; `409` when it exists with another driver. `400` for an invalid
  name or driver, empty option or label names, a driver the host doesn't have, or options
  the driver refuses (the daemon's message isn't shown, since it can quote the options).
- `POST /api/v1/environments/{env}/volumes/prune`: removes the anonymous volumes no
  container uses, or with `?all=true` named ones too. Answers `{"deleted": ["name"],
  "space_reclaimed": 1234}`; `409` while another prune runs.
- `POST /api/v1/environments/{env}/volumes/usage`: measures every volume's size now
  (Docker walks each one, so it can take minutes on a big host) and answers `204` once
  the sizes are stored. `409` while a measurement of the environment runs, `503` when
  the environment is offline. The measurement goes on if the request is cut short (by a
  proxy's timeout, say); the list shows its sizes once it ends.
- `DELETE /api/v1/environments/{env}/volumes/{name}`: `409` while a container (running
  or not) uses it; `?force=true` removes it even if its driver fails to.
- `POST /api/v1/environments/{env}/networks` with `{"name": "apps", "driver": "bridge",
  "internal": false, "attachable": false, "ipv6": false, "subnet": "172.30.0.0/16",
  "gateway": "172.30.0.1", "ip_range": "172.30.5.0/24", "options": {}, "labels": {}}`;
  only `name` is required (no driver: `bridge`; no subnet: Docker picks one from its
  pools, and then `gateway` and `ip_range` must be empty). `gateway` must be in the
  subnet and `ip_range` inside it. Answers `201` with `{"id": "…", "warnings": []}`;
  `409` when a network has the name; `400` for invalid fields, a driver the host doesn't
  have, or settings the daemon refuses (such as an overlapping subnet).
- `POST /api/v1/environments/{env}/networks/prune`: removes custom networks no container
  uses; answers `{"deleted": ["name"]}`.
- `DELETE /api/v1/environments/{env}/networks/{id}`: `409` while containers are attached
  and for Docker's predefined networks (`bridge`, `host`, `none`).

### Disk usage
The server measures every environment's disk usage on the volume size schedule
(`-usage-interval`, 15 minutes): one `docker system df` call gives the volume sizes and
Docker's usage by kind, which is kept (the last one per environment) in
`<data>/metrics.db`. The disk's size is read live: statfs on Docker's root dir, mounted
read-only into the server at `-docker-root` (docs/config/server.md), and for an agent
environment the agent's own mount, asked over the tunnel.

`GET /api/v1/environments/{env}/disk` answers:

```json
{"usage": {"measured_at": "2026-10-27T12:00:00Z",
  "volumes": {"size": 46700000000, "reclaimable": 1200000000, "count": 14, "active": 10},
  "images": {"size": 18400000000, "reclaimable": 6700000000, "count": 31, "active": 20},
  "build_cache": {"size": 3300000000, "reclaimable": 3300000000, "count": 120, "active": 0},
  "containers": {"size": 2100000000, "reclaimable": 0, "count": 22, "active": 22}},
 "disk": {"total": 100000000000, "free": 21000000000}}
```

Sizes are bytes; `reclaimable` is what a prune of the unused ones would free, `count` how
many there are and `active` how many are in use. `usage` is `null` before the first
measurement; `disk` is `null` when the size is unknown: no mount (or `-docker-root` is
empty), an agent older than this endpoint, an agent without the mount or an offline
one. `free` is what unprivileged writers can still use, so `total - free` includes what
the filesystem reserves and what isn't Docker's.

Admins only: the usage covers every user's objects, so a user gets `403` (their own
use is on the allowance page). `POST /api/v1/environments/{env}/disk` measures now and
answers `204` once stored (also the volume sizes); `429` with `Retry-After` within a
minute of the environment's last measurement, `409` while one runs, `503` when the
environment is offline.

### Stacks
A stack is a compose project: `compose.yaml` and an optional `.env` (the variables compose
interpolates), kept by the server in `<stacks dir>/<env ID>/<name>/`
([config](config/server.md#stacks)). Names are compose project names: lowercase letters,
digits, `-` and `_`, starting with a letter or digit, at most 63 characters. Every write
is in the audit log with the stack's name as its target.
- `GET .../stacks` answers `[{"name": "web", "containers": 2, "running": 1}]`, sorted by
  name; `containers` counts the project's containers in any state (by the
  `com.docker.compose.project` label), `running` those running. `GET .../stacks/{name}`
  adds `"compose"` and `"env"` (`env` often holds secrets and is answered as stored) and
  `"services": [{"name": "app", "containers": [...]}]`, the project's containers grouped
  by the `com.docker.compose.service` label, sorted by service and container name, each as
  in the container list. A service shows up once it has a container.
- `POST .../stacks` `{"name": "web", "compose": "services: ...", "env": "TAG=1\n"}` writes
  the files and answers `201` with the stack; `400` invalid name or empty compose, `409` a
  stack of that name exists. `PUT .../stacks/{name}` `{"compose", "env"}` replaces them
  (an empty `env` deletes `.env`); the running stack changes at its next `up`. The YAML
  isn't checked until a deploy.
- `POST /api/v1/stacks/check` `{"compose", "env"}` runs `docker-compose config` on the files
  without saving them or reaching a daemon and answers `{"errors": []}` if compose accepts
  them, else compose's messages (at most 20), such as `"yaml: line 3: mapping values are
  not allowed in this context"`. Files the compose file names relative to the stack
  (`env_file`, bind sources) aren't checked. `400` empty compose, `429` four checks are
  already running, `503` the image has no `docker-compose`. Not in the audit log.
- `POST .../stacks/{name}/up` runs `docker-compose up --detach --remove-orphans`, with
  `{"pull": true}` also `--pull always` (an update); the body may be left out. Compose
  pulls with the credentials under `/registries` of every registry whose host the
  stack's compose.yaml or `.env` names (`ghcr.io/org/app`, not `notghcr.io` nor another
  port), and Docker Hub's (whenever stored); their passwords are masked
  (`********`) in the output. `update` pulls the same way.
  `POST .../stacks/{name}/down` runs `docker-compose down --remove-orphans`, with
  `{"volumes": true}` also `--volumes`. Both answer `200` with `Content-Type:
  application/x-ndjson`, one line per line compose prints: `{"stream": "stderr", "line":
  " Container web-app-1  Started"}` (compose prints its progress on stderr). The last
  line is `{"exit_code": 0}` (non-zero: compose failed, recorded as `502` in the audit log)
  or `{"error": "..."}` if the run was cut short; a stream without either was cut off.
  Errors before compose starts are ordinary JSON errors: `404` no such stack, `409` the
  stack is being changed or deployed (one change per stack at a time) or the agent is too
  old for stacks ("update the agent to use stacks", tunnel protocol 1), or (`up` and
  `update` on the local environment) the stack binds a path under the stacks directory that the
  daemon would take from another place on the host, as nudge has the stacks directory from
  a volume or another host path (the message names the bind, the mount and
  `NUDGE_STACKS_DIR`; docs/config/server.md, Stacks), `503` no
  `docker-compose` (in the server's image, or the agent's for agent environments) or the
  agent is offline. On an agent environment the server first sends the stack's files to
  the agent, and compose runs there, next to that host's daemon.
  The run is killed when the client disconnects and after one hour.
- `DELETE .../stacks/{name}` deletes the files; `409` while the project has containers
  (take it down first). On an agent environment the agent's copy is deleted too, so the
  agent must be online (`503` otherwise); an agent too old for stacks never had one.

### Stack domains and certificates

Admin only. `GET /api/v1/environments/{env}/stacks/{id}/exposures` returns the
proxy hosts linked through this stack. Each entry has `service`, `host_id`,
`domain_names`, `forward_host`, `forward_port`, `enabled`, `certificate_id`,
`expires_on` and `certificate_status` (valid, expiring within 14 days, expired,
missing, unknown or none). Status describes the recorded expiry, not a live TLS
handshake. nudge stores only host IDs associated with stack and service names.
It reads current domains and certificates from NPM. Unlinked hosts are omitted.
Changing the NPM origin or removing a stack clears its links. Neither operation
deletes the NPM hosts or certificates. Remove obsolete routes separately.

`POST` to the same path exposes one service that has a container in the named
stack. An agent environment uses its Docker tunnel to check the Compose labels.
The nudge server contacts NPM directly. Example request for a shared network

```json
{"service":"app","domain":"app.example.org","forward_scheme":"http",
 "forward_host":"web-app-1","forward_port":8080,"ssl_forced":true,
 "allow_websocket_upgrade":true,"access_list_id":0,"certificate_id":0}
```

Choose a hostname reachable on NPM's Docker network and an internal port, or the
Docker host address and a published port. Verify these values from NPM's network.
Zero `access_list_id` means public access. Set DNS records before issuing.
A positive `certificate_id` selects an existing certificate. Verify it covers
the domain. Zero requests a new Let's Encrypt certificate via HTTP by default.
For DNS, also pass `dns_provider`, `dns_provider_credentials` and optionally
`propagation_seconds`, as for NPM certificates. No stack files or environment
variables are sent to NPM.

Success returns 201 with `host_id` and `certificate_id`. Errors include 400 for
invalid settings, 404 for a missing service, stack or certificate, and 409 for a
busy stack, duplicate proxy domain or missing NPM connection. If host creation
fails after obtaining a certificate, 502 includes `fields.certificate_id`. Check
NPM for a completed host before retrying with that certificate. If the link alone
fails, `fields.host_id` is also present. Do not retry creation. Inspect the host in
NPM. Transport failures can leave the outcome unknown.

### Icons

Stacks and deployments can have an icon; without one the UI shows a default for the kind.
Stack and deployment answers (lists included) carry `icon`, the icon's hash, or `""` if
none is set; the UI loads `.../icon?v=<hash>`, so a new icon is a new URL. A deployment
also carries `stack_icon`, its stack's icon hash, served by `.../stack-icon` to anyone who
may view the deployment (the stack's own route is for admins).

- `PUT .../icon` takes the file's raw bytes as the body, at most 256 KiB (`413` above).
  What it is comes from the bytes, not the `Content-Type`: a PNG (at most 2048×2048
  pixels) or well-formed XML whose root is `<svg>`. An SVG with `<script>`,
  `<foreignObject>`, `<iframe>`, `<embed>` or `<object>`, an `on*` attribute or a
  `javascript:` link is refused (`400`, with the reason). Answers `{"icon": hash}`.
- `GET .../icon` answers the bytes with their type, the hash as the `ETag` (`304` on
  `If-None-Match`) and a Content-Security-Policy that sandboxes the icon and allows no
  scripts or loads, for an SVG opened on its own.
- A stack's icon is removed with the stack, and a new stack never inherits one; a
  deployment's goes with the deployment. Stacks' icons are for admins, like stacks; a
  deployment's icon is seen by whoever may view it and set by whoever may edit it.

### Stacks from git
A stack's compose file (and optionally some of its variables) can come from a git
repository. Admins only, like every stack route. Nothing is checked out: the files are read
from the commit in a shallow clone that is removed again, so only those files reach the
stack, as on any stack (`./config` next to the compose file is not there).

- `POST .../stacks` with `{"name", "env", "git": {...}}` instead of `compose` creates one.
  `PUT .../stacks/{name}/git` `{...}` makes an existing stack follow a repository, or
  another one. Both read the files before answering; the running stack changes at its next
  deploy. `git` is:
  - `repo_url`: `https://`, `http://` (only without credentials), `ssh://` or
    `git@host:path`. Credentials in the URL are refused.
  - `ref`: a branch or tag, empty for the default branch.
  - `compose_path`, `env_path`: relative paths in the repository, regular files of at most
    1 MiB. `env_path` is optional: at each pull it fills `.env`, and `.env` wins. A
    variable `.env` sets keeps its value whatever the file says; one `.env` lacks or has
    empty gets the file's line, only if the file's value isn't empty (an example file's
    `NAME=` never adds or blanks anything). Added variables go at the end; `.env`'s
    comments and other lines stay. A variable dropped from the file stays in `.env`. A
    deployment run's variables are set after the pull, so they win over both.
  - `env_example_path`: optional, a relative path like `compose_path`. The file is an
    example (names, comments and sample values): its values are only hints for the .env
    editor (see `git/env-example`) and a pull never sets anything from it. Use it, not
    `env_path`, for a names-only example. A missing or unreadable example never fails a
    pull. Left empty, a `.env.example` is looked for (below).
  - `auth`: `none` (default), `token` (HTTPS; `username` defaults to `git`) or `ssh`.
  - `secret`: the token, or an unencrypted PEM private key. Stored sealed and never
    answered. Left out on `PUT`, the stored one stays as long as `repo_url`, `auth`,
    `username` and `known_hosts` don't change; otherwise `400`. A new `secret` is also
    saved to the user's account as a credential (only once the source is saved), named
    `credential_name` or, by default, the host and username.
  - `credential_id`: instead of `secret`, one of the user's saved credentials (its kind
    must be `auth`; its username replaces `username`). Someone else's or an unknown one is
    `400`, except the one the stack already uses, kept like a stored secret.
  - `known_hosts`: required for `ssh`, the output of `ssh-keyscan`. Nothing else is trusted.
  - `poll_seconds`: 0 (off, default), or 60 to 86400. See below.

  `400` for a refused source; `502` with nudge's own words if the repository can't be read
  or lacks the file (a clone may take 256 MiB and 2 minutes, and no object in it may inflate past 128 MiB; it may hold at most 200k objects). The remote's words are only logged.
- `GET .../stacks/{name}` adds `git`: the fields above without `secret`, plus `commit`,
  `last_error`, `checked_at` and `pulled_at`. `commit` is the commit of the stack's files.
  `credential_id` is the saved credential the source uses (0 if none, or once its owner is
  removed: the stack keeps its own sealed copy of the secret).
- **Saved credentials.** `GET /api/v1/git-credentials` lists the caller's own:
  `[{"id", "name", "auth", "username", "created_at"}]`, newest first; nobody else sees them.
  `POST /api/v1/environments/{env}/git/test` takes the `git` fields (`compose_path` may be
  left out) plus an optional `stack`, an existing stack whose stored secret may be kept,
  and asks the repository for the ref's commit, ls-remote style → `{"commit"}`; `400`/`502`
  as above. Nothing is saved, not even a new `secret`.
  `POST /api/v1/environments/{env}/git/scan` takes the same body, lists the repository's
  refs and shallow-clones `ref` (empty: the default branch) to walk its whole tree →
  `{"commit", "ref", "default_branch", "branches", "tags", "compose_files", "env_files",
  "truncated"}`. Compose files are those named `compose.y*ml`, `compose-*.y*ml`,
  `compose.*.y*ml` or `docker-compose*.y*ml`, env files `.env*`, `*.env` or
  `*.env.example`, in any folder; each list stops at 1000 (`truncated`). The web UI's git
  form offers them in its second step, after the repository and login (and Test); it fills
  in only the default branch. `400`/`502` as above; nothing is saved.
- `PUT .../stacks/{name}` on such a stack answers `409` if `compose` differs; `env` can
  still be edited.
- **Deploying.** `POST .../git/pull`, a stack webhook (`POST /api/v1/hooks/{id}`) and a
  deployment's deploy each get the files first, then deploy with `--pull always`. A
  repository that can't be read fails them before anything changes (a deployment run reports
  the reason). A deploy that fails puts the stack's files back, so `commit` stays
  what worked, and the reason goes in `last_error`. Plain `up` and `update` deploy the
  files the stack has, without looking at the repository.
- **Polling.** With `poll_seconds`, the server asks for the ref's commit that often and
  deploys when it moved past the commit last seen. A commit whose deploy failed isn't retried;
  a newer one is, and so is a pull by hand. Polling skips health checks: use a deployment
  for those. Its audit entries and updates are under `git-poll`.
- `GET .../stacks/{name}/git/env-example` reads the stack's env example at the head of
  its ref and answers `{"path", "commit", "content", "kind"}`; it changes nothing (not the
  stack's files, nor `commit`). It is the `env_example_path` file with `"kind":
  "example"` (`502` if it can't be read), or else the `env_path` file with `"kind":
  "env"`, or else the repository's `.env.example`, the one next to the compose file or
  else at the root, with `"kind": "example"`. An example's values are only hints, and a
  pull never sets them. `404` if the stack has no git source, or none of these files;
  `502` as above if the repository can't be read. The web UI's .env form editor shows an
  `env` file's variables in its order with their comments (one the .env lacks and left
  empty is not added), and an `example`'s variables the .env doesn't set as empty fields
  with the example's value as placeholder; only those filled in are added. In an example,
  a commented-out `# KEY=` or `# KEY=value` line is an optional variable, offered the
  same way; a .env variable without comments of its own shows the example's.
- `DELETE .../stacks/{name}/git` detaches; the stack keeps its files and can be edited again.

### Registries
`POST /api/v1/registries` with `{"name": "GitHub", "address": "ghcr.io", "username":
"bot", "password": "ghp_..."}` answers `201` with `{"id": 1, "name": "GitHub", "address":
"ghcr.io", "username": "bot", "kind": "generic", "owners": [], "plain_http": false,
"created_at": "...", "updated_at": "..."}`; the password is never returned.
`PUT /api/v1/registries/{id}` takes the same body; without `password` (or with `null`) the
stored one is kept, unless the PUT changes `address`, `username` or `plain_http`: then
`password` is required (`400 {"error": "password required when address, username or
plain_http changes"}`), so the stored password never goes to a host or user it wasn't
saved for. The other fields are replaced: a PUT without `kind` makes the registry
`generic`.

- `kind` is how nudge browses the registry (Registry browsing below): `generic` (the
  default) for any Docker Registry v2 server (distribution/registry, Zot, Harbor, Docker
  Hub and GHCR by name), `forgejo` for Forgejo's container registry. For `forgejo`, the
  password must be a Forgejo access token with the `read:package` scope to browse and
  `write:package` to delete tags.
- `owners` (`forgejo` only, at most 20) are the Forgejo users and organizations whose
  images are listed; empty means the registry's username.
- `plain_http` lets nudge browse the registry over HTTP without TLS (a LAN registry). It
  only applies to browsing; pulls go through the Docker daemon, which needs the registry
  in its `insecure-registries`.
- When browsing, the registry names its token server (the `realm` of its `WWW-Authenticate:
  Bearer` challenge), and nudge sends the username and password there, as Docker does.
  The realm may be **any HTTPS host** (Docker Hub uses `auth.docker.io`), so a registry
  receives the credentials only if you trust it with them; a plain HTTP realm is only
  accepted on the registry's own host when `plain_http` is set.

- `address` is the registry host as image references name it, with an optional port. A
  pasted URL is reduced to its host (`https://ghcr.io/` → `ghcr.io`), and Docker Hub's
  aliases (`index.docker.io`, `registry-1.docker.io`) become `docker.io`.
- Names (1 to 64 bytes) and addresses are unique (`409` otherwise). Usernames are 1 to
  255 bytes, passwords 1 to 4096.
- Passwords are encrypted (AES-256-GCM) with the key in `<data>/secret.key`; see
  docs/config/server.md. A pull sends the matching password to the environment's Docker
  daemon, on agent environments through the agent's tunnel to the remote host.
- A pull reference may contain `@` only before a digest (`app@sha256:…`), so the
  credentials always match the host the daemon pulls from.

### Registry browsing
The server talks to the registry itself over HTTPS (HTTP with `plain_http`), with the
stored credentials: the Registry v2 token flow (`WWW-Authenticate: Bearer`, tokens cached
until they expire) or Basic auth. Credentials go to a token server only over HTTPS, or to
the registry's own host when it is `plain_http`; redirects to another host (blob
storage) never carry them. Each call is bounded (30 s, capped responses, at most 20
pages of a listing).

Repository names contain `/`, so they go in the query. Names follow the distribution
grammar (`team/app`, lowercase; tags such as `v1.2`); anything else is `400`.

- `GET /api/v1/registries/{id}/repositories?q=&cursor=` answers `{"repositories":
  [{"name": "zefir/nudge"}], "next": "zefir/nudge"}`: 100 names a page, sorted, `q` a
  case-insensitive substring filter; pass `next` as `cursor` for the next page (no `next`
  on the last). `generic` registries list `/v2/_catalog`; `forgejo` registries list the
  owners' container packages (`GET /api/v1/packages/{owner}?type=container`). Registries
  without a catalog (Docker Hub, GHCR) answer `409 {"error": "registry doesn't list
  repositories; open one by name"}`: tags and manifests still work for a repository the
  user names (`nginx` on Docker Hub is `library/nginx`).
- `GET /api/v1/registries/{id}/tags?repository=zefir/nudge` answers `[{"tag":
  "latest"}]`, sorted. Forgejo's platform manifests (`sha256:…` versions) are left out.
- `GET /api/v1/registries/{id}/manifest?repository=zefir/nudge&tag=latest` answers
  `{"repository", "tag", "digest": "sha256:…", "media_type", "size", "created",
  "platforms": [{"os", "architecture", "variant", "digest", "size"}], "shared_tags":
  ["v1.2"], "shared_tags_complete": true}`. An image has `size` (config plus layers,
  compressed) and `created` (from its config); an index (multi-arch) has `platforms`
  instead, each with its size, without attestations. `shared_tags` are the repository's
  other tags on the same digest (at most 100 tags are checked; `shared_tags_complete` is
  false when not all were).
- `DELETE /api/v1/registries/{id}/tags?repository=…&tag=…&digest=sha256:…` deletes the
  tag; admins only (`403` for a user).
  `digest` must be the tag's current digest (from the manifest call), else `409
  {"error": "the tag points to another digest now"}`, so a re-push in between is never
  deleted. Audited with target `<address>/<repository>:<tag>`.
  - `generic`: deletes the manifest by digest (`DELETE /v2/<repo>/manifests/<digest>`),
    which removes **every tag on that digest** (`shared_tags`). The registry must allow
    deletes (distribution: `REGISTRY_STORAGE_DELETE_ENABLED=true`), else `409
    {"error": "registry doesn't allow deletes"}`, and frees the space only after its
    garbage collection runs.
  - `forgejo`: deletes the tag's package version through Forgejo's API (`DELETE
    /api/v1/packages/{owner}/container/{name}/{tag}`); other tags on the same digest stay.
- Errors: `404` for an unknown registry, repository or tag; `502 {"error": "registry
  unreachable"}` or `502 {"error": "registry refused the credentials"}` (also a token
  missing a scope), `502 {"error": "registry's token server isn't HTTPS"}`, and `409`
  for a `forgejo` registry without owners whose username isn't a Forgejo user. The
  registry's own error messages are never passed on.

### Image updates
nudge checks the images that containers run by tag (an implicit `latest` included) for a
newer version: it asks the environment's daemon for the registry's digest of the tag
(with the stored registry credentials, as a pull would) and compares it with the digests
the local image was pulled as. Images pinned to a digest, named by ID or built locally
aren't updatable by tag. A container whose tag has since moved to a newer image (pulled
but not applied), which Docker lists by image ID, is checked under the reference it was
created from; it is `available` with no `local_digest` when its old image is gone (the
containerd image store drops it once the tag moves). The check runs every `NUDGE_UPDATE_CHECK_INTERVAL` over every
environment (see docs/config/server.md) and on request.

- `GET /api/v1/environments/{env}/updates` answers the last check of the environment,
  `[]` before the first:
  `[{"image": "nginx:1.29", "image_id": "sha256:…", "status": "available",
  "local_digest": "sha256:…", "remote_digest": "sha256:…", "error": "", "checked_at":
  "..."}]`, by image. `status` is `available` (the registry has another digest for the
  tag), `current` or `unknown`; for `unknown`, `error` says why (no such tag, access
  refused, built locally, ...) without the daemon's message. A container has an update
  when its `image` and `image_id` match a row with `available`.
- `POST /api/v1/environments/{env}/updates/check` checks the environment now and answers
  the same list; it replaces the environment's results. One check runs at a time (`409`
  while another one, scheduled or not, runs); `503` when the environment is offline,
  `504` when its daemon doesn't answer. The check goes on when the client disconnects and
  stops after five minutes or at shutdown.
- Lookups are bounded: four at a time, at most one request per registry every 500 ms,
  one per image reference and environment per check, at most 500 images per
  environment. Each environment's daemon does its own lookups, with its own mirrors and
  proxy.

Updates (one click in the UI) are writes, so each is in the audit log under its own
action. Both keep the image that ran before in the update history, for a rollback by
hand: the previous image stays on the host (untagged) until it is pruned.

- `POST /api/v1/environments/{env}/containers/{id}/update` (no body) pulls the image
  reference the container was created from, with the registry's stored credentials. If
  the pulled image is the one the container runs, it answers `{"updated": false, "id":
  "<container ID>", "previous_image_id": "sha256:…", "image_id": "sha256:…"}` and leaves
  the container alone; else it recreates it as `recreate` does (same settings, restored
  if the create or start fails) and answers `{"updated": true, "id": "<new container
  ID>", ...}`. `400` the container runs an image by ID or digest; otherwise the errors of
  a recreate with `"pull": true`.
- `POST /api/v1/environments/{env}/stacks/{name}/update` (no body) is `up` with
  `--pull always` and answers the same stream. When compose ends (also when it failed or
  was cut short, as some services may have been replaced), each service whose
  containers run another image ID than before is recorded.
- `GET /api/v1/environments/{env}/updates/history` lists the environment's updates,
  newest first (at most 500); `?kind=container|stack&target=<name>` narrows it to one
  container or stack (by name, which survives a recreate): `[{"id": 1, "kind":
  "container", "target": "web", "service": "", "image": "nginx:1.29", "old_image_id":
  "sha256:…", "old_digest": "sha256:…", "new_image_id": "sha256:…", "new_digest":
  "sha256:…", "user": "admin", "time": "..."}]`. `service` is the compose service of a
  stack's row; a digest is empty when the image has none from that repository. The last
  20 updates per container or stack (a stack's with a row per service) and 5000 rows per
  environment are kept. `400` an unknown kind.

### Self-update
nudge updates its own container, the server's or an agent's, to the newest image of the
tag it runs (docs/architecture.md, Self-update). Admins only.

- `GET /api/v1/system/update` and `GET /api/v1/environments/{env}/agent/update` answer
  `{"version": "v1.2.0", "image": "registry.example/nudge:latest", "status": "available",
  "local_digest": "sha256:…", "remote_digest": "sha256:…", "checked_at": "...", "error":
  "", "can_update": true, "reason": ""}`. `status` and the digests are the last image
  update check of `image` on that environment (Image updates); `error` says why it is
  `unknown` (`not checked yet`, `checked before the last update; check again`, `the last
  check didn't cover this image`, …).
  `can_update` is false, with `reason`, when nudge can't replace the container itself:
  it doesn't run in a container on that host, the Docker socket isn't bind-mounted, the
  image is pinned by ID or digest, or the agent is too old (update it by hand once).
  `version` is the server's, or the version the agent reported.
- `POST .../check` checks the environment's images now (as `updates/check`, with its
  `409` while another check runs) and answers the same.
- `POST /api/v1/system/update` and `POST /api/v1/environments/{env}/agent/update` (no
  body) pull the image with the stored registry credentials. If that brought nothing
  newer: `200 {"started": false}`. Otherwise a helper container replaces nudge's
  container and `202 {"started": true}` answers before it does; the server (or agent)
  restarts a few seconds later, and if the new one doesn't come up the old one is
  started again. `409` when it can't update itself (the reasons above) or an update is
  already running; pull errors as in a recreate. The agent endpoints answer `404` on the
  local environment.
- Recreating or updating nudge's own container through the container endpoints, and
  running its compose project through the stack endpoints, answers `409`: they would
  stop nudge halfway.

### Notifications
`POST /api/v1/webhooks` with `{"name": "Chat", "url": "https://hooks.example.com/T0/abc",
"header_name": "X-Token", "header_value": "...", "enabled": true, "events":
["container.exited", "container.unhealthy", "container.healthy"]}` answers `201` with
`{"id": 1, "name": "Chat", "endpoint": "https://hooks.example.com", "header_name":
"X-Token", "enabled": true, "events": ["container.unhealthy", "container.healthy",
"container.exited"], "last_sent_at": null, "last_error": "", "created_at": "...",
"updated_at": "..."}`. Chat webhooks carry their token in the URL, so the URL and the
header value are encrypted like registry passwords and never returned: `endpoint` is the
URL's scheme and host. `PUT /api/v1/webhooks/{id}` takes the same body; without `url`,
`header_value`, `enabled` or `events` (or with `null`) the stored one is kept, and an empty
`header_name` drops the header. The stored header value is kept only while the URL's
scheme and host and the header name stay the same (`400` otherwise), so a secret never
follows the URL elsewhere. `header_name` and `header_value` are optional; a new webhook's
`enabled` defaults to `false`, its `events` to the problems (`update.available`,
`container.unhealthy`, `container.exited`, `agent.offline`), without the recoveries.

- `url` is `http` or `https`, at most 2048 bytes, without credentials (send those in the
  header). Names (1 to 64 bytes) are unique (`409`), at most 20 webhooks (`409`).
- `header_name` is any header but `Host`, `Content-Type`, `Content-Length`,
  `Transfer-Encoding`, `Connection`, `User-Agent` and `X-Nudge-Event`; values are 1 to
  4096 bytes without control characters.
- `events` are the events (table below, not `test`) the webhook receives, at least one
  (`400`); they are returned in the table's order.
- `POST /api/v1/webhooks/{id}/test` posts a `test` notification to that webhook, enabled
  or not, and answers `200` with the outcome. `last_sent_at` and `last_error` describe the
  last delivery, of a test or a notification; errors never contain the URL.
- `503` when the server runs without notifications (tests).

Every enabled webhook that receives the event gets a `POST` with `Content-Type: application/json`, `User-Agent:
nudge/<version>`, `X-Nudge-Event: <event>` and the secret header. Redirects are not
followed (the secret header would go along); any `2xx` is a delivery. A network error, a
timeout, `408`, `429` or a `5xx` is tried three times in all (5 s, then 10 s apart);
other answers aren't retried. Up to 4 webhooks are served at once; notifications go out
one after the other. The body:

```json
{"event": "container.exited", "time": "2026-10-24T12:00:00Z",
 "message": "Container web on local exited with code 1",
 "environment": {"id": 1, "name": "local"},
 "container": {"id": "…", "name": "web", "image": "nginx:1.27", "exit_code": 1}}
```

| Event | When | Extra fields | Sent again |
|---|---|---|---|
| `update.available` | an update check finds a new registry digest for an image | `images: [{image, local_digest, remote_digest}]`, all images of one check and environment | for a newer digest only |
| `container.exited` | a container stops with a non-zero exit code without a stop, kill or restart before it (5 minutes) | `container` with `exit_code` | an hour later at the earliest, per container name |
| `container.unhealthy` | a container's health check turns unhealthy | `container` | an hour later at the earliest, per container name, or at once after `container.healthy` |
| `container.healthy` | the health check of a container notified as unhealthy turns healthy (up to a day after the notice's hour) | `container` | after the next `container.unhealthy` |
| `agent.offline` | an agent environment that has connected before stays offline for 2 minutes | — | once a day while it stays offline; after it was back online, at the next outage |
| `agent.online` | an agent notified as offline is back online | — | after the next `agent.offline` |
| `certificate.expiring` | NPM certificate expires in 14 days or less, including expired certificates | `certificate` with `id` and `expires_on` | once per 24 hours per environment, certificate and expiry |
| `certificate.renewal_failed` | a renewal request through nudge fails | `certificate` with `id` | immediately on each failed request |
| `test` | `POST /api/v1/webhooks/{id}/test` | — | — |

Both certificate events are opt-in. The payload also includes the environment.
nudge checks live certificates on startup and hourly while an enabled webhook
subscribes to expiry alerts. Missing or unparseable dates are skipped. NPM logs
its own scheduled renewal failures internally, so nudge cannot report those
attempts directly. A failed manual request does not prove the certificate stayed
unchanged, especially after a timeout.

Containers are watched through each online environment's Docker events (the stream the
events WebSocket uses); environments are looked at every 30 seconds, so events while a
stream is reconnecting are missed. What was sent is kept in the database, so a restart
doesn't repeat it; a notification that no webhook got (none enabled, all failed, or more
than 100 waiting) counts as not sent, so it goes out the next time it happens. A
recovery (`container.healthy`, `agent.online`) is sent only when its problem was: a
container that was never notified as unhealthy, or an agent back within its 2 minutes,
stays quiet. It goes to the webhooks that receive the recovery event, whether or not they
receive the problem.

### Webhooks
Deploy webhooks (not to be confused with the notification webhooks above) let a CI job or
a Forgejo/Gitea/GitHub webhook make one container or stack pull its image and redeploy,
with a secret that can do nothing else: unlike an API token, which is its user on every
route (root on the host), a leaked webhook secret can only redeploy one target.

`POST /api/v1/environments/{env}/webhooks` with `{"name": "ci", "container": "web",
"tag_filter": "1.*"}` (or `"stack": "app"` instead of `"container"`) answers `201` with
`{"id": "K3…", "name": "ci", "kind": "container", "target": "web", "tag_filter": "1.*",
"created_by": "admin", "created_at": "...", "last_triggered_at": null, "last_status": "", "url":
"https://nudge.example.com/api/v1/hooks/K3…", "secret": "nudge_hook_…"}`. The secret is
shown only here and by `POST .../webhooks/{id}/secret` (rotate: same answer, new secret,
the old one is refused at once); it is stored encrypted, like registry passwords, since
signature checks need its value. `url` is built from `NUDGE_PUBLIC_URL` (else from the
request, like the agent join command).

- A container can be named by ID or name; it is stored by name, so the webhook still
  works after a recreate (whose new container has a new ID). It must exist (`404`); a
  stack must exist in nudge (`404`).
- Names are 1 to 64 bytes, unique per user (`409`); at most 100 webhooks per user (`409`).
  `tag_filter` is optional, a pattern with `*`, `?` and `[...]` (Go's `path.Match`).
- Deploy webhooks are admin-only: a user gets `403`. Every admin sees and manages all
  of them: any admin can list, rotate and delete another admin's webhooks (and, with the
  new secret, trigger them), and the runs still go as the creator, so the audit log and
  update history name the creator, not the admin who rotated the secret. Deleting a user deletes their webhooks. Creating a
  webhook and rotating its secret are session-only (an API token gets `403`), as the
  secret outlives the token's revocation; API tokens can list, delete and read the runs.
- `last_status` is the newest run's `status` (below), `""` before the first run.
- `orphaned` is `true` when the creator is no longer an admin (demoted or disabled): its
  triggers are refused until an admin deletes it or the creator is an admin again.
- `GET .../webhooks/{id}/runs` lists the runs, newest first, at most 50 per webhook:
  `{"id": 7, "trigger": "signature", "status": "updated", "queued_at": "...",
  "started_at": "...", "finished_at": "...", "image_before": "sha256:…",
  "image_after": "sha256:…", "error": ""}`. `status` is `queued`, `running`, `updated`,
  `unchanged`, `skipped` or `failed`; `error` is nudge's own words, never the daemon's
  (the server log has those). For a stack the images are the changed services' as
  `service=ID` lists.

**Trigger:** `POST /api/v1/hooks/{id}` is public: the webhook's secret is the credential,
as either

- `Authorization: Bearer nudge_hook_…`, or
- an HMAC-SHA256 of the raw body keyed with the secret, in `X-Forgejo-Signature` or
  `X-Gitea-Signature` (hex) or `X-Hub-Signature-256` (`sha256=` and hex). A
  `Bearer nudge_hook_…` header decides alone; any other `Authorization` header (a
  proxy's Basic auth, say) is ignored and the signature counts.

Both are compared in constant time. The client IP's credential limit is checked first
(20 in 15 minutes; then `429` with `Retry-After`, before the body is
read). The body is then read, at most 1 MiB (`413`, refused up front when
`Content-Length` says more) within 30 seconds (`400` if it can't be read), and never
echoed. An unknown webhook, a missing and a wrong credential all answer
`401 {"error":"authentication required"}` and count as failed attempts, as do refused
bodies. The right credential of a webhook whose creator is no longer an admin answers
`403 {"error":"the webhook's creator is no longer an admin"}`, audited in the creator's
name like a run. A webhook accepts 10 triggers a minute (`429` beyond).

- The update is the one `POST .../containers/{id}/update` or `.../stacks/{name}/update`
  makes, run as the webhook's creator: it goes into the update history under their name,
  and the audit log records `POST /api/v1/hooks/{id}` with their user and the token
  `hook:<name>`. Refused triggers aren't recorded, except the `403` above.
- It runs in the background: `202 {"run_id": 7, "status": "queued"}`. With `?wait=1` the
  answer waits for the run (up to 5 minutes, then `202` with the run still going): `200`
  with the run, or `502` with it when it failed, so `curl -f` fails the CI step.
- One run per webhook at a time. A trigger during a run queues one follow-up; later
  triggers merge into it (and a waiting caller gets that run). A shutdown stops the
  running deploy (a container's replace steps finish, so it is never left half-done) and
  fails the queued one.
- Tag filter: if the webhook has one and the call is a signed Forgejo/Gitea package event
  (`X-Forgejo-Event` or `X-Gitea-Event: package`) whose `package.version` doesn't match
  it, the answer is `200 {"run_id": 8, "status": "skipped"}` and nothing is deployed.
  Other events and bearer calls always run.

Use HTTPS: a bearer secret over plain HTTP can be read by anyone on the path. A signed
request can't be changed, but it can be replayed: the signature covers only the body, with
no timestamp or nonce, so whoever sees one signed request can send it again as often as
they like. Each replay is just another trigger of the same update, and the 10 triggers a
minute per webhook bound them.

Behind a reverse proxy every client has the proxy's IP, so failed webhook checks and
failed logins share one limit: a misconfigured CI job that keeps sending a wrong secret
can lock everyone out of logging in for 15 minutes (see docs/config/server.md).

A Forgejo (or GitHub) Actions step after the image is pushed, with the secret in the
repository's secrets as `NUDGE_HOOK_SECRET` and the URL in its variables:

```yaml
- name: Deploy
  run: curl -fsS -X POST -H "Authorization: Bearer ${{ secrets.NUDGE_HOOK_SECRET }}" "${{ vars.NUDGE_HOOK_URL }}?wait=1"
```

A native Forgejo webhook instead (repository or organisation settings, Webhooks, Add
webhook, Forgejo): target URL = the webhook's `url`, HTTP method `POST`, content type
`application/json`, secret = the webhook's secret (Forgejo signs the body with it), and
trigger on "Custom events" with "Package" to redeploy when a new image version is
published; set `tag_filter` (say `latest` or `1.*`) so other tags of the package are
skipped. A native webhook can't wait, so it gets `202`; the runs show the outcome.

### Deployments

Members can GET and admins can PUT `/api/v1/deployments/{name}/targets`. GET returns the original
stack as read-only `default`, plus `revision`, ordered extra `targets` and `groups`.
PUT replaces all extras with the current revision, e.g.
`{"revision":0,"targets":[{"name":"worker","environment":2,"stack":"agent","variables":["IMAGE"]}],"groups":{"workers":["worker"]}}`.
Health has the same shape as the original stack. IDs are server-assigned.
Detach bound stacks before deleting them. Removing an environment with additional target bindings returns 409 and preserves its files. Group names must be distinct from target names. Each group can contain up to 100 names.


A deployment is a stack in an environment that CI deploys through. Names are 1 to 63
lowercase letters, digits and dashes, unique across all users (a taken name answers `409`
even when you can't see that deployment); at most 1000 deployments.

- **Roles.** Each member has a role: `viewer` (reads the deployment, its runs and
  members), `deployer` (also deploys), `maintainer` (also edits it and manages deploy
  tokens), `owner` (also manages members and deletes it). Admins may do everything. The
  creator is the first owner, and a deployment always keeps one (`409` otherwise). A
  deployment you can't view answers `404`; one you can view but not change, `403`.
  `GET` answers `can`, the actions you may do: `view`, `deploy`, `edit`,
  `manage_tokens`, `manage_members`, `delete`.
- **Variables.** `variables` lists the stack's `.env` variables a deploy may set
  (uppercase letters, digits and `_`, at most 20). The compose file uses them, such as
  `image: ${API_IMAGE}`, so CI pins the exact image it built. A deploy's values may hold
  only letters, digits and `._:/@+=-` (no `$`, quotes, spaces or line breaks), at most 512
  bytes; another variable answers `400`. A run replaces the variables' lines in `.env`
  (adding the ones it lacks) and keeps the rest of the file; a failed run puts the file
  back as it was.
- **Deploy tokens** (`nudge_dt_…`, stored hashed, shown once) work only on their
  deployment's three `deploys` routes, for their scopes: `deploy` (start runs) and
  `runs:read`. Any other route answers `403`, another deployment `401`; failed checks
  count against the credential limit per IP. A token acts for its creator and stops working
  (`403`) when the creator may no longer deploy (or view, for `runs:read`). Creating one
  needs a session, not an API token. `expires_at` (RFC 3339, in the future) is optional.
- **Runs.** `POST .../deploys` with `{"variables": {"API_IMAGE": "registry/app@sha256:…"}}`
  (body optional) pulls the stack's images and brings it up, like a stack update, as the
  caller (a token's creator, for the update history). Runs of a deployment go one at a
  time; one request waits behind the running one, and a newer request replaces it: the
  replaced run ends `superseded` and its variables go into the newer run (the newer
  value wins). Without `?wait=1` the answer is `202` with the run. With it, the run once
  it ends: `200` `succeeded`, `502` `failed`, `409` `superseded`, or `202` if it still runs
  after 10 minutes. A run:
  `{"id", "actor", "actor_kind": "user"|"token", "status", "variables", "previous",
  "queued_at", "started_at", "finished_at", "image_before", "image_after", "error"}`.
  `status` is `queued`, `running`, `succeeded`, `failed`, `superseded` or `rolled_back`;
  `image_before`/`image_after` list the changed services as `service=ID`. `previous` (the
  values a run replaced) is shown to maintainers and owners only, `{}` otherwise.
  `error` is nudge's own words, never the daemon's. `step` is the last step the run
  reached (`pulling`, `deploying`, `checking`, `rolling_back`) and `warnings` what it
  skipped or worked around (say, a check an older agent can't run).
- **Health.** `health` (on create and `PATCH`; a `PATCH` replaces all of it) says when a
  run succeeded: `{"wait_seconds": 0-1800, "stable_seconds": 0-600, "http_checks": [{"service",
  "port", "path": "/", "status": 200, "timeout_seconds": 5}], "rollback": false, "remove_oneoffs": false}`,
  the defaults shown; `http_checks` holds at most 10 checks and is always a list in
  responses (`[]` for none). `wait_seconds` has compose wait for the services to run
  and pass their healthchecks (`up --wait`). `stable_seconds` then requires every
  container to keep running without a restart (a container that exited with 0 is a
  finished one-off job). Each of `http_checks`, in order, then GETs
  `http://127.0.0.1:port/path` inside a running container of its `service`, without
  following redirects, and expects `status`; the first one that fails stops the run.
  Validation errors name the check (`http_checks[1].port must be 1 to 65535`). The old
  single `"http": {...}` object (before nudge kept a list) is still accepted on input and
  read as a one-item `http_checks`; sending both is a `400`. A failure
  ends the run `failed` with an `error` naming the step, the service and, for an HTTP
  check, its port and path (`service web: HTTP check of port 8080/healthz: ...`), and puts the
  `.env` back; with `rollback` the replaced values are also deployed again (recorded in
  the update history) and the run ends `rolled_back` (`502` like a failure). Agents built
  before a check skip it with a warning. With `remove_oneoffs`, a run that ended
  `succeeded` then removes the stack's containers that exited with 0 and have restart
  policy `no` (migrations); the progress names them, and a failed removal is a warning.
  docs/deployments.md is the how-to.
- **Progress stream.** `POST .../deploys?stream=1` answers `200` with JSON lines once the
  run is queued (errors before that are ordinary JSON errors): `{"run": 7, "message":
  "queued"}`, then progress `{"step", "service", "message", "warning"}`, an empty `{}`
  every 25 s while nothing happens, and finally `{"status", "run", "step", "error",
  "warnings"}`. CI passes only if the last line's `status` is `succeeded`. Leaving early
  doesn't stop the run. Steps can be skipped in the stream when the run gets ahead of it.
- **Compose's output on failure.** When compose fails (in the run's up or its
  rollback), the run's progress gets compose's last 20 lines (at most 4 KiB) as
  `compose: <line>` messages, the run's `error` ends with its last line, and the server
  log's `deployment run` / `deployment run: roll back` warnings carry them as `compose`.
  A line that contains a value (4 bytes or longer) of the stack's .env, before or after
  the run, is replaced by `[a line was hidden: it contains a value from the stack's
  .env]`; the run's own variable values stay visible, as the run shows them anyway.

### Blue/green rollouts

Admin only. Use `/api/v1/deployments/{name}/rollout` for one local application
service linked to Nginx Proxy Manager. Read [the application contract](handoff.md)
before starting. This is separate from the in-place deploy queue. A rollout
requires application cooperation even in drain mode.

- GET returns current status, starting with `{"phase":"idle"}` (time fields
  may be zero). Monitor every five seconds. Status includes mode, source,
  candidate, active, updated_at, message, window.deadline, window.zero_since
  and activity when known. Timestamps are UTC. A year-one deadline means no
  forced expiry. Missing activity means unknown.
- POST accepts the following JSON. A 202 queues provisioning after checking
  the linked route, release marker and source container. A 409 indicates
  an unavailable or conflicting source, platform or rollout. Only a single
  running container of the selected service is supported.

```json
{
  "mode": "drain",
  "service": "app",
  "host_id": 7,
  "domain": "game.example.org",
  "network": "npm_proxy",
  "compose": "services:\n  app:\n    image: registry.example.org/game:2\n    environment:\n      NUDGE_RELEASE_ID: ${COMPOSE_PROJECT_NAME}\n      START_PASSIVE: 'true'",
  "source_id": "release-blue",
  "source_origin": "https://blue.internal",
  "source_token": "<old control credential>",
  "target_origin": "https://{release}.internal",
  "target_token": "<new control credential>",
  "wait_seconds": 120,
  "grace_seconds": 30,
  "max_seconds": 1800
}
```

Choose `drain` for continuing existing connections or `handoff` for direct
snapshot transfer. Use a self-contained application definition without
secrets, published ports or mounts. The operator supplies a pre-existing
trusted Docker network shared with NPM. The target origin can contain
`{release}`, replaced by the generated project name. Use distinct private
HTTPS origins and distinct tokens. Control tokens are never returned.
The Compose wait is 1–1800 seconds, idle grace 0–86400 seconds and maximum
drain 0–604800 seconds from activation. Zero maximum disables forced expiry.

Phases progress through queued, provisioning, handoff, draining, retiring
and complete. Failed and aborted are terminal. Check the message before
cleaning up a failed candidate. Subsequent rollouts use the current active
release as source and retain the original stack service link.

PATCH with `{"candidate":"<current candidate>","seconds":600}` sets the
deadline relative to now during draining. Use 0 to finish at the next check,
even if activity is positive or unknown. This can disconnect players and
lose remaining work. Neither expiry nor manual finishing bypasses the
new release and route checks. A stale candidate or busy worker returns 409.

### Audit log
Every `POST`, `PUT`, `PATCH` and `DELETE` that reaches a route is recorded after it is
answered, by one middleware: time, user, the API token's name (empty for a session), the
environment ID from the path, the route pattern as `action`
(`POST /api/v1/environments/{env}/containers/{id}/start`), the target (the path's `{id}`,
or for creates the name from the body) and the HTTP status. Logins and logouts, reads,
unknown routes and requests refused for lack of a session are not recorded; unauthenticated
writes (setup, agent enrollment) only when they succeed.

`GET /api/v1/audit` answers `{"entries": [{"id": 7, "time": "2026-10-24T12:00:00Z",
"user": "admin", "token": "ci", "environment": "1", "action": "POST /api/v1/...",
"target": "web", "status": 204}], "next": 6}`. Query parameters, all optional:

- `limit`: page size, default 50, at most 200. `next` is `null` on the last page; pass it
  as `before` to get the next one.
- `user` (case-insensitive), `environment` (ID): exact matches.
- `q`: substring of the action or target, case-insensitive.
- `failed=true` only failed writes (status 400 and up), `failed=false` only the others.
- `since`, `until`: RFC 3339 times, inclusive and exclusive.

Entries are deleted after `NUDGE_AUDIT_RETENTION_DAYS` (default 90); see
docs/config/server.md, and beyond the newest million. A pull that fails after its stream
started (answered `200`) is recorded as `502`. Entries carry the time the request
started.

### Backup
`POST /api/v1/backup` with `{"passphrase": "..."}` (at least 12 characters) answers `200`
with the backup as `application/octet-stream` and
`Content-Disposition: attachment; filename="nudge-20261028-120000.nudgebak"`: the
database snapshot, `secret.key` and the stacks' compose files, encrypted with the
passphrase (docs/config/server.md, "Backup and restore", has the contents and the
restore). The backup is written to a temporary file in the data directory first, so the
data volume needs room for one. Admins only and session only: the file holds the key to
the stored credentials. Errors: `400` a missing or short passphrase, `409` another backup
is being made. Audited with the file name as the target; the passphrase is never
recorded.

Docker errors (every environment route):
- `404` unknown environment.
- `503` the environment is offline: its Docker host can't be reached.
- `502` the daemon answered with an error. Its message is logged, never returned, since
  it can contain secrets.
- `504` the host did not answer within 10 s.

### Release preview
POST `/api/v1/deployments/{name}/preview` with
`{"groups":["workers"],"variables":{"worker":{"IMAGE":"registry/worker@sha256:..."}}}`.
Use targets, groups, both, or all alone. Values are scoped per selected target.
The result lists names, connectivity, variable keys and whether submitted values
would change the stored file. This does not verify running images. Creating a
deployment token accepts the same selection and freezes the current target IDs.
Omitting selection at creation grants only default. All legacy deploys routes, including history, require default because those runs only cover the original stack. Token creation and listing return the currently bound target names in `targets`. Detached grants disappear from the list and confer no access. Preview requires deploy permission and checks every selected binding.

### Releases
Under `/api/v1/deployments/{name}/releases`, POST the preview body with optional
`X-Nudge-Source` (commit or CI reference, 512 bytes maximum). Returns 202 and an ID.
GET lists recent IDs. GET `/{release}` shows ordered task status, images and safe
messages. DELETE `/{release}` cancels pending work. POST `/{release}/retry` starts
a new release for failed tasks after rechecking bindings and variables. A restart
fails unfinished tasks. Four stack operations may run concurrently across up to
16 active releases. Listing IDs is a user-only operation. A deploy token cannot list release IDs.
DELETE returns 409 when nothing remains queued. Each failed release can be retried
once. If that retry fails, retry the new release. Like ordinary deployment runs,
release snapshots retain submitted variable values in SQLite in plain text.
Keep credentials in stack secrets and pass only nonsecret deployment values. Conflicting ordinary stack operations can report busy.

### Selective CI deployments
A deployment bearer token with deploy scope can POST the preview body to
`/api/v1/deployments/{name}/releases?stream=1` for NDJSON progress or omit
stream for 202. Reading a release by ID requires runs:read and all its targets.
The token-only POST sibling `/webhook` additionally requires X-Nudge-Timestamp
(Unix seconds within five minutes) and Idempotency-Key (unique per delivery).
Use HTTPS. The bearer token authenticates the request. The unsigned timestamp only checks the caller's stated time. Duplicate protection depends on the delivery key. The same key and resolved plan return the original release while
retained. A changed plan under that key is rejected. Use a fresh key for a new build.

### Scheduling release tasks
Optional release and preview fields include `after` (target to selected prerequisites),
`canary` (run the first selected target alone), and `batch_size` (1–100 in
configured order). Cycles and missing selections are rejected. Only successful
tasks unblock dependants. PATCH a release with `{"paused":true}` or false to
pause pending tasks or resume. Running operations continue.

Admins may set `rollout_candidate` to an existing local blue/green candidate
for default. Start the rollout through the admin-only rollout endpoint first.
The default task waits for that exact candidate to complete and be active.
No variables can be supplied for that task. Use after to gate dependent stacks.
All switching, deadlines, draining and recovery remain with the rollout engine.

### Promotion, rollback and offline workers
Use the destination deployment's preview or releases endpoint. A signed-in
user needs edit permission on the source and deploy permission on the destination.
Map only IMAGE or *_IMAGE values pinned by SHA-256 from successful tasks.

```json
{"targets":["default"],"promotion":{"deployment":"staging","release":42,"images":[{"from":"default","variable":"IMAGE","to":"default","set":"APP_IMAGE"}]}}
```

For a rollback, name the same deployment and include acknowledge_rollback=true
inside promotion. Only the mapped images change. Database migrations and
persistent data are never rolled back. Destination checks and allowlists apply.

Set reconnect_seconds to 1–86400 for a bounded reconnect wait. A newer release
for the same stack supersedes pending reconnect work even when its first probe
finds an online host. Omit reconnect_seconds for ordinary FIFO behavior. The
deadline starts after dependencies and earlier stack operations finish and
includes pauses and slot waits. Restart fails outstanding work.
Set skip_unchanged=true for pinned image substitutions on local files. Skipping
requires the previous successful snapshot to match Compose, environment, checks
and running container identities. Git stacks always execute. Mutable tags elsewhere in the Compose file
may change upstream without a local state change. Omit skip_unchanged to force
execution when those images should be refreshed.
