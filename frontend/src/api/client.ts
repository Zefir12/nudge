// Typed wrapper around nudge's /api/v1. Every request goes through apiFetch, so auth and
// error handling live in one place.

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    // fields holds a message per invalid field ("image", "ports.0.host_port"), if any.
    readonly fields: Record<string, string> = {},
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

let onUnauthorized: (() => void) | null = null;

// setUnauthorizedHandler registers what happens when a request answers 401 because the
// session ended (the app sends the user to login).
export function setUnauthorizedHandler(fn: (() => void) | null) {
  onUnauthorized = fn;
}

export interface FetchOptions {
  // Whether a 401 calls the unauthorized handler (default true). Off for the calls whose
  // 401 means something else: a wrong password, or "not logged in" while checking.
  redirectOn401?: boolean;
}

export async function apiFetch<T>(path: string, init?: RequestInit, opts?: FetchOptions): Promise<T> {
  const res = await send(path, init, opts);
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

// send makes the request and turns an error status into an ApiError.
async function send(path: string, init?: RequestInit, opts?: FetchOptions): Promise<Response> {
  const res = await fetch(`/api/v1${path}`, {
    ...init,
    credentials: 'same-origin',
    headers: {
      Accept: 'application/json',
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...init?.headers,
    },
  });
  if (!res.ok) {
    // HTTP/2 has no status text, and an empty message reads as no error at all.
    let message = res.statusText || `Request failed (${res.status})`;
    let fields: Record<string, string> = {};
    try {
      const body = (await res.json()) as { error?: string; fields?: Record<string, string> };
      if (body.error) message = body.error;
      if (body.fields) fields = body.fields;
    } catch {
      // Not JSON (a proxy's error page): keep the status text.
    }
    if (res.status === 401 && (opts?.redirectOn401 ?? true)) onUnauthorized?.();
    throw new ApiError(res.status, message, fields);
  }
  return res;
}

const post = (body: unknown): RequestInit => ({ method: 'POST', body: JSON.stringify(body) });

export interface Health {
  status: string;
  version: string;
}

export const getHealth = (init?: RequestInit) => apiFetch<Health>('/health', init);

export type Role = 'admin' | 'user';

export interface User {
  id: number;
  username: string;
  created_at: string;
  role: Role;
  // admin: the user may do admin-only actions (the UI hides them otherwise).
  admin: boolean;
  // sso: signs in through the SSO provider; no password to change in nudge.
  sso: boolean;
}

export interface Credentials {
  username: string;
  password: string;
}

// SetupRequest is the first admin's credentials and the setup token from the server's log.
export interface SetupRequest extends Credentials {
  token: string;
}

export const getSetupStatus = () => apiFetch<{ needed: boolean }>('/setup');
export const setup = (c: SetupRequest) => apiFetch<User>('/setup', post(c), { redirectOn401: false });
export const login = (c: Credentials) => apiFetch<User>('/auth/login', post(c), { redirectOn401: false });
// The caller navigates to login itself, so a 401 (session already gone) must not redirect too.
// An SSO user's logout answers with the provider's sign-out page; others get nothing.
export const logout = () =>
  apiFetch<{ logout_url: string } | undefined>('/auth/logout', { method: 'POST' }, { redirectOn401: false });

export interface AuthMethods {
  password: boolean;
  // providers: one sign-in button each.
  providers: { id: string; name: string }[];
}

export const getAuthMethods = () =>
  apiFetch<AuthMethods>('/auth/methods', undefined, { redirectOn401: false });
// ssoLoginUrl is where the browser goes (a navigation, not a fetch) to sign in with SSO.
export const ssoLoginUrl = (provider: string, redirect: string) =>
  `/api/v1/auth/oidc/${encodeURIComponent(provider)}/login?redirect=${encodeURIComponent(redirect)}`;
// changePassword changes the signed-in user's password; their other sessions end, and
// with revokeTokens their API tokens are deleted too.
export const changePassword = (current: string, next: string, revokeTokens: boolean) =>
  apiFetch<void>('/auth/password', post({ current, new: next, revoke_tokens: revokeTokens }));

export const getMe = () => apiFetch<User>('/auth/me', undefined, { redirectOn401: false });

export interface Token {
  id: number;
  name: string;
  prefix: string;
  created_at: string;
  last_used_at: string | null;
}

// CreatedToken carries the secret, which the API returns only once.
export interface CreatedToken extends Token {
  token: string;
}

export const listTokens = () => apiFetch<Token[]>('/tokens');
export const createToken = (name: string) => apiFetch<CreatedToken>('/tokens', post({ name }));
export const deleteToken = (id: number) => apiFetch<void>(`/tokens/${id}`, { method: 'DELETE' });

// createBackup asks for a backup of the server's data, encrypted with passphrase, and
// returns it with the file name the server gives it.
export async function createBackup(passphrase: string): Promise<{ blob: Blob; name: string }> {
  const res = await send('/backup', post({ passphrase }));
  const disposition = res.headers.get('Content-Disposition') ?? '';
  const name = /filename="([^"]+)"/.exec(disposition)?.[1] ?? 'nudge.nudgebak';
  return { blob: await res.blob(), name };
}

// AuditEntry is one write through the API; environment is an environment ID.
export interface AuditEntry {
  id: number;
  time: string;
  user: string;
  token: string;
  environment: string;
  action: string;
  target: string;
  status: number;
}

export interface AuditPage {
  entries: AuditEntry[];
  // next is the before= cursor of the next page, null on the last one.
  next: number | null;
}

export interface AuditFilter {
  user?: string;
  environment?: string;
  q?: string;
  failed?: boolean;
  before?: number;
  limit?: number;
}

export function listAudit(f: AuditFilter = {}) {
  const q = new URLSearchParams();
  if (f.user) q.set('user', f.user);
  if (f.environment) q.set('environment', f.environment);
  if (f.q) q.set('q', f.q);
  if (f.failed !== undefined) q.set('failed', String(f.failed));
  if (f.before) q.set('before', String(f.before));
  if (f.limit) q.set('limit', String(f.limit));
  return apiFetch<AuditPage>(`/audit${q.size ? `?${q}` : ''}`);
}

// Registry credentials for image pulls; the API never returns the password.
export interface Registry {
  id: number;
  name: string;
  address: string;
  username: string;
  // kind is how the server browses the registry; owners are the Forgejo users/orgs
  // listed (forgejo only); plain_http browses it without TLS.
  kind: RegistryKind;
  owners: string[];
  plain_http: boolean;
  created_at: string;
  updated_at: string;
}

export type RegistryKind = 'generic' | 'forgejo';

// RegistryInput creates or updates a registry; on update a missing password keeps the
// stored one, while a missing kind, owners or plain_http resets them.
export interface RegistryInput {
  name: string;
  address: string;
  username: string;
  password?: string;
  kind?: RegistryKind;
  owners?: string[];
  plain_http?: boolean;
}

// Account is a user in the user management (admins only).
export interface Account {
  id: number;
  username: string;
  role: Role;
  disabled: boolean;
  // sso: signs in through the SSO provider, which sets the role; no password in nudge.
  sso: boolean;
  display_name: string;
  email: string;
  created_at: string;
}

export interface AccountChange {
  role?: Role;
  disabled?: boolean;
  password?: string;
}

export const listUsers = () => apiFetch<Account[]>('/users');
export const createUser = (u: { username: string; password: string; role: Role }) =>
  apiFetch<Account>('/users', post(u));
export const updateUser = (id: number, change: AccountChange) =>
  apiFetch<Account>(`/users/${id}`, { method: 'PATCH', body: JSON.stringify(change) });
export const deleteUser = (id: number) => apiFetch<void>(`/users/${id}`, { method: 'DELETE' });
// Re-link SSO identity: merges the duplicate SSO user into user id, which takes over its
// issuer and subject; the duplicate is deleted.
export const relinkUser = (id: number, duplicate: number) =>
  apiFetch<Account>(`/users/${id}/relink`, post({ duplicate }));
// The environments a user may use, by id (admins use every one).
export const getUserEnvironments = (id: number) =>
  apiFetch<{ environments: number[] }>(`/users/${id}/environments`);
export const setUserEnvironments = (id: number, environments: number[]) =>
  apiFetch<{ environments: number[] }>(`/users/${id}/environments`, {
    method: 'PUT',
    body: JSON.stringify({ environments }),
  });

// AllowanceLimits is what a user's containers may take in total in one environment.
export interface AllowanceLimits {
  cpus_milli: number;
  memory_bytes: number;
  disk_bytes: number;
  max_containers: number;
  // port_min..port_max are the host ports the user may publish; both 0 allows none.
  port_min: number;
  port_max: number;
  // images are image patterns (nginx, ghcr.io/me/*); empty allows any.
  images: string[];
  updated_at?: string;
}

export interface AllowanceUsage {
  cpus_milli: number;
  memory_bytes: number;
  disk_bytes: number;
  containers: number;
}

// Allowance is a user's allowance (null without one), what they use and what is left.
export interface Allowance {
  user: number;
  limits: AllowanceLimits | null;
  used: AllowanceUsage;
  left: AllowanceUsage | null;
}

