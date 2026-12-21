<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue';
import {
  getEnvironment,
  getRollout,
  listExposures,
  listNetworks,
  setDrainDeadline,
  startRollout,
  type Deployment,
  type RolloutInput,
  type RolloutStatus,
} from '../api/client';
import { formatDate } from '../format';
import FoldCard from './FoldCard.vue';

const example =
  'services:\n  app:\n    image: registry.example.org/app:2\n    environment:\n      NUDGE_RELEASE_ID: ${COMPOSE_PROJECT_NAME}\n      START_PASSIVE: "true"';
const props = defineProps<{ deployment: Deployment }>();
const emit = defineEmits<{ managed: [boolean] }>();
const { name, stack, environment } = props.deployment;
const env = String(environment);
const status = ref<RolloutStatus>();
const local = ref<boolean>();
const busy = ref(false);
const editing = ref(false);
const error = ref('');
const routes = ref<{ service: string; host_id: number; domain: string }[]>([]);
const networks = ref<string[]>([]);
const selected = ref(0);
const duration = ref(600);
const fields = reactive<Omit<RolloutInput, 'host_id' | 'service' | 'domain'>>({
  mode: 'drain',
  network: '',
  compose: '',
  source_id: '',
  source_origin: '',
  source_token: '',
  target_origin: '',
  target_token: '',
  wait_seconds: 120,
  grace_seconds: 30,
  max_seconds: 0,
});
const phases = ['queued', 'provisioning', 'handoff', 'draining', 'retiring'];
const running = computed(() => phases.includes(status.value?.phase ?? ''));
const deadline = computed(() => {
  const value = status.value?.window.deadline;
  return value && !value.startsWith('0001-') ? formatDate(value) : 'No forced expiry';
});
let timer: ReturnType<typeof setTimeout> | undefined;
let disposed = false;
let revision = 0;
function reset() {
  fields.source_token = '';
  fields.target_token = '';
  fields.compose = '';
  editing.value = false;
}
function apply(next: RolloutStatus) {
  if (disposed) return;
  status.value = next;
  emit('managed', running.value || !!next.active?.startsWith('nudge-release-'));
  if (running.value) reset();
}
function schedule() {
  clearTimeout(timer);
  if (!disposed && running.value) timer = setTimeout(() => void refresh(), 5000);
}
function report(e: unknown) {
  error.value = e instanceof Error ? e.message : String(e);
}
async function refresh() {
  if (busy.value) return;
  const current = ++revision;
  try {
    const next = await getRollout(name);
    if (current !== revision) return;
    apply(next);
    error.value = '';
  } catch (e) {
    if (current === revision) report(e);
  } finally {
    if (current === revision) schedule();
  }
}
async function loadEnvironment() {
  try {
    local.value = (await getEnvironment(env)).kind === 'local';
    if (local.value && !disposed) await refresh();
  } catch (e) {
    report(e);
  }
}
onMounted(loadEnvironment);
onUnmounted(() => {
  disposed = true;
  clearTimeout(timer);
  reset();
});
async function open() {
  busy.value = true;
  error.value = '';
  try {
    const [hosts, nets] = await Promise.all([listExposures(env, stack), listNetworks(env)]);
    routes.value = hosts
      .filter((h) => h.enabled)
      .flatMap((h) =>
        h.domain_names
          .filter((domain) => !domain.includes('*'))
          .map((domain) => ({ service: h.service, host_id: h.host_id, domain })),
      );
    networks.value = nets
      .map((n) => n.name)
      .filter((n) => !['bridge', 'host', 'none'].includes(n) && /^[a-z0-9][a-z0-9_-]{0,62}$/.test(n));
    selected.value = 0;
    fields.source_id = status.value?.active ?? '';
    fields.network = '';
    editing.value = true;
  } catch (e) {
    report(e);
  } finally {
    busy.value = false;
  }
}
async function save(action: () => Promise<RolloutStatus>) {
  if (busy.value) return;
  revision++;
  busy.value = true;
  error.value = '';
  try {
    apply(await action());
  } catch (e) {
    report(e);
  } finally {
    busy.value = false;
    schedule();
  }
}
function submit() {
  const route = routes.value[selected.value];
  if (!route || !fields.network) return;
  if (
    !window.confirm(
      `Start a blue/green rollout for ${route.domain}? Regular stack deploys will be locked. ${fields.max_seconds ? 'The deadline can disconnect active users.' : ''}`,
    )
  )
    return;
  const input = { ...fields, ...route };
  fields.source_token = '';
  fields.target_token = '';
  void save(() => startRollout(name, input));
}
function change(seconds: number) {
  const id = status.value?.candidate;
  if (!id || status.value?.phase !== 'draining') return;
  const prompt =
    seconds === 0
      ? 'Finish draining now? Remaining connections will close and unsaved work may be lost.'
      : `Force retirement in ${seconds} seconds even if work remains?`;
  if (window.confirm(prompt)) void save(() => setDrainDeadline(name, id, seconds));
}
</script>

