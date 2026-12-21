<script setup lang="ts">
import { ref } from 'vue';
import {
  getProxyHost,
  proxyChoices,
  saveProxyHost,
  type ProxyHostInput,
  type ProxyTarget,
} from '../api/client';
import { useLoad } from '../composables/useLoad';
import LoadState from './LoadState.vue';

const props = defineProps<{ env: string; id?: number }>();
const emit = defineEmits<{ cancel: []; saved: [] }>();
const tabs = ['Details', 'Custom locations', 'SSL', 'Advanced'] as const;
const tab = ref<(typeof tabs)[number]>('Details');
const saving = ref(false);
const failure = ref('');
const target = (): ProxyTarget => ({
  forward_scheme: 'http',
  forward_host: '',
  forward_port: 80,
  advanced_config: '',
});
const empty = (): ProxyHostInput => ({
  ...target(),
  domain_names: [],
  locations: [],
  certificate_id: 0,
  access_list_id: 0,
  ssl_forced: false,
  hsts_enabled: false,
  hsts_subdomains: false,
  http2_support: false,
  trust_forwarded_proto: false,
  caching_enabled: false,
  block_exploits: false,
  allow_websocket_upgrade: false,
});
const { data, error, loading, reload } = useLoad(
  () => props.env,
  async (env) => {
    const [choices, host] = await Promise.all([
      proxyChoices(env),
      props.id === undefined ? undefined : getProxyHost(env, props.id),
    ]);
    const form = empty();
    if (host) {
      const { id, enabled, meta, ...fields } = host;
      Object.assign(form, fields, { locations: host.locations ?? [] });
    }
    return { choices, form, domains: form.domain_names.join(', ') };
  },
);
async function save() {
  if (!data.value || saving.value) return;
  const { form, domains } = data.value;
  const names = domains.split(/[,\s]+/).filter(Boolean);
  if (!names.length || !form.forward_host.trim() || !form.forward_port) {
    tab.value = 'Details';
    failure.value = 'Enter a domain and destination.';
    return;
  }
  if (form.locations.some((loc) => !loc.path.trim() || !loc.forward_host.trim() || !loc.forward_port)) {
    tab.value = 'Custom locations';
    failure.value = 'Complete each location or remove it.';
    return;
  }
  saving.value = true;
  failure.value = '';
  try {
    await saveProxyHost(props.env, props.id, { ...form, domain_names: names });
    emit('saved');
  } catch (e) {
    failure.value = e instanceof Error ? e.message : 'Could not save proxy host.';
  } finally {
    saving.value = false;
  }
}
</script>
<template>
  <section class="card">
    <div class="toolbar">
      <h2>{{ id === undefined ? 'New proxy host' : 'Edit proxy host' }}</h2>
      <button type="button" :disabled="saving" @click="emit('cancel')">Cancel</button>
    </div>
    <LoadState :loading="loading" :ready="!!data" :error="error" @retry="reload">
      <form v-if="data" @submit.prevent="save">
        <fieldset :disabled="saving">
          <div class="tabs">
            <button
              v-for="name in tabs"
              :key="name"
              type="button"
              :aria-pressed="tab === name"
              @click="tab = name"
            >
              {{ name }}
            </button>
          </div>
          <template v-if="tab === 'Details'">
            <label
              >Domain names<input
                v-model="data.domains"
                placeholder="app.example.org, www.example.org"
                required
            /></label>
            <div class="grid">
              <label
                >Scheme<select v-model="data.form.forward_scheme">
                  <option>http</option>
                  <option>https</option>
                </select></label
              >
              <label>Forward hostname or IP<input v-model.trim="data.form.forward_host" required /></label>
              <label
                >Port<input
                  v-model.number="data.form.forward_port"
                  type="number"
                  min="1"
                  max="65535"
                  required
              /></label>
            </div>
            <label
              >Access list<select v-model="data.form.access_list_id">
                <option :value="0">Public</option>
                <option v-for="list in data.choices.access_lists" :key="list.id" :value="list.id">
                  {{ list.name }}
                </option>
              </select></label
            >
            <label class="check"
              ><input v-model="data.form.caching_enabled" type="checkbox" />Cache assets</label
            >
            <label class="check"
              ><input v-model="data.form.block_exploits" type="checkbox" />Block common exploits</label
            >
            <label class="check"
              ><input v-model="data.form.allow_websocket_upgrade" type="checkbox" />WebSocket support</label
            >
          </template>
          <template v-else-if="tab === 'Custom locations'">
            <p v-if="!data.form.locations.length" class="muted">All paths use the main destination.</p>
            <fieldset v-for="(loc, index) in data.form.locations" :key="index" class="location">
              <legend>Location {{ index + 1 }}</legend>
              <label>Path<input v-model.trim="loc.path" placeholder="/api" required /></label>
              <div class="grid">
                <label
                  >Scheme<select v-model="loc.forward_scheme">
                    <option>http</option>
                    <option>https</option>
                  </select></label
                >
                <label>Forward hostname or IP<input v-model.trim="loc.forward_host" required /></label>
                <label
                  >Port<input v-model.number="loc.forward_port" type="number" min="1" max="65535" required
                /></label>
              </div>
              <label>Forward path<input v-model="loc.forward_path" placeholder="/" /></label>
              <label
                >Access list<select v-model="loc.access_list_id">
                  <option :value="undefined">Inherit from host</option>
                  <option :value="0">Public</option>
                  <option v-for="list in data.choices.access_lists" :key="list.id" :value="list.id">
                    {{ list.name }}
                  </option>
                </select></label
              >
              <label
                >Location configuration<textarea
                  v-model="loc.advanced_config"
                  rows="3"
                  spellcheck="false"
                ></textarea>
              </label>
              <button class="danger" type="button" @click="data.form.locations.splice(index, 1)">
                Remove location
              </button>
            </fieldset>
            <button type="button" @click="data.form.locations.push({ ...target(), path: '' })">
              Add location
            </button>
          </template>
          <template v-else-if="tab === 'SSL'">
            <label
              >Certificate<select v-model="data.form.certificate_id">
                <option :value="0">None</option>
                <option v-for="cert in data.choices.certificates" :key="cert.id" :value="cert.id">
                  {{ cert.nice_name || cert.domain_names?.join(', ') || '#' + cert.id }}
                </option>
              </select></label
            >
            <label class="check"><input v-model="data.form.ssl_forced" type="checkbox" />Force SSL</label>
            <label class="check"
              ><input v-model="data.form.http2_support" type="checkbox" />HTTP/2 support</label
            >
            <label class="check"><input v-model="data.form.hsts_enabled" type="checkbox" />Enable HSTS</label>
            <label class="check"
              ><input v-model="data.form.hsts_subdomains" type="checkbox" />Include subdomains in HSTS</label
            >
            <label class="check"
              ><input v-model="data.form.trust_forwarded_proto" type="checkbox" />Trust
              X-Forwarded-Proto</label
            >
            <p class="muted">Only trust this header behind a proxy that overwrites it.</p>
          </template>
          <template v-else>
            <label
              >Custom nginx configuration<textarea
                v-model="data.form.advanced_config"
                rows="10"
                spellcheck="false"
              />
            </label>
            <p class="muted">
              NPM applies these directives directly. Invalid configuration can take this host offline.
            </p>
          </template>
          <p v-if="failure" class="error" role="alert">{{ failure }}</p>
          <button type="submit" class="primary">{{ saving ? 'Saving…' : 'Save proxy host' }}</button>
        </fieldset>
      </form>
    </LoadState>
  </section>
</template>
<style scoped>
fieldset,
label {
  display: grid;
  min-width: 0;
  gap: 0.45rem;
}
fieldset {
  gap: 1rem;
  margin: 0;
  padding: 0;
  border: 0;
}
.location {
  padding: 1rem;
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.grid {
  display: grid;
  grid-template-columns: 1fr 3fr 1fr;
  gap: 0.75rem;
}
input,
select,
textarea {
  min-width: 0;
}
textarea {
  font-family: monospace;
  resize: vertical;
}
.check,
.tabs {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  flex-wrap: wrap;
}
.tabs button[aria-pressed='true'] {
  color: var(--accent);
  border-color: var(--accent);
}
fieldset > button {
  justify-self: start;
}
@media (max-width: 600px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