// user is for admins; a user gets their own.
const allowancePath = (env: string, user?: number) =>
  `/environments/${env}/allowance${user === undefined ? '' : `?user=${user}`}`;
export const getAllowance = (env: string, user?: number) => apiFetch<Allowance>(allowancePath(env, user));
export const setAllowance = (env: string, user: number, limits: AllowanceLimits) =>
  apiFetch<AllowanceLimits>(allowancePath(env, user), { method: 'PUT', body: JSON.stringify(limits) });
export const deleteAllowance = (env: string, user: number) =>
  apiFetch<void>(allowancePath(env, user), { method: 'DELETE' });

// Single sign-on providers; the API never returns the client secret.
export interface OidcProvider {
  id: string;
  name: string;
  issuer: string;
  client_id: string;
  admin_role: string;
  user_role: string;
  require_mfa: boolean;
  session_ttl_minutes: number;
  enabled: boolean;
  // read_only: set by NUDGE_OIDC_*, can't be changed here.
  read_only: boolean;
  // secret_unreadable: the stored secret can't be decrypted; enter it again.
  secret_unreadable: boolean;
  // callback_url is the redirect URI to register at the provider.
  callback_url: string;
}

// OidcProviderInput creates or replaces a provider; on update a missing client_secret keeps
// the stored one and a missing enabled the current state. id is read on create only.
export interface OidcProviderInput {
  id?: string;
  name: string;
  issuer: string;
  client_id: string;
  client_secret?: string;
  admin_role: string;
  user_role: string;
  require_mfa: boolean;
  session_ttl_minutes: number;
  enabled?: boolean;
}

export const listOidcProviders = () =>
  apiFetch<{ callback_prefix: string; providers: OidcProvider[] }>('/oidc-providers');
export const createOidcProvider = (p: OidcProviderInput) =>
  apiFetch<OidcProvider>('/oidc-providers', post(p));