<template>
  <p v-if="local === undefined && error" class="muted">
    Could not load rollout availability. <button type="button" @click="loadEnvironment">Retry</button>
  </p>
  <FoldCard v-if="local" fold-id="deployment.rollout" :force-open="editing || running">
    <template #title>Blue/green rollout</template>
    <template #actions>
      <span v-if="status" class="chip" role="status">{{ status.phase }}</span>
      <button v-if="!editing" type="button" :disabled="busy" @click="refresh">Refresh</button>
    </template>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <template v-if="status">
      <div v-if="status.phase !== 'idle'" class="summary">
        <div>
          <span>Source</span><code>{{ status.source }}</code>
        </div>
        <div>
          <span>Candidate</span><code>{{ status.candidate }}</code>
        </div>
        <div>
          <span>Last confirmed active</span><code>{{ status.active }}</code>
        </div>
      </div>
      <ol v-if="running" class="steps">
        <li
          v-for="phase in phases"
          :key="phase"
          :aria-current="status.phase === phase ? 'step' : undefined"
          :class="{ done: phases.indexOf(phase) < phases.indexOf(status.phase) }"
        >
          {{ phase }}
        </li>
      </ol>
      <p v-if="status.message" role="status">{{ status.message }}</p>
      <p v-if="status.phase !== 'idle'" class="muted">
        {{ status.mode === 'drain' ? 'Connection drain' : 'Live handoff' }} · Updated
        {{ formatDate(status.updated_at) }}
      </p>
      <template v-if="status.phase === 'draining' || status.phase === 'retiring'">
        <div class="summary counts">
          <div v-for="k in ['sessions', 'requests', 'websockets', 'jobs'] as const" :key="k">
            <span>{{ k }}</span
            ><strong>{{ status.activity?.[k] ?? 'Unknown' }}</strong>
          </div>
        </div>
        <p>Deadline · {{ deadline }}</p>
        <form v-if="status.phase === 'draining'" class="row" @submit.prevent="change(duration)">
          <label
            >Seconds from now<input v-model.number="duration" type="number" min="1" max="604800" required
          /></label>
          <button type="submit" :disabled="busy">Set deadline</button>
          <button type="button" class="danger" :disabled="busy" @click="change(0)">Finish drain now</button>
        </form>
      </template>
      <template v-if="!running">
        <p class="muted">
          Requires a linked NPM host, a private HTTPS lifecycle endpoint on each release and a public release
          marker. Use this workflow for future releases once the stack is managed.
        </p>
        <button v-if="!editing" type="button" :disabled="busy" @click="open">New rollout</button>
        <template v-else>
          <p v-if="!routes.length">
            Expose a service through NPM with an enabled host and a concrete domain first.
          </p>
          <p v-else-if="!networks.length">Create a user-defined Docker network shared with NPM first.</p>
          <form v-else class="config" autocomplete="off" @submit.prevent="submit">
            <div class="fields">
              <label
                >Strategy<select v-model="fields.mode" name="mode">
                  <option value="drain">Drain existing connections</option>
                  <option value="handoff">Transfer live state</option>
                </select></label
              >
              <label
                >Linked service<select v-model="selected" required>
                  <option v-for="(r, i) in routes" :key="r.host_id + '-' + r.domain" :value="i">
                    {{ r.service }} · {{ r.domain }}
                  </option>
                </select></label
              >
              <label
                >Shared proxy network<select v-model="fields.network" name="network" required>
                  <option disabled value="">Select a network</option>
                  <option v-for="network in networks" :key="network" :value="network">{{ network }}</option>
                </select></label
              >
            </div>
            <p class="muted">
              {{
                fields.mode === 'drain'
                  ? 'Existing connections can continue on the source. New requests and reconnects go to the candidate.'
                  : 'The source pauses writes and transfers a snapshot directly to the candidate. Clients must reconnect.'
              }}
            </p>
            <label
              >Candidate Compose definition<textarea
                v-model="fields.compose"
                name="compose"
                required
                rows="7"
                spellcheck="false"
                :placeholder="example"
              />
            </label>
            <small
              >Use one passive image service. Omit secrets, mounts, network overrides and published ports. Use
              <code>${COMPOSE_PROJECT_NAME}</code> as its release ID.</small
            >
            <label
              >Source release ID<input v-model.trim="fields.source_id" name="source_id" required
            /></label>
            <div class="fields">
              <label
                >Source HTTPS origin<input
                  v-model.trim="fields.source_origin"
                  name="source_origin"
                  required
                  placeholder="https://blue.internal"
              /></label>
              <label
                >Target HTTPS origin<input
                  v-model.trim="fields.target_origin"
                  name="target_origin"
                  required
                  placeholder="https://{release}.internal"
              /></label>
            </div>
            <small
              >Use distinct private origins. The target can contain <code>{release}</code> for the generated
              name.</small
            >
            <div class="fields">
              <label
                >Source control token<input
                  v-model="fields.source_token"
                  name="source_token"
                  type="password"
                  autocomplete="new-password"
                  required
              /></label>
              <label
                >Target control token<input
                  v-model="fields.target_token"
                  name="target_token"
                  type="password"
                  autocomplete="new-password"
                  required
              /></label>
            </div>
            <div class="fields">
              <label
                >Startup wait (s)<input
                  v-model.number="fields.wait_seconds"
                  required
                  type="number"
                  min="1"
                  max="1800"
              /></label>
              <label
                >Idle grace (s)<input
                  v-model.number="fields.grace_seconds"
                  required
                  type="number"
                  min="0"
                  max="86400"
              /></label>
              <label
                >Maximum drain (s)<input
                  v-model.number="fields.max_seconds"
                  required
                  type="number"
                  min="0"
                  max="604800"
              /></label>
            </div>
            <small>Zero disables forced expiry. A positive maximum can end active games.</small>
            <div><button :disabled="busy" class="primary" type="submit">Start rollout</button></div>
          </form>
          <button class="cancel" type="button" :disabled="busy" @click="reset">Cancel</button>
        </template>
      </template>
    </template>
  </FoldCard>
