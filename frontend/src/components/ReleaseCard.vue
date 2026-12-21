<script setup lang="ts">
import { computed, ref, onUnmounted, watch } from 'vue';
import {
  getTargets,
  saveTargets,
  listEnvironments,
  listStacks,
  previewRelease,
  startRelease,
  listReleases,
  getRelease,
  retryRelease,
  cancelRelease,
  pauseRelease,
  type TargetConfig,
  type Release,
  type TargetPreview,
  type ReleasePlan,
  type Environment,
} from '../api/client';
import FoldCard from './FoldCard.vue';
const props = defineProps<{ name: string; admin: boolean; deploy: boolean }>();
const config = ref<TargetConfig>();
const envs = ref<Environment[]>([]);
const stacks = ref<string[]>([]);
const env = ref(0);
const stack = ref('');
const alias = ref('');
const group = ref('');
const selected = ref<string[]>([]);
const groups = ref<string[]>([]);
const vars = ref<Record<string, string>>({});
const preview = ref<TargetPreview[]>([]);
const ids = ref<number[]>([]);
const release = ref<Release>();
const busy = ref(false);
const error = ref('');
const dirty = ref(false);
let timer: ReturnType<typeof setTimeout> | undefined;
let closed = false;
onUnmounted(() => {
  closed = true;
  clearTimeout(timer);
});
const all = computed(() => (config.value ? [config.value.default, ...config.value.targets] : []));
const chosen = computed(() =>
  all.value.filter(
    (t) =>
      selected.value.includes(t.name) || groups.value.some((g) => config.value?.groups[g]?.includes(t.name)),
  ),
);
const plan = computed<ReleasePlan>(() => {
  const variables: ReleasePlan['variables'] = {};
  for (const t of chosen.value) {
    const values: Record<string, string> = {};
    for (const k of t.variables ?? []) {
      const v = vars.value[t.name + '.' + k]?.trim();
      if (v) values[k] = v;
    }
    variables[t.name] = values;
  }
  return { revision: config.value?.revision, targets: selected.value, groups: groups.value, variables };
});
watch(
  plan,
  () => {
    preview.value = [];
  },
  { deep: true },
);
async function run(fn: () => Promise<void>) {
  busy.value = true;
  error.value = '';
  try {
    await fn();
  } catch (e) {
    error.value = String(e);
  } finally {
    busy.value = false;
  }
}
async function show(id: number) {
  clearTimeout(timer);
  const r = await getRelease(props.name, id);
  if (closed) return;
  release.value = r;
  if (r.status === 'running')
    timer = setTimeout(() => {
      if (release.value?.id === id)
        void show(id).catch((e) => {
          error.value = String(e);
        });
    }, 2500);
}
async function load() {
  config.value = await getTargets(props.name);
  ids.value = await listReleases(props.name);
  if (ids.value[0]) await show(ids.value[0]);
  if (props.admin) envs.value = await listEnvironments();
}
async function apply() {
  if (!config.value) return;
  config.value = await saveTargets(props.name, config.value);
  dirty.value = false;
  selected.value = [];
  groups.value = [];
  vars.value = {};
}
let stackRequest = 0;
async function loadStacks() {
  const request = ++stackRequest;
  stack.value = '';
  stacks.value = [];
  error.value = '';
  try {
    const result = await listStacks(String(env.value));
    if (!closed && request === stackRequest) stacks.value = result.map((s) => s.name);
  } catch (e) {
    if (!closed && request === stackRequest) error.value = String(e);
  }
}
function attach() {
  if (!config.value || !stack.value || !alias.value) return;
  config.value.targets.push({ name: alias.value, environment: env.value, stack: stack.value, variables: [] });
  dirty.value = true;
  alias.value = '';
  stack.value = '';
}
function detach(name: string) {
  const c = config.value;
  if (!c) return;
  c.targets = c.targets.filter((t) => t.name !== name);
  for (const [key, names] of Object.entries(c.groups)) {
    c.groups[key] = names.filter((n) => n !== name);
    if (!c.groups[key].length) delete c.groups[key];
  }
  dirty.value = true;
}
async function launch(retry?: number) {
  const result = retry ? await retryRelease(props.name, retry) : await startRelease(props.name, plan.value);
  preview.value = [];
  ids.value = await listReleases(props.name);
  await show(result.id);
}
</script>
<template>
  <FoldCard fold-id="deployment.targets">
    <template #title>Targets and releases</template>
    <p v-if="error" role="alert">{{ error }}</p>
    <button v-if="!config" :disabled="busy" @click="run(load)">View targets and history</button>
    <fieldset v-else :disabled="busy">
      <div v-for="t in all" :key="t.name" class="binding">
        <label
          ><input v-if="deploy" v-model="selected" type="checkbox" :value="t.name" />
          <strong>{{ t.name }}</strong> ·
          {{ envs.find((e) => e.id === t.environment)?.name ?? t.environment }} / {{ t.stack }}</label
        >
        <template v-if="admin && t.name !== 'default'">
          <label
            >Allowed variables<input
              :value="t.variables?.join(', ')"
              @change="
                t.variables = ($event.target as HTMLInputElement).value.split(/[,\s]+/).filter(Boolean);
                dirty = true;
              "
          /></label>
          <button @click="detach(t.name)">Detach</button>
        </template>
      </div>
      <details v-if="admin">
        <summary>Attach a stack</summary>
        <form class="row" @submit.prevent="attach">
          <label
            >Environment<select v-model="env" required @change="loadStacks">
              <option disabled :value="0">Choose environment</option>
              <option v-for="e in envs" :key="e.id" :value="e.id">{{ e.name }}</option>
            </select></label
          >
          <label
            >Stack<select v-model="stack" required>
              <option v-for="s in stacks" :key="s">{{ s }}</option>
            </select></label
          >
          <label>Target name<input v-model.trim="alias" required pattern="[a-z0-9][a-z0-9\-]{0,62}" /></label>
          <button :disabled="all.some((t) => t.name === alias)">Add target</button>
        </form>
      </details>
      <div v-for="(members, key) in config.groups" :key="key" class="row">
        <label
          ><input v-if="deploy" v-model="groups" type="checkbox" :value="key" /> {{ key }} ·
          {{ members.join(', ') }}</label
        >
        <button
          v-if="admin"
          @click="
            delete config.groups[key];
            dirty = true;
          "
        >
          Remove group
        </button>
      </div>
      <form
        v-if="admin"
        class="row"
        @submit.prevent="
          config.groups[group] = [...selected];
          group = '';
          dirty = true;
        "
      >
        <label
          >Group for checked targets<input v-model.trim="group" required pattern="[a-z0-9][a-z0-9\-]{0,62}"
        /></label>
        <button :disabled="!selected.length">Set group</button>
      </form>
      <button v-if="admin && dirty" @click="run(apply)">Save targets and groups</button>
      <template v-if="deploy && !dirty && chosen.length">
        <div v-for="t in chosen" :key="t.name" class="row">
          <label v-for="k in t.variables" :key="k"
            >{{ t.name }} · {{ k }}<input v-model="vars[t.name + '.' + k]" placeholder="Keep current value"
          /></label>
        </div>
        <button
          @click="
            run(async () => {
              preview = await previewRelease(name, plan);
            })
          "
        >
          Preview release
        </button>
        <p v-for="p in preview" :key="p.name">
          {{ p.name }} · {{ p.online ? 'Online' : 'Offline' }} ·
          {{ p.variables_unchanged ? 'Variables unchanged' : p.variables.join(', ') }}
          <code v-for="(image, key) in p.images" :key="key">{{ key }} = {{ image }}</code>
        </p>
        <button v-if="preview.length" @click="run(() => launch())">
          Deploy {{ preview.length }} selected
        </button>
      </template>
      <hr />
      <div class="row">
        <label v-if="ids.length"
          >Release<select
            :value="release?.id"
            @change="run(() => show(Number(($event.target as HTMLSelectElement).value)))"
          >
            <option v-for="id in ids" :key="id" :value="id">#{{ id }}</option>
          </select></label
        >
        <span v-else>No releases yet</span>
        <button
          @click="
            run(async () => {
              ids = await listReleases(name);
              if (ids[0]) await show(ids[0]);
            })
          "
        >
          Refresh history
        </button>
      </div>
      <template v-if="release">
        <p>
          {{ release.actor }} · {{ new Date(release.created).toLocaleString() }} · {{ release.source }} ·
          {{ release.status }}
        </p>
        <div v-for="t in release.tasks" :key="t.name" class="binding">
          <strong>{{ t.name }}</strong> {{ t.status }} {{ t.message
          }}<code v-if="t.before || t.after">{{ t.before }} → {{ t.after }}</code>
        </div>
        <button v-if="deploy && release.status === 'failed'" @click="run(() => launch(release?.id))">
          Retry failed targets
        </button>
        <button
          v-if="deploy && release.status === 'running'"
          @click="
            run(async () => {
              if (release) {
                await pauseRelease(name, release.id, !release.paused);
                await show(release.id);
              }
            })
          "
        >
          {{ release.paused ? 'Resume' : 'Pause pending' }}</button
        ><button
          v-if="deploy && release.status === 'running'"
          @click="
            run(async () => {
              if (release) await cancelRelease(name, release.id);
            })
          "
        >
          Cancel pending
        </button>
      </template>
    </fieldset>
  </FoldCard>
</template>
<style scoped>
fieldset {
  border: 0;
  padding: 0;
  min-width: 0;
}
.binding,
.row {
  display: flex;
  align-items: center;
  gap: 0.8rem;
  flex-wrap: wrap;
  margin: 0.8rem 0;
  overflow-wrap: anywhere;
}
label {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  flex-wrap: wrap;
}
summary {
  cursor: pointer;
}
</style>