export const updateOidcProvider = (id: string, p: OidcProviderInput) =>
  apiFetch<OidcProvider>(`/oidc-providers/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(p),
  });
export const deleteOidcProvider = (id: string) =>
  apiFetch<void>(`/oidc-providers/${encodeURIComponent(id)}`, { method: 'DELETE' });

export const listRegistries = () => apiFetch<Registry[]>('/registries');
export const getRegistry = (id: number) => apiFetch<Registry>(`/registries/${id}`);
export const createRegistry = (r: RegistryInput) => apiFetch<Registry>('/registries', post(r));
export const updateRegistry = (id: number, r: RegistryInput) =>
  apiFetch<Registry>(`/registries/${id}`, { method: 'PUT', body: JSON.stringify(r) });
export const deleteRegistry = (id: number) => apiFetch<void>(`/registries/${id}`, { method: 'DELETE' });

// RegistryRepositories is a page of a registry's repositories; next is the cursor of
// the following page.
export interface RegistryRepositories {
  repositories: { name: string }[];
  next?: string;
}

export interface RegistryPlatform {
  os: string;
  architecture: string;
  variant?: string;
  digest: string;
  size: number;
}

// RegistryManifest describes a tag: an image has size and created, an index platforms.
// shared_tags are the other tags on the same digest (a generic registry's delete
// removes them too).
export interface RegistryManifest {
  repository: string;
  tag: string;
  digest: string;
  media_type: string;
  size?: number;
  created?: string;
  platforms: RegistryPlatform[];
  shared_tags: string[];
  shared_tags_complete: boolean;
}

export const listRegistryRepositories = (id: number, q = '', cursor = '') =>
  apiFetch<RegistryRepositories>(`/registries/${id}/repositories?${new URLSearchParams({ q, cursor })}`);
export const listRegistryTags = (id: number, repository: string) =>
  apiFetch<{ tag: string }[]>(`/registries/${id}/tags?${new URLSearchParams({ repository })}`);
export const getRegistryManifest = (id: number, repository: string, tag: string) =>
  apiFetch<RegistryManifest>(`/registries/${id}/manifest?${new URLSearchParams({ repository, tag })}`);
// deleteRegistryTag needs the tag's current digest, so a re-pushed tag isn't deleted.
export const deleteRegistryTag = (id: number, repository: string, tag: string, digest: string) =>
  apiFetch<void>(`/registries/${id}/tags?${new URLSearchParams({ repository, tag, digest })}`, {
    method: 'DELETE',
  });

// A notification webhook; the API never returns the URL's path or the header value.
export interface Webhook {
  id: number;
  name: string;
  // endpoint is the URL's scheme and host.
  endpoint: string;
  header_name: string;
  enabled: boolean;
  // events are the notifications it receives (WebhookEvent).
  events: string[];
  last_sent_at: string | null;
  last_error: string;
  created_at: string;
  updated_at: string;
}

// WebhookInput creates or updates a webhook; on update a missing url, header_value or
// events keeps the stored one, and an empty header_name sends no header.
export interface WebhookInput {
  name: string;
  url?: string;
  header_name: string;
  header_value?: string;
  enabled: boolean;
  events?: string[];
}

// webhookEvents are the events a webhook can receive, in the API's order; recoveries
// are sent only after their problem was.
export const webhookEvents = [
  { event: 'update.available', label: 'Image update available' },
  { event: 'container.unhealthy', label: 'Container unhealthy' },
  { event: 'container.healthy', label: 'Container healthy again' },
  { event: 'container.exited', label: 'Container exited with an error' },
  { event: 'agent.offline', label: 'Agent offline' },
  { event: 'agent.online', label: 'Agent back online' },
  { event: 'certificate.expiring', label: 'NPM certificate expires within 14 days' },
  { event: 'certificate.renewal_failed', label: 'NPM renewal requested through nudge failed' },
] as const;

// defaultWebhookEvents are a new webhook's events: the problems, without the recoveries.
export const defaultWebhookEvents = [
  'update.available',
  'container.unhealthy',
  'container.exited',
  'agent.offline',
];

// WebhookTest is the outcome of a test notification.
export interface WebhookTest {
  ok: boolean;
  error?: string;
}

export const listWebhooks = () => apiFetch<Webhook[]>('/webhooks');
export const createWebhook = (w: WebhookInput) => apiFetch<Webhook>('/webhooks', post(w));
export const updateWebhook = (id: number, w: WebhookInput) =>
  apiFetch<Webhook>(`/webhooks/${id}`, { method: 'PUT', body: JSON.stringify(w) });
export const deleteWebhook = (id: number) => apiFetch<void>(`/webhooks/${id}`, { method: 'DELETE' });
export const testWebhook = (id: number) => apiFetch<WebhookTest>(`/webhooks/${id}/test`, { method: 'POST' });

export interface Environment {
  id: number;
  name: string;
  kind: 'local' | 'agent';
  online: boolean;
  created_at: string;
  last_seen_at: string | null;
  // Only on agent environments. While its tunnel is up: the address it came from (admins
  // only) and the round trip of its last ping, in ms.
  agent?: { enrolled: boolean; version: string; address?: string; rtt_ms?: number };
}

export interface JoinToken {
  token: string;
  expires_at: string;
  // docker_run starts the agent on the remote host with this token.
  docker_run: string;
  // compose is the same agent as a compose file.
  compose: string;
}

export interface CreatedEnvironment extends Environment {
  join_token: JoinToken;
}

export interface DockerInfo {
  name: string;
  version: string;
  api_version: string;
  min_api_version: string;
  os: string;
  os_type: string;
  kernel_version: string;
  architecture: string;
  ncpu: number;
  mem_total: number;
  containers: number;
  containers_running: number;
  containers_paused: number;
  containers_stopped: number;
  images: number;
  storage_driver: string;
  docker_root_dir: string;
}

export interface EnvironmentDetail extends Environment {
  docker: DockerInfo;
}

export interface NpmSettings {
  url: string;
  identity: string;
}
export const getNpmSettings = (env: number) => apiFetch<NpmSettings>(`/environments/${env}/npm`);
export const connectNpm = (env: number, input: NpmSettings & { password?: string }, save: boolean) =>
  apiFetch<NpmSettings>(`/environments/${env}/npm${save ? '' : '/test'}`, {
    method: save ? 'PUT' : 'POST',
    body: JSON.stringify(input),
  });

export const listEnvironments = () => apiFetch<Environment[]>('/environments');
export const getEnvironment = (env: string) => apiFetch<EnvironmentDetail>(`/environments/${enc(env)}`);
export const createEnvironment = (name: string) =>
  apiFetch<CreatedEnvironment>('/environments', post({ name, kind: 'agent' }));
export const createJoinToken = (env: number) =>
  apiFetch<JoinToken>(`/environments/${env}/join-tokens`, { method: 'POST' });
export const deleteEnvironment = (env: number) =>
  apiFetch<void>(`/environments/${env}`, { method: 'DELETE' });

export const revokeAgent = (env: number) =>
  apiFetch<void>(`/environments/${env}/credentials`, { method: 'DELETE' });

export interface Port {
  private_port: number;
  protocol: string;
  host_ip: string;
  public_port: number;
}

export interface Mount {
  type: string;
  name: string;
  source: string;
  destination: string;
  rw: boolean;
}

export type ContainerState = 'created' | 'running' | 'paused' | 'restarting' | 'removing' | 'exited' | 'dead';

export interface ContainerSummary {
  id: string;
  name: string;
  image: string;
  image_id: string;
  command: string;
  created_at: string | null;
  state: ContainerState;
  status: string;
  health: string;
  ports: Port[];
  labels: Record<string, string>;
  networks: string[];
  mounts: Mount[];
}

export interface ContainerDetail {
  id: string;
  name: string;
  image: string;
  image_id: string;
  created_at: string | null;
  state: {
    status: ContainerState;
    running: boolean;
    paused: boolean;
    restarting: boolean;
    oom_killed: boolean;
    dead: boolean;
    pid: number;
    exit_code: number;
    error: string;
    started_at: string | null;
    finished_at: string | null;
    health: string;
  };
  restart_count: number;
  path: string;
  args: string[];
  config: {
    hostname: string;
    user: string;
    env: string[];
    cmd: string[];
    entrypoint: string[];
    working_dir: string;
    exposed_ports: string[];
    labels: Record<string, string>;
    tty: boolean;
  };
  restart_policy: { name: string; maximum_retry_count: number };
  network_mode: string;
  privileged: boolean;
  ports: Port[];
  mounts: Mount[];
  networks: {
    name: string;
    network_id: string;
    ip_address: string;
    gateway: string;
    mac_address: string;
    aliases: string[];
  }[];
}

export interface ImageSummary {
  id: string;
  tags: string[];
  digests: string[];
  created_at: string | null;
  size: number;
  labels: Record<string, string>;
  dangling: boolean;
}

export interface ImageDetail {
  id: string;
  tags: string[];
  digests: string[];
  created_at: string | null;
  size: number;
  author: string;
  comment: string;
  architecture: string;
  variant: string;
  os: string;
  config: {
    user: string;
    env: string[];
    cmd: string[];
    entrypoint: string[];
    working_dir: string;
    exposed_ports: string[];
    volumes: string[];
    labels: Record<string, string>;
  };
  layers: string[];
}

export interface Volume {
  name: string;
  driver: string;
  mountpoint: string;
  scope: string;
  created_at: string | null;
  labels: Record<string, string>;
  // size is the last measured size in bytes: null before the first measurement
  // (size_measured_at null too) or when the driver can't report it.
  size: number | null;
  size_measured_at: string | null;
}

export interface Network {
  id: string;
  name: string;
  driver: string;
  scope: string;
  created_at: string | null;
  internal: boolean;
  attachable: boolean;
  ingress: boolean;
  ipam: { subnet: string; ip_range: string; gateway: string }[];
  labels: Record<string, string>;
}

export interface NetworkDetail extends Network {
  options: Record<string, string>;
  containers: { id: string; name: string; ipv4_address: string; ipv6_address: string; mac_address: string }[];
}

// enc escapes a path segment; image references contain slashes.
const enc = encodeURIComponent;
const envPath = (env: string, rest: string) => `/environments/${enc(env)}${rest}`;
export interface NpmCertificate {
  id: number;
  provider: string;
  nice_name: string;
  domain_names: string[] | null;
  expires_on: string;
}
export interface DnsProvider {
  id: string;
  name: string;
  fields: string[];
}
export type CertificateRequest =
  | {
      provider: 'letsencrypt';
      domain_names: string[];
      dns_provider?: string;
      dns_provider_credentials?: string;
      propagation_seconds?: number;
    }
  | {
      provider: 'other';
      nice_name: string;
      certificate: string;
      certificate_key: string;
      intermediate_certificate?: string;
    };
const certificatePath = (env: string) => envPath(env, '/npm/certificates');
export const listCertificates = (env: string) => apiFetch<NpmCertificate[]>(certificatePath(env));
export const listDnsProviders = (env: string) =>
  apiFetch<DnsProvider[]>(certificatePath(env) + '/dns-providers');
export const createCertificate = (env: string, input: CertificateRequest) =>
  apiFetch<{ id: number }>(certificatePath(env), post(input));
export const renewCertificate = (env: string, id: number) =>
  apiFetch<void>(certificatePath(env) + '/' + id + '/renew', { method: 'POST' });
export const deleteCertificate = (env: string, id: number) =>
  apiFetch<void>(certificatePath(env) + '/' + id, { method: 'DELETE' });

export interface ProxyTarget {
  forward_scheme: 'http' | 'https';
  forward_host: string;
  forward_port: number;
  advanced_config: string;
}
export interface ProxyLocation extends ProxyTarget {
  id?: number;
  path: string;
  forward_path?: string;
  access_list_id?: number;
}
export interface ProxyHostInput extends ProxyTarget {
  domain_names: string[];
  locations: ProxyLocation[];
  ssl_forced: boolean;
  hsts_enabled: boolean;
  hsts_subdomains: boolean;
  http2_support: boolean;
  trust_forwarded_proto: boolean;
  block_exploits: boolean;
  caching_enabled: boolean;
  allow_websocket_upgrade: boolean;
  certificate_id: number;
  access_list_id: number;
}
export interface ProxyHost extends ProxyHostInput {
  id: number;
  enabled: boolean;
  meta: { nginx_online?: boolean };
}
export interface ProxyChoices {
  certificates: { id: number; nice_name: string; domain_names: string[] }[];
  access_lists: { id: number; name: string }[];
}
const proxyPath = (env: string) => envPath(env, '/npm/proxy-hosts');
export const listProxyHosts = (env: string) => apiFetch<ProxyHost[]>(proxyPath(env));
export const getProxyHost = (env: string, id: number) => apiFetch<ProxyHost>(proxyPath(env) + '/' + id);
export const proxyChoices = (env: string) => apiFetch<ProxyChoices>(proxyPath(env) + '/choices');
export const saveProxyHost = (env: string, id: number | undefined, input: ProxyHostInput) =>
  id === undefined
    ? apiFetch<ProxyHost>(proxyPath(env), post(input))
    : apiFetch<ProxyHost>(proxyPath(env) + '/' + id, { method: 'PUT', body: JSON.stringify(input) });
export const changeProxyHost = (env: string, id: number, action: 'enable' | 'disable' | 'delete') => {
  const path = proxyPath(env) + '/' + id;
  return action === 'delete'
    ? apiFetch<void>(path, { method: 'DELETE' })
    : apiFetch<void>(path + '/' + action, { method: 'POST' });
};

export const listContainers = (env: string) => apiFetch<ContainerSummary[]>(envPath(env, '/containers'));
export const getContainer = (env: string, id: string) =>
  apiFetch<ContainerDetail>(envPath(env, `/containers/${enc(id)}`));
export const listImages = (env: string) => apiFetch<ImageSummary[]>(envPath(env, '/images'));
export const getImage = (env: string, id: string) =>
  apiFetch<ImageDetail>(envPath(env, `/images/${enc(id)}`));
export const listVolumes = (env: string) => apiFetch<Volume[]>(envPath(env, '/volumes'));
export const getVolume = (env: string, name: string) =>
  apiFetch<Volume>(envPath(env, `/volumes/${enc(name)}`));
export const listNetworks = (env: string) => apiFetch<Network[]>(envPath(env, '/networks'));
export const getNetwork = (env: string, id: string) =>
  apiFetch<NetworkDetail>(envPath(env, `/networks/${enc(id)}`));

// ContainerSpec is the part of a container's settings the create form edits.
export interface ContainerSpec {
  image: string;
  name: string;
  command: string[];
  env: string[];
  ports: { host_ip: string; host_port: number; container_port: number; protocol: string }[];
  mounts: { type: 'volume' | 'bind'; source: string; target: string; read_only: boolean }[];
  networks: string[];
  restart_policy: string;
  labels: Record<string, string>;
}

export interface CreatedContainer {
  id: string;
  warnings: string[];
}

export const createContainer = (env: string, spec: ContainerSpec, start: boolean) =>
  apiFetch<CreatedContainer>(envPath(env, '/containers'), post({ ...spec, start }));
export const getContainerSpec = (env: string, id: string) =>
  apiFetch<ContainerSpec>(envPath(env, `/containers/${enc(id)}/spec`));
// recreateContainer replaces the container, with spec's settings if given; pull pulls
// its image first.
export const recreateContainer = (
  env: string,
  id: string,
  opts: { pull?: boolean; spec?: ContainerSpec } = {},
) => apiFetch<CreatedContainer>(envPath(env, `/containers/${enc(id)}/recreate`), post(opts));

// TenantSpec is a user's container: the server builds Docker's settings from it, checked
// against the allowance. name is without the user's prefix; host_port 0 takes a free one
// of the user's range; mounts and networks name the user's own volumes and networks.
export interface TenantSpec {
  image: string;
  name: string;
  command: string[];
  entrypoint: string[];
  env: string[];
  cpus_milli: number;
  memory_bytes: number;
  ports: { host_port: number; container_port: number; protocol: string }[];
  mounts: { volume: string; target: string; read_only: boolean }[];
  networks: string[];
  restart_policy: string;
  // healthcheck null keeps the image's.
  healthcheck: TenantHealth | null;
  labels: Record<string, string>;
}

export interface TenantHealth {
  command: string[];
  interval_seconds: number;
  timeout_seconds: number;
  start_period_seconds: number;
  retries: number;
}

export const createTenantContainer = (env: string, spec: TenantSpec, start: boolean) =>
  apiFetch<CreatedContainer>(envPath(env, '/user-containers'), post({ ...spec, start }));
export const getTenantSpec = (env: string, id: string) =>
  apiFetch<TenantSpec>(envPath(env, `/user-containers/${enc(id)}/spec`));
// recreateTenantContainer pulls the image and replaces the container with spec's settings.
export const recreateTenantContainer = (env: string, id: string, spec: TenantSpec) =>
  apiFetch<CreatedContainer>(envPath(env, `/user-containers/${enc(id)}/recreate`), post(spec));

// UpdatedContainer is the outcome of an update: updated is false when the registry had
// nothing newer and the container was left alone; id is the (new) container's.
export interface UpdatedContainer {
  updated: boolean;
  id: string;
  previous_image_id: string;
  image_id: string;
}

// updateContainer pulls the container's image and recreates it if that brought a newer one.
export const updateContainer = (env: string, id: string) =>
  apiFetch<UpdatedContainer>(envPath(env, `/containers/${enc(id)}/update`), post({}));

export type ContainerAction = 'start' | 'stop' | 'restart' | 'kill';
export const containerAction = (env: string, id: string, action: ContainerAction) =>
  apiFetch<void>(envPath(env, `/containers/${enc(id)}/${action}`), { method: 'POST' });
// force kills a running container first; volumes also removes its anonymous volumes.
export function removeContainer(env: string, id: string, opts: { force?: boolean; volumes?: boolean } = {}) {
  const q = new URLSearchParams();
  if (opts.force) q.set('force', 'true');
  if (opts.volumes) q.set('volumes', 'true');
  const query = q.size ? `?${q}` : '';
  return apiFetch<void>(envPath(env, `/containers/${enc(id)}${query}`), { method: 'DELETE' });
}

export interface LogLine {
  stream: 'stdout' | 'stderr';
  // time is the daemon's timestamp, when asked for.
  time?: string;
  line: string;
}

export interface LogOptions {
  follow?: boolean;
  tail?: number | 'all';
  timestamps?: boolean;
}

export interface LogHandlers {
  onLine: (l: LogLine) => void;
  // onEnd runs once when the stream ends: without an error when the container stopped
  // or every line asked for was sent.
  onEnd: (error?: string) => void;
}

// streamLogs opens the container's log WebSocket (the browser sends the session cookie)
// and returns a function that closes it, which also stops the stream on the Docker host.
export function streamLogs(env: string, id: string, opts: LogOptions, h: LogHandlers): () => void {
  const q = new URLSearchParams();
  if (opts.follow) q.set('follow', 'true');
  if (opts.timestamps) q.set('timestamps', 'true');
  if (opts.tail !== undefined) q.set('tail', String(opts.tail));
  return openStream<LogLine>(
    envPath(env, `/containers/${enc(id)}/logs?${q}`),
    'log',
    (m) => m.line !== undefined,
    h.onLine,
    h.onEnd,
  );
}

// socketURL is the WebSocket URL of a path under /api/v1 on this host.
function socketURL(path: string): string {
  const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${scheme}//${location.host}/api/v1${path}`;
}