</template>

<style scoped>
.summary,
.fields,
.steps {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr));
  gap: 0.8rem;
}
.summary > div {
  background: var(--field-bg);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 0.8rem;
  overflow-wrap: anywhere;
}
.summary span {
  display: block;
  text-transform: capitalize;
  color: var(--muted);
  margin-bottom: 0.4rem;
}
.counts strong {
  font-family: var(--mono);
  font-size: 1.15rem;
}
.steps {
  list-style: none;
  padding: 0;
  grid-template-columns: repeat(auto-fit, minmax(7rem, 1fr));
}
.steps li {
  border-top: 3px solid var(--border);
  padding-top: 0.4rem;
  text-transform: capitalize;
  color: var(--muted);
}
.steps .done {
  border-color: var(--text-soft);
}
.steps [aria-current] {
  border-color: var(--accent);
  color: var(--accent-strong);
}
.config,
.config label {
  display: grid;
  gap: 0.6rem;
  min-width: 0;
}
.config {
  margin-top: 1rem;
}
.config input,
.config select,
.config textarea {
  width: 100%;
  min-width: 0;
}
.config textarea {
  font-family: var(--mono);
  resize: vertical;
}
small {
  color: var(--muted);
}
.cancel {
  margin-top: 0.6rem;
}
</style>