// openStream opens a WebSocket under /api/v1 that sends items, then a last frame with
// done or error, and returns a function that closes it. onEnd runs once, unless the
// caller closed the socket.
function openStream<T>(
  path: string,
  what: string,
  isItem: (m: Partial<T>) => boolean,
  onItem: (item: T) => void,
  onEnd: (error?: string) => void,
): () => void {
  const ws = new WebSocket(socketURL(path));
  let ended = false;
  const end = (error?: string) => {
    if (ended) return;
    ended = true;
    onEnd(error);
  };
  ws.onmessage = (ev: MessageEvent<string>) => {
    let m: Partial<T> & { done?: boolean; error?: string };
    try {
      m = JSON.parse(ev.data) as typeof m;
    } catch {
      end(`The ${what} stream sent a malformed frame.`);
      ws.close();
      return;
    }
    if (isItem(m)) onItem(m as T);
    else if (m.error) end(m.error);
    else if (m.done) end();
  };
  // A refused upgrade (session expired, container gone) only shows as a close.
  ws.onclose = () => end(`The ${what} stream closed unexpectedly.`);
  return () => {
    ended = true;
    ws.close();
  };
}

export interface ExecOptions {
  // cmd is the command and its arguments split on spaces (no shell quoting); the
  // server runs /bin/sh without one.
  cmd?: string;
  cols?: number;
  rows?: number;
}

export interface ExecEnd {
  // exitCode is the process's, when it ended and the host reported it.
  exitCode?: number;
  error?: string;
}

export interface ExecHandlers {
  onOutput: (data: Uint8Array) => void;
  // onEnd runs once when the session ends, unless the caller closed it.
  onEnd: (end: ExecEnd) => void;
}

export interface ExecSession {
  send: (data: string) => void;
  resize: (cols: number, rows: number) => void;
  close: () => void;
}

// execChunk keeps input frames well under the server's 32 KiB message limit.
const execChunk = 16 << 10;

// openExec starts a command with a terminal in a running container. Input and output
// are binary frames; what is sent before the socket opens waits for it.
export function openExec(env: string, id: string, opts: ExecOptions, h: ExecHandlers): ExecSession {
  const q = new URLSearchParams();
  if (opts.cmd) q.set('cmd', opts.cmd);
  if (opts.cols && opts.rows) {
    q.set('cols', String(opts.cols));
    q.set('rows', String(opts.rows));
  }
  const ws = new WebSocket(socketURL(envPath(env, `/containers/${enc(id)}/exec?${q}`)));
  ws.binaryType = 'arraybuffer';
  let open = false;
  let ended = false;
  const pending: (string | Uint8Array<ArrayBuffer>)[] = [];
  const send = (frame: string | Uint8Array<ArrayBuffer>) => {
    if (ended) return;
    if (open) ws.send(frame);
    else pending.push(frame);
  };
  const end = (e: ExecEnd) => {
    if (ended) return;
    ended = true;
    h.onEnd(e);
  };
  ws.onopen = () => {
    open = true;
    for (const f of pending.splice(0)) ws.send(f);
  };
  ws.onmessage = (ev: MessageEvent<string | ArrayBuffer>) => {
    if (typeof ev.data !== 'string') {
      if (!ended) h.onOutput(new Uint8Array(ev.data));
      return;
    }
    let m: { done?: boolean; exit_code?: number; error?: string };
    try {
      m = JSON.parse(ev.data) as typeof m;
    } catch {
      end({ error: 'The terminal session sent a malformed frame.' });
      ws.close();
      return;
    }
    if (m.error) end({ error: m.error });
    else if (m.done) end({ exitCode: m.exit_code });
  };
  // A refused upgrade (container stopped, session expired) only shows as a close.
  ws.onclose = () => end({ error: 'The terminal session closed unexpectedly.' });
  const encoder = new TextEncoder();
  return {
    send: (data) => {
      const b = encoder.encode(data);
      for (let i = 0; i < b.length; i += execChunk) send(b.slice(i, i + execChunk));
    },
    resize: (cols, rows) => send(JSON.stringify({ type: 'resize', cols, rows })),
    close: () => {
      ended = true;
      ws.close();
    },
  };
}

// StatsSample is a container's usage: CPU as a percentage of one CPU (it can pass 100
// on several), memory without the page cache, network and block I/O as totals since
// the container started.
export interface StatsSample {
  time: string;
  cpu_percent: number;
  memory_usage: number;
  memory_limit: number;
  memory_percent: number;
  network_rx: number;
  network_tx: number;
  block_read: number;
  block_write: number;
  pids: number;
}

export interface StatsHandlers {
  onSample: (s: StatsSample) => void;
  // onEnd runs once when the stream ends: without an error when the container stopped.
  onEnd: (error?: string) => void;
}

// streamStats opens the container's stats WebSocket (a sample about every second) and
// returns a function that closes it.
export const streamStats = (env: string, id: string, h: StatsHandlers) =>
  openStream<StatsSample>(
    envPath(env, `/containers/${enc(id)}/stats`),
    'stats',
    (m) => m.time !== undefined,
    h.onSample,
    h.onEnd,
  );

// DockerEvent is one event of an environment's Docker host. id is a container or image
// ID, or a volume or network name; name is the object's name when the event has one.
export interface DockerEvent {
  time: string;
  type: string;
  action: string;
  id: string;
  name?: string;
  attributes?: Record<string, string>;
}

export interface EventHandlers {
  onEvent: (e: DockerEvent) => void;
  // onEnd runs once when the stream ends, always with an error: it has no natural end.
  onEnd: (error?: string) => void;
}

// streamEvents opens the environment's event WebSocket, all events or only those of the
// given object types, and returns a function that closes it.
export function streamEvents(env: string, types: string[], h: EventHandlers) {
  const q = new URLSearchParams();
  if (types.length) q.set('type', types.join(','));
  return openStream<DockerEvent>(
    envPath(env, `/events${types.length ? `?${q}` : ''}`),
    'event',
    (m) => m.action !== undefined,
    h.onEvent,
    h.onEnd,
  );
}

export interface ContainerUsage extends StatsSample {
  id: string;
  name: string;
}

export interface EnvironmentStats {
  // time is when the collector's tick this comes from was taken; absent when sampled now.
  time?: string;
  containers: ContainerUsage[];
  // skipped counts running containers that could not be sampled.
  skipped: number;
  total: Pick<
    StatsSample,
    'cpu_percent' | 'memory_usage' | 'network_rx' | 'network_tx' | 'block_read' | 'block_write'
  >;
}

// getEnvironmentStats samples every running container once (it takes about a second).
export const getEnvironmentStats = (env: string, signal?: AbortSignal) =>
  apiFetch<EnvironmentStats>(envPath(env, '/stats'), { signal });

// HostUsage is the whole machine's load: CPU as a percentage of every CPU (0-100, not of
// one CPU like the containers'), memory in use (all but what is available) and all of it.
export interface HostUsage {
  cpu_percent: number;
  memory_usage: number;
  memory_total: number;
}

// LiveUsage is one sample of an environment from its live usage stream: the overview's
// shape (a user's: of their containers) with the sample's time; `host` only for an admin,
// when the host can be read.
export interface LiveUsage extends EnvironmentStats {
  time: string;
  host?: HostUsage;
}

export interface LiveUsageHandlers {
  onUsage: (u: LiveUsage) => void;
  // onEnd runs once when the stream ends, always with an error: it has no natural end.
  onEnd: (error?: string) => void;
}

// streamLiveUsage opens the environment's live usage WebSocket: a frame per sample, the
// environment sampled faster while it is open. It returns a function that closes it.
export const streamLiveUsage = (env: string, h: LiveUsageHandlers) =>
  openStream<LiveUsage>(
    envPath(env, '/metrics/live'),
    'usage',
    (m) => m.time !== undefined,
    h.onUsage,
    h.onEnd,
  );

// UsageSummary is an environment's usage totals from the server's latest collection (a
// user's: of their containers): CPU as a percentage of one CPU, memory without the page
// cache, over `containers` sampled.
export interface UsageSummary {
  sampled_at: string;
  cpu_percent: number;
  memory_usage: number;
  containers: number;
  // host is the whole machine's load, for an admin when it can be read.
  host?: HostUsage;
}

// getEnvironmentSummary answers the environment's latest collected usage totals; 404 when
// there is no recent one (collection is off, or the environment is offline).
export const getEnvironmentSummary = (env: string) => apiFetch<UsageSummary>(envPath(env, '/stats/summary'));

// MetricsPoint is one bucket of a usage history: CPU (percent of one CPU) and memory
// averaged and at their maximum; network and block I/O are counters since each
// container started, at their largest in the bucket.
export interface MetricsPoint {
  time: string;
  cpu_percent: number;
  cpu_max: number;
  memory_usage: number;
  memory_max: number;
  network_rx: number;
  network_tx: number;
  block_read: number;
  block_write: number;
  // host is the whole machine's load averaged, in an admin's environment history.
  host?: HostUsage;
}

// MetricsHistory is a usage history, oldest point first; `source` says whether raw
// samples or hourly rollups answered and `step` is the bucket size in seconds.
export interface MetricsHistory {
  source: 'raw' | 'hourly';
  step: number;
  points: MetricsPoint[];
}

// MetricsRange picks a history: `since` a duration back (24h) or an RFC 3339 time,
// `resolution` a bucket size (15m); the server's defaults are 24h and as stored.
export interface MetricsRange {
  since?: string;
  resolution?: string;
}

function metricsQuery(r: MetricsRange): string {
  const q = new URLSearchParams();
  if (r.since) q.set('since', r.since);
  if (r.resolution) q.set('resolution', r.resolution);
  const s = q.toString();
  return s ? `?${s}` : '';
}

// getEnvironmentMetrics answers the environment's usage history (a user's: of their
// containers).
export const getEnvironmentMetrics = (env: string, range: MetricsRange = {}) =>
  apiFetch<MetricsHistory>(envPath(env, `/metrics${metricsQuery(range)}`));

// getContainerMetrics answers one container's usage history.
export const getContainerMetrics = (env: string, id: string, range: MetricsRange = {}) =>
  apiFetch<MetricsHistory>(envPath(env, `/containers/${enc(id)}/metrics${metricsQuery(range)}`));

// force also removes an image with several tags or used by stopped containers.
export const removeImage = (env: string, id: string, force = false) =>
  apiFetch<void>(envPath(env, `/images/${enc(id)}${force ? '?force=true' : ''}`), { method: 'DELETE' });

export interface PruneResult {
  deleted: string[];
  untagged: string[];
  space_reclaimed: number;
}

// all prunes every image no container uses, not only untagged ones.
export const pruneImages = (env: string, all = false) =>
  apiFetch<PruneResult>(envPath(env, `/images/prune${all ? '?all=true' : ''}`), { method: 'POST' });

export interface VolumeCreate {
  name?: string;
  driver?: string;
  options?: Record<string, string>;
  labels?: Record<string, string>;
}

export const createVolume = (env: string, v: VolumeCreate) =>
  apiFetch<Volume>(envPath(env, '/volumes'), post(v));
// force also removes a volume its driver can't remove; one in use is never removed.
export const removeVolume = (env: string, name: string, force = false) =>
  apiFetch<void>(envPath(env, `/volumes/${enc(name)}${force ? '?force=true' : ''}`), { method: 'DELETE' });

export interface VolumePruneResult {
  deleted: string[];
  space_reclaimed: number;
}

// all also prunes named volumes, not only anonymous ones.
// measureVolumes measures the volume sizes now; it resolves once they're stored.
export const measureVolumes = (env: string) =>
  apiFetch<void>(envPath(env, '/volumes/usage'), { method: 'POST' });

// DiskPart is what one kind of Docker object takes: bytes, what a prune of the unused
// ones would free, how many there are and how many are in use.
export interface DiskPart {
  size: number;
  reclaimable: number;
  count: number;
  active: number;
}

// EnvironmentDisk is Docker's disk usage by kind from the last measurement (null before
// the first) and the size of the disk under Docker's root dir (null when unknown).
export interface EnvironmentDisk {
  usage: {
    measured_at: string;
    volumes: DiskPart;
    images: DiskPart;
    build_cache: DiskPart;
    containers: DiskPart;
  } | null;
  disk: { total: number; free: number } | null;
}

// ActivityDay is one day's container events by hour of the day (24 counts).
export interface ActivityDay {
  date: string;
  counts: number[];
}

// getEnvironmentActivity answers the environment's container events per hour (a user's:
// of their containers) for the last days days in the browser's time zone, oldest first.
export const getEnvironmentActivity = (env: string, days = 7) => {
  const q = new URLSearchParams({ days: String(days), tz: Intl.DateTimeFormat().resolvedOptions().timeZone });
  return apiFetch<{ days: ActivityDay[] }>(envPath(env, `/activity?${q}`));
};

// getEnvironmentDisk answers the environment's disk usage (admins only).
export const getEnvironmentDisk = (env: string) => apiFetch<EnvironmentDisk>(envPath(env, '/disk'));

export const pruneVolumes = (env: string, all = false) =>
  apiFetch<VolumePruneResult>(envPath(env, `/volumes/prune${all ? '?all=true' : ''}`), { method: 'POST' });

export interface NetworkCreate {
  name: string;
  driver?: string;
  internal?: boolean;
  attachable?: boolean;
  ipv6?: boolean;
  subnet?: string;
  gateway?: string;
  ip_range?: string;
  options?: Record<string, string>;
  labels?: Record<string, string>;
}

export const createNetwork = (env: string, n: NetworkCreate) =>
  apiFetch<{ id: string; warnings: string[] }>(envPath(env, '/networks'), post(n));
export const removeNetwork = (env: string, id: string) =>
  apiFetch<void>(envPath(env, `/networks/${enc(id)}`), { method: 'DELETE' });
// pruneNetworks removes every custom network no container uses.
export const pruneNetworks = (env: string) =>
  apiFetch<{ deleted: string[] }>(envPath(env, '/networks/prune'), { method: 'POST' });

// PullEvent is one progress line of a pull; id names the layer, if any.
export interface PullEvent {
  id?: string;
  status?: string;
  current?: number;
  total?: number;
  error?: string;
  done?: boolean;
}

// pullImage pulls image and calls onEvent with each progress line. It resolves when the
// pull is done and throws an ApiError when it fails, before or during the stream.
export async function pullImage(
  env: string,
  image: string,
  onEvent: (e: PullEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  const res = await send(envPath(env, '/images/pull'), {
    ...post({ image }),
    signal,
    headers: { Accept: 'application/x-ndjson' },
  });
  await readLines<PullEvent>(res, 'pull', (ev) => {
    if (ev.error) throw new ApiError(502, ev.error);
    if (ev.done) return true;
    onEvent(ev);
    return false;
  });
}

// readLines calls handle with each JSON line of a stream (what names it in errors) until
// handle returns true; a stream that ends first is an error.
async function readLines<T>(res: Response, what: string, handle: (line: T) => boolean): Promise<void> {
  if (!res.body) throw new ApiError(res.status, `the ${what} returned no output`);
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buf = '';
  try {
    for (;;) {
      const { value, done } = await reader.read();
      buf += decoder.decode(value, { stream: !done });
      let nl;
      while ((nl = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, nl).trim();
        buf = buf.slice(nl + 1);
        if (!line) continue;
        if (handle(parseLine<T>(line))) return;
      }
      if (done) throw new ApiError(502, `the ${what} ended before it finished`);
    }
  } finally {
    // Closes the response on an early return or error; a finished stream ignores it.
    reader.cancel().catch(() => {});
  }
}

function parseLine<T>(line: string): T {
  try {
    return JSON.parse(line) as T;
  } catch {
    throw new ApiError(502, 'unreadable output from the server');
  }
}

export interface StackSummary {
  name: string;
  // containers counts the project's containers in any state, running those running.
  containers: number;
  running: number;
  // icon is the hash of the stack's icon, '' if none is set (stackIconUrl).
  icon: string;
}

export interface Stack extends StackSummary {
  compose: string;
  env: string;
  // services are the project's containers by compose service; a service shows up once it
  // has a container.
  services: StackService[];
  // git is where the compose file comes from; left out for a stack edited here.
  git?: StackGit;
}

export type StackGitAuth = 'none' | 'token' | 'ssh';

// StackGit is a stack's repository. Its token or key never comes back.
export interface StackGit {
  repo_url: string;
  ref: string;
  compose_path: string;
  env_path: string;
  // env_example_path is a file whose variables are only hints for the .env editor.
  env_example_path: string;
  auth: StackGitAuth;
  username: string;
  known_hosts: string;
  poll_seconds: number;
  // commit is the commit of the stack's files, what its last deploy from git brought.
  commit: string;
  last_error: string;
  checked_at?: string;
  pulled_at?: string;
  // credential_id is the saved credential the stack uses (0: none); only its owner finds it
  // in their listGitCredentials.
  credential_id?: number;
}

// StackGitInput sets a stack's repository; a left-out secret keeps the stored one. A new
// secret is saved to the user's account (as credential_name, by default the host and
// username); credential_id picks a saved one instead.
export interface StackGitInput {
  repo_url: string;
  ref: string;
  compose_path: string;
  env_path: string;
  // env_example_path is a file whose variables are only hints for the .env editor.
  env_example_path: string;
  auth: StackGitAuth;
  username: string;
  secret?: string;
  known_hosts: string;
  poll_seconds: number;
  credential_id?: number;
  credential_name?: string;
}

export const emptyStackGit = (): StackGitInput => ({
  repo_url: '',
  ref: '',
  compose_path: '',
  env_path: '',
  env_example_path: '',
  auth: 'none',
  username: '',
  secret: '',
  known_hosts: '',
  poll_seconds: 0,
});

// stackGitBody drops an empty secret, which means "keep the stored one", and an unset
// credential.
const stackGitBody = ({ secret, credential_id, credential_name, ...rest }: StackGitInput) => ({
  ...rest,
  ...(secret ? { secret } : {}),
  ...(credential_id ? { credential_id } : {}),
  ...(secret && credential_name ? { credential_name } : {}),
});

// GitCredential is a token or SSH key the user saved from the git stack form; its secret
// never comes back.
export interface GitCredential {
  id: number;
  name: string;
  auth: 'token' | 'ssh';
  username: string;
  created_at: string;
}

// listGitCredentials lists the user's own saved git credentials.
export const listGitCredentials = () => apiFetch<GitCredential[]>('/git-credentials');
// testStackGit tries a repository with the form's credential, saving nothing: the commit
// its ref points at. stack is the stack being edited, whose stored credential it may use.
export const testStackGit = (env: string, git: StackGitInput, stack?: string) =>
  apiFetch<{ commit: string }>(
    envPath(env, '/git/test'),
    post({ ...stackGitBody(git), ...(stack ? { stack } : {}) }),
  );

// GitScan is what a repository offers the git stack form: its branches and tags, and the
// compose and env files at the head of ref (the default branch when none was asked).
export interface GitScan {
  commit: string;
  ref: string;
  default_branch: string;
  branches: string[];
  tags: string[];
  compose_files: string[];
  env_files: string[];
  truncated: boolean;
}

// scanStackGit reads a repository with the form's credential, saving nothing, and lists
// what the form's second step offers.
export const scanStackGit = (env: string, git: StackGitInput, stack?: string) =>
  apiFetch<GitScan>(envPath(env, '/git/scan'), post({ ...stackGitBody(git), ...(stack ? { stack } : {}) }));

export interface StackService {
  name: string;
  containers: ContainerSummary[];
}

export interface ExposureInput {
  service: string;
  domain: string;
  forward_scheme: string;
  forward_host: string;
  forward_port: number;
  access_list_id: number;
  certificate_id: number;
  ssl_forced: boolean;
  allow_websocket_upgrade: boolean;
  dns_provider?: string;
  dns_provider_credentials?: string;
  propagation_seconds?: number;
}
export interface Exposure {
  service: string;
  host_id: number;
  domain_names: string[];
  forward_host: string;
  forward_port: number;
  enabled: boolean;
  certificate_id: number;
  expires_on: string;
  certificate_status: 'valid' | 'expiring' | 'expired' | 'missing' | 'unknown' | 'none';
}
const exposurePath = (env: string, stack: string) => envPath(env, '/stacks/' + enc(stack) + '/exposures');
export const listExposures = (env: string, stack: string) => apiFetch<Exposure[]>(exposurePath(env, stack));
export const exposeService = (env: string, stack: string, input: ExposureInput) =>
  apiFetch<{ host_id: number; certificate_id: number }>(exposurePath(env, stack), post(input));

export interface StackFiles {
  compose: string;
  env: string;
}

// StackLine is one line of compose's output.
export interface StackLine {
  stream: 'stdout' | 'stderr';
  line: string;
}

export const listStacks = (env: string) => apiFetch<StackSummary[]>(envPath(env, '/stacks'));
export const getStack = (env: string, name: string) => apiFetch<Stack>(envPath(env, `/stacks/${enc(name)}`));
export const createStack = (env: string, name: string, files: StackFiles) =>
  apiFetch<Stack>(envPath(env, '/stacks'), post({ name, ...files }));
export const updateStack = (env: string, name: string, files: StackFiles) =>
  apiFetch<void>(envPath(env, `/stacks/${enc(name)}`), { method: 'PUT', body: JSON.stringify(files) });
// createStackFromGit creates a stack whose compose file comes from a repository.
export const createStackFromGit = (env: string, name: string, git: StackGitInput, envFile: string) =>
  apiFetch<Stack>(envPath(env, '/stacks'), post({ name, env: envFile, git: stackGitBody(git) }));
// setStackGit makes a stack follow a repository, or another one, and reads its files now;
// the running stack changes at its next deploy.
export const setStackGit = (env: string, name: string, git: StackGitInput) =>
  apiFetch<StackGit>(envPath(env, `/stacks/${enc(name)}/git`), {
    method: 'PUT',
    body: JSON.stringify(stackGitBody(git)),
  });
// removeStackGit detaches a stack from its repository; it keeps its files.
export const removeStackGit = (env: string, name: string) =>
  apiFetch<void>(envPath(env, `/stacks/${enc(name)}/git`), { method: 'DELETE' });
// StackEnvExample is a git stack's env file at the head of its ref: its env_example_path
// or, without one, a .env.example, whose values are only hints (kind "example"); or else
// its env_path, whose values a pull sets in .env (kind "env").
export interface StackEnvExample {
  path: string;
  commit: string;
  content: string;
  kind: 'env' | 'example';
}
// getStackEnvExample reads a git stack's env file from its repository; it changes nothing.
export const getStackEnvExample = (env: string, name: string) =>
  apiFetch<StackEnvExample>(envPath(env, `/stacks/${enc(name)}/git/env-example`));
// checkStack asks compose about stack files without saving them: errors is empty if
// compose accepts them.
export const checkStack = (files: StackFiles) => apiFetch<{ errors: string[] }>('/stacks/check', post(files));
// removeStack deletes a stack's files; it must be down first.
export const removeStack = (env: string, name: string) =>
  apiFetch<void>(envPath(env, `/stacks/${enc(name)}`), { method: 'DELETE' });

// stackIconUrl is the URL of a stack's icon; hash (its `icon`) makes a new icon a new URL.
export const stackIconUrl = (env: string, name: string, hash: string) =>
  `/api/v1${envPath(env, `/stacks/${enc(name)}/icon`)}?v=${enc(hash)}`;

// iconUpload is the request that sends an icon file as the body (the server reads what it
// is from the bytes).
const iconUpload = (file: Blob): RequestInit => ({
  method: 'PUT',
  body: file,
  headers: { 'Content-Type': file.type || 'application/octet-stream' },
});

// setStackIcon uploads a PNG or SVG as a stack's icon and returns its hash.
export const setStackIcon = (env: string, name: string, file: Blob) =>
  apiFetch<{ icon: string }>(envPath(env, `/stacks/${enc(name)}/icon`), iconUpload(file));

export const removeStackIcon = (env: string, name: string) =>
  apiFetch<void>(envPath(env, `/stacks/${enc(name)}/icon`), { method: 'DELETE' });

// upStack deploys a stack (pull also pulls newer images: an update) and calls onLine with
// compose's output. It resolves with compose's exit code and throws an ApiError when the
// run fails before or during the stream.
export const upStack = (
  env: string,
  name: string,
  pull: boolean,
  onLine: (l: StackLine) => void,
  signal?: AbortSignal,
) => runStack(env, name, 'up', { pull }, onLine, signal);
// updateStackImages pulls the stack's images and deploys it, recording the services
// whose image changed in the update history; it streams like upStack.
export const updateStackImages = (
  env: string,
  name: string,
  onLine: (l: StackLine) => void,
  signal?: AbortSignal,
) => runStack(env, name, 'update', {}, onLine, signal);
// pullStackGit gets the stack's files from its repository and deploys them; it streams
// like upStack.
export const pullStackGit = (
  env: string,
  name: string,
  onLine: (l: StackLine) => void,
  signal?: AbortSignal,
) => runStack(env, name, 'git/pull', {}, onLine, signal);
// downStack stops and removes a stack's containers (volumes also its volumes).
export const downStack = (
  env: string,
  name: string,
  volumes: boolean,
  onLine: (l: StackLine) => void,
  signal?: AbortSignal,
) => runStack(env, name, 'down', { volumes }, onLine, signal);

async function runStack(
  env: string,
  name: string,
  op: 'up' | 'down' | 'update' | 'git/pull',
  body: unknown,
  onLine: (l: StackLine) => void,
  signal?: AbortSignal,
): Promise<number> {
  const res = await send(envPath(env, `/stacks/${enc(name)}/${op}`), {
    ...post(body),
    signal,
    headers: { Accept: 'application/x-ndjson' },
  });
  let code = 0;
  await readLines<Partial<StackLine> & { exit_code?: number; error?: string }>(res, `compose ${op}`, (ev) => {
    if (ev.error) throw new ApiError(502, ev.error);
    if (ev.exit_code !== undefined) {
      code = ev.exit_code;
      return true;
    }
    if (ev.stream && ev.line !== undefined) onLine({ stream: ev.stream, line: ev.line });
    return false;
  });
  return code;
}

// ImageUpdate is the last update check of an image as containers name it (image) and
// the image ID they ran: available means the registry has a newer version of the tag.
export interface ImageUpdate {
  image: string;
  image_id: string;
  status: 'available' | 'current' | 'unknown';
  local_digest: string;
  remote_digest: string;
  // error says why the status is unknown.
  error: string;
  checked_at: string;
}

export const listUpdates = (env: string) => apiFetch<ImageUpdate[]>(envPath(env, '/updates'));
// checkUpdates checks the environment's images now; it can take a while.
export const checkUpdates = (env: string) =>
  apiFetch<ImageUpdate[]>(envPath(env, '/updates/check'), post({}));

// SelfUpdate is the update state of nudge's own container: the server's, or an agent's
// on its environment. can_update is false when nudge can't replace it itself (reason).
export interface SelfUpdate {
  version: string;
  image?: string;
  status: 'available' | 'current' | 'unknown';
  local_digest?: string;
  remote_digest?: string;
  checked_at?: string;
  // error says why the status is unknown.
  error?: string;
  can_update: boolean;
  reason?: string;
}

// SelfUpdateStarted: started is false when the registry had nothing newer.
export interface SelfUpdateStarted {
  started: boolean;
}

export const getSystemUpdate = () => apiFetch<SelfUpdate>('/system/update');
export const checkSystemUpdate = () => apiFetch<SelfUpdate>('/system/update/check', post({}));
// startSystemUpdate pulls the server's image and, if newer, restarts nudge on it.
export const startSystemUpdate = () => apiFetch<SelfUpdateStarted>('/system/update', post({}));
export const getAgentUpdate = (env: string) => apiFetch<SelfUpdate>(envPath(env, '/agent/update'));
export const checkAgentUpdate = (env: string) =>
  apiFetch<SelfUpdate>(envPath(env, '/agent/update/check'), post({}));
export const startAgentUpdate = (env: string) =>
  apiFetch<SelfUpdateStarted>(envPath(env, '/agent/update'), post({}));

// UpdateRecord is an update made through nudge: the image a container (or a stack's
// service) ran before and after, for a rollback by hand. Digests are empty when unknown.
export interface UpdateRecord {
  id: number;
  kind: 'container' | 'stack';
  target: string;
  service: string;
  image: string;
  old_image_id: string;
  old_digest: string;
  new_image_id: string;
  new_digest: string;
  user: string;
  time: string;
}

// listUpdateHistory lists the environment's updates, newest first, or one container's or
// stack's (by name).
export const listUpdateHistory = (
  env: string,
  filter: { kind?: 'container' | 'stack'; target?: string } = {},
) => {
  const q = new URLSearchParams();
  if (filter.kind) q.set('kind', filter.kind);
  if (filter.target) q.set('target', filter.target);
  const qs = q.toString();
  return apiFetch<UpdateRecord[]>(envPath(env, `/updates/history${qs ? `?${qs}` : ''}`));
};

// DeployHookStatus is a deploy webhook run's status.
export type DeployHookStatus = 'queued' | 'running' | 'updated' | 'unchanged' | 'skipped' | 'failed';

// DeployHook is a deploy webhook: a URL a CI job or a Forgejo webhook calls to make one
// container or stack pull its image and redeploy. Its secret is never listed.
export interface DeployHook {
  id: string;
  name: string;
  kind: 'container' | 'stack';
  target: string;
  // tag_filter is a pattern a package event's version must match; '' for none.
  tag_filter: string;
  created_by: string;
  created_at: string;
  last_triggered_at: string | null;
  // last_status is the newest run's status, '' before the first.
  last_status: DeployHookStatus | '';
  url: string;
  // orphaned means the creator is no longer an admin: its triggers are refused.
  orphaned: boolean;
}

// DeployHookWithSecret is a webhook with its secret, answered only on create and rotate.
export interface DeployHookWithSecret extends DeployHook {
  secret: string;
}

// DeployHookRun is one trigger of a deploy webhook. The images are digests, or for a stack
// the changed services as service=ID lists.
export interface DeployHookRun {
  id: number;
  trigger: 'bearer' | 'signature';
  status: DeployHookStatus;
  queued_at: string;
  started_at: string | null;
  finished_at: string | null;
  image_before: string;
  image_after: string;
  error: string;
}

// DeployHookTarget is the container or stack a deploy webhook redeploys.
export type DeployHookTarget = { kind: 'container' | 'stack'; target: string };

const hooksPath = (env: string, rest = '') => envPath(env, `/webhooks${rest}`);

// listDeployHooks lists one container's or stack's deploy webhooks the user may see.
export const listDeployHooks = (env: string, t: DeployHookTarget) =>
  apiFetch<DeployHook[]>(hooksPath(env, `?${new URLSearchParams({ [t.kind]: t.target })}`));
export const createDeployHook = (
  env: string,
  t: DeployHookTarget,
  hook: { name: string; tag_filter: string },
) => apiFetch<DeployHookWithSecret>(hooksPath(env), post({ ...hook, [t.kind]: t.target }));
export const deleteDeployHook = (env: string, id: string) =>
  apiFetch<void>(hooksPath(env, `/${enc(id)}`), { method: 'DELETE' });
// rotateDeployHook gives a webhook a new secret; the old one stops working at once.
export const rotateDeployHook = (env: string, id: string) =>
  apiFetch<DeployHookWithSecret>(hooksPath(env, `/${enc(id)}/secret`), post({}));
export const listDeployHookRuns = (env: string, id: string) =>
  apiFetch<DeployHookRun[]>(hooksPath(env, `/${enc(id)}/runs`));

// Deployments: a stack CI deploys through, with members and deploy tokens of its own.
export type DeploymentAction = 'view' | 'deploy' | 'edit' | 'manage_tokens' | 'manage_members' | 'delete';
export type DeploymentRole = 'viewer' | 'deployer' | 'maintainer' | 'owner';

// DeploymentHealth says when a deployment's run succeeded: compose waits up to
// wait_seconds for healthy services, every container keeps running for stable_seconds,
// then the HTTP checks run in order (at most 10); rollback redeploys the replaced values
// when one fails, and remove_oneoffs removes the containers that exited with 0 after a
// run succeeded.
export interface DeploymentHealth {
  wait_seconds: number;
  stable_seconds: number;
  http_checks: DeploymentHttpCheck[];
  rollback: boolean;
  remove_oneoffs: boolean;
}

// DeploymentHttpCheck is a GET of http://127.0.0.1:port/path inside a container of service.
export interface DeploymentHttpCheck {
  service: string;
  port: number;
  path: string;
  status: number;
  timeout_seconds: number;
}

export interface Deployment {
  name: string;
  environment: number;
  stack: string;
  description: string;
  // variables are the stack's .env variables a deploy may set.
  variables: string[];
  health: DeploymentHealth;
  created_at: string;
  updated_at: string;
  // role is the caller's ('' for an admin who isn't a member); can what it may do.
  role: DeploymentRole | '';
  can: DeploymentAction[];
  // icon is the hash of the deployment's icon, '' if none is set (deploymentIconUrl).
  icon: string;
  // stack_icon is the hash of its stack's icon, '' if none is set (deploymentStackIconUrl).
  stack_icon: string;
}

export interface DeploymentInput {
  name: string;
  environment: number;
  stack: string;
  description: string;
  variables: string[];
  health?: DeploymentHealth;
}

export interface DeploymentMember {
  user_id: number;
  username: string;
  role: DeploymentRole;
}

export type DeployScope = 'deploy' | 'runs:read';

export interface DeployToken {
  targets?: string[];
  id: number;
  name: string;
  prefix: string;
  scopes: DeployScope[];
  created_by: string;
  created_at: string;
  expires_at: string | null;
  last_used_at: string | null;
}

export interface CreatedDeployToken extends DeployToken {
  // token is shown only this once.
  token: string;
}

export interface DeploymentRun {
  id: number;
  actor: string;
  actor_kind: 'user' | 'token';
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'superseded' | 'rolled_back';
  variables: Record<string, string>;
  previous: Record<string, string>;
  queued_at: string;
  started_at: string | null;
  finished_at: string | null;
  image_before: string;
  image_after: string;
  error: string;
  // step is the last step the run reached; warnings are what it skipped or worked around.
  step: '' | 'pulling' | 'deploying' | 'checking' | 'rolling_back';
  warnings: string[];
}

const depPath = (name: string, rest = '') => `/deployments/${enc(name)}${rest}`;

// deploymentIconUrl is the URL of a deployment's icon; hash (its `icon`) makes a new
// icon a new URL.
export const deploymentIconUrl = (name: string, hash: string) =>
  `/api/v1${depPath(name, '/icon')}?v=${enc(hash)}`;

// deploymentStackIconUrl is the URL of a deployment's stack's icon, which its members may
// see though the stack itself is for admins.
export const deploymentStackIconUrl = (name: string, hash: string) =>
  `/api/v1${depPath(name, '/stack-icon')}?v=${enc(hash)}`;

// setDeploymentIcon uploads a PNG or SVG as a deployment's icon and returns its hash.
export const setDeploymentIcon = (name: string, file: Blob) =>
  apiFetch<{ icon: string }>(depPath(name, '/icon'), iconUpload(file));

export const removeDeploymentIcon = (name: string) =>
  apiFetch<void>(depPath(name, '/icon'), { method: 'DELETE' });

export const listDeployments = () => apiFetch<Deployment[]>('/deployments');
export const getDeployment = (name: string) => apiFetch<Deployment>(depPath(name));
export const createDeployment = (d: DeploymentInput) => apiFetch<Deployment>('/deployments', post(d));
export const changeDeployment = (
  name: string,
  change: { description?: string; variables?: string[]; health?: DeploymentHealth },
) => apiFetch<Deployment>(depPath(name), { method: 'PATCH', body: JSON.stringify(change) });
export const deleteDeployment = (name: string) => apiFetch<void>(depPath(name), { method: 'DELETE' });

export const listDeploymentMembers = (name: string) =>
  apiFetch<DeploymentMember[]>(depPath(name, '/members'));
export const setDeploymentMember = (name: string, username: string, role: DeploymentRole) =>
  apiFetch<DeploymentMember>(depPath(name, '/members'), post({ username, role }));
export const removeDeploymentMember = (name: string, userID: number) =>
  apiFetch<void>(depPath(name, `/members/${userID}`), { method: 'DELETE' });

export const listDeployTokens = (name: string) => apiFetch<DeployToken[]>(depPath(name, '/tokens'));
export const createDeployToken = (
  name: string,
  token: { name: string; scopes: DeployScope[]; expires_at?: string; targets?: string[] },
) => apiFetch<CreatedDeployToken>(depPath(name, '/tokens'), post(token));
export const deleteDeployToken = (name: string, id: number) =>
  apiFetch<void>(depPath(name, `/tokens/${id}`), { method: 'DELETE' });

export const listDeploymentRuns = (name: string) => apiFetch<DeploymentRun[]>(depPath(name, '/deploys'));
// deploy queues a run and answers it at once (queued or running).
export const deploy = (name: string, variables: Record<string, string>) =>
  apiFetch<DeploymentRun>(depPath(name, '/deploys'), post({ variables }));

export type RoutingKind = 'redirection-hosts' | 'streams' | 'dead-hosts';
export interface RoutingRule {
  id: number;
  enabled: boolean;
  certificate_id: number;
  domain_names: string[] | null;
  ssl_forced: boolean;
  http2_support: boolean;
  hsts_enabled: boolean;
  hsts_subdomains: boolean;
  advanced_config: string;
  forward_scheme: string;
  forward_http_code: number;
  forward_domain_name: string;
  preserve_path: boolean;
  block_exploits: boolean;
  incoming_port: number;
  forwarding_host: string;
  forwarding_port: number;
  tcp_forwarding: boolean;
  udp_forwarding: boolean;
}
const routingPath = (env: string, kind: RoutingKind) => envPath(env, '/npm/routing/' + kind);
export const listRules = (env: string, kind: RoutingKind) => apiFetch<RoutingRule[]>(routingPath(env, kind));
export function saveRule(env: string, kind: RoutingKind, rule: RoutingRule) {
  const { id, enabled: _enabled, ...body } = rule;
  return apiFetch<RoutingRule>(routingPath(env, kind) + (id ? '/' + id : ''), {
    method: id ? 'PUT' : 'POST',
    body: JSON.stringify(body),
  });
}
export const deleteRule = (env: string, kind: RoutingKind, id: number) =>
  apiFetch<void>(routingPath(env, kind) + '/' + id, { method: 'DELETE' });

export interface RolloutInput {
  mode: 'drain' | 'handoff';
  service: string;
  host_id: number;
  domain: string;
  network: string;
  compose: string;
  source_id: string;
  source_origin: string;
  source_token: string;
  target_origin: string;
  target_token: string;
  wait_seconds: number;
  grace_seconds: number;
  max_seconds: number;
}

export interface RolloutStatus {
  phase:
    | 'idle'
    | 'queued'
    | 'provisioning'
    | 'handoff'
    | 'draining'
    | 'retiring'
    | 'complete'
    | 'aborted'
    | 'failed';
  mode?: RolloutInput['mode'];
  source?: string;
  candidate?: string;
  active?: string;
  message?: string;
  activity?: { sessions: number; requests: number; websockets: number; jobs: number };
  window: { deadline: string; zero_since: string };
  updated_at: string;
}

export const getRollout = (name: string) => apiFetch<RolloutStatus>(depPath(name, '/rollout'));
export const startRollout = (name: string, input: RolloutInput) =>
  apiFetch<RolloutStatus>(depPath(name, '/rollout'), post(input));
export const setDrainDeadline = (name: string, candidate: string, seconds: number) =>
  apiFetch<RolloutStatus>(depPath(name, '/rollout'), {
    method: 'PATCH',
    body: JSON.stringify({ candidate, seconds }),
  });

export interface DeploymentTarget {
  name: string;
  environment: number;
  stack: string;
  variables: string[];
  health?: DeploymentHealth;
}
export interface TargetConfig {
  revision: number;
  default: DeploymentTarget;
  targets: DeploymentTarget[];
  groups: Record<string, string[]>;
}
export interface ReleasePlan {
  revision?: number;
  targets: string[];
  groups: string[];
  variables: Record<string, Record<string, string>>;
}
export interface TargetPreview {
  images?: Record<string, string>;
  name: string;
  online: boolean;
  variables: string[];
  variables_unchanged: boolean;
}
export interface Release {
  paused: boolean;
  id: number;
  actor: string;
  created: string;
  source: string;
  status: string;
  tasks: { name: string; status: string; message: string; before: string; after: string }[];
}
export const getTargets = (name: string) => apiFetch<TargetConfig>(depPath(name, '/targets'));
export const saveTargets = (name: string, c: TargetConfig) =>
  apiFetch<TargetConfig>(depPath(name, '/targets'), { method: 'PUT', body: JSON.stringify(c) });
export const previewRelease = (name: string, p: ReleasePlan) =>
  apiFetch<TargetPreview[]>(depPath(name, '/preview'), post(p));
export const startRelease = (name: string, p: ReleasePlan) =>
  apiFetch<{ id: number }>(depPath(name, '/releases'), post(p));
export const listReleases = (name: string) => apiFetch<number[]>(depPath(name, '/releases'));
export const getRelease = (name: string, id: number) => apiFetch<Release>(depPath(name, '/releases/' + id));
export const retryRelease = (name: string, id: number) =>
  apiFetch<{ id: number }>(depPath(name, '/releases/' + id + '/retry'), post({}));
export const cancelRelease = (name: string, id: number) =>
  apiFetch<void>(depPath(name, '/releases/' + id), { method: 'DELETE' });

export const pauseRelease = (name: string, id: number, paused: boolean) =>
  apiFetch<void>(depPath(name, '/releases/' + id), { method: 'PATCH', body: JSON.stringify({ paused }) });
