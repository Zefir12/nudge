<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  ApiError,
  exposeService,
  listDnsProviders,
  proxyChoices,
  type ExposureInput,
  type StackService,
} from '../api/client';
import { useLoad } from '../composables/useLoad';
import LoadState from './LoadState.vue';

const props = defineProps<{ env: string; stack: string; services: StackService[] }>();
const emit = defineEmits<{ cancel: []; saved: [id: number] }>();
const { data: choices, error, loading, reload } = useLoad(() => props.env, proxyChoices);
const service = ref(props.services[0]?.name ?? '');
const container = computed(() => {
  const list = props.services.find((s) => s.name === service.value)?.containers;
  return list?.find((c) => c.state === 'running') ?? list?.[0];
});
const mode = ref<'network' | 'published'>('network');
const host = ref('');
const port = ref(80);
const scheme = ref('http');
const domain = ref('');
const access = ref(0);
const tls = ref<'http' | 'dns' | 'existing'>('http');
const cert = ref(0);
const provider = ref('');
const credentials = ref('');
const propagation = ref<number | ''>('');
const force = ref(true);
const websocket = ref(true);
const busy = ref(false);
const failure = ref('');
const recovery = ref(0);
const blocked = ref(false);
const providers = useLoad(() => (tls.value === 'dns' ? props.env : ''), listDnsProviders);
const fields = computed(() => providers.data.value?.find((p) => p.id === provider.value)?.fields ?? []);
watch([tls, provider], () => {
  credentials.value = '';
  propagation.value = '';
});
watch(
  [service, mode],
  () => {
    const ctr = container.value;
    const ports = ctr?.ports?.filter((p) => p.protocol === 'tcp') ?? [];
    if (mode.value === 'network') {
      host.value = ctr?.name || service.value;
      port.value = ports[0]?.private_port || 80;
    } else {
      const published = ports.find((p) => p.public_port > 0);
      const ip = published?.host_ip;
      host.value = ip && !['0.0.0.0', '::', '127.0.0.1', '::1'].includes(ip) ? ip : '';
      port.value = published?.public_port || 80;
    }
  },
  { immediate: true },
);
async function submit() {
  if (busy.value || blocked.value) return;
  failure.value = '';
  if (!container.value) {
    failure.value = 'Select a service with a container.';
    return;
  }
  if (tls.value === 'existing' && !cert.value) {
    failure.value = 'Select a certificate.';
    return;
  }
  const input: ExposureInput = {
    service: service.value,
    domain: domain.value,
    forward_scheme: scheme.value,
    forward_host: host.value,
    forward_port: port.value,
    access_list_id: access.value,
    certificate_id: tls.value === 'existing' ? cert.value : 0,
    ssl_forced: force.value,
    allow_websocket_upgrade: websocket.value,
  };
  if (tls.value === 'dns') {
    if (!provider.value || !credentials.value.trim()) {
      failure.value = 'Choose a provider and enter credentials.';
      return;
    }
    input.dns_provider = provider.value;
    input.dns_provider_credentials = credentials.value;
    if (propagation.value !== '') input.propagation_seconds = propagation.value;
  }
  busy.value = true;
  try {
    const result = await exposeService(props.env, props.stack, input);
    emit('saved', result.host_id);
  } catch (e) {
    failure.value = e instanceof Error ? e.message : 'Exposure failed. Check NPM before retrying.';
    if (e instanceof ApiError && e.fields.certificate_id) {
      recovery.value = Number(e.fields.certificate_id);
      blocked.value = !!e.fields.host_id;
      tls.value = 'existing';
      cert.value = recovery.value;
    }
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <LoadState :loading="loading" :ready="!!choices" :error="error" @retry="reload">
    <form v-if="choices" @submit.prevent="submit">
      <fieldset :disabled="busy || blocked">
        <legend>Expose a stack service through NPM</legend>
        <label
          >Service<select name="service" v-model="service">
            <option v-for="s in services" :key="s.name" :value="s.name">{{ s.name }}</option>
          </select></label
        >
        <label
          >Domain<input name="domain" v-model.trim="domain" placeholder="app.example.org" required
        /></label>
        <label
          >Connection<select name="mode" v-model="mode">
            <option value="network">Shared Docker network</option>
            <option value="published">Published host port</option>
          </select></label
        >
        <p class="muted">
          {{
            mode === 'network'
              ? 'Use a container name or network alias that NPM can resolve.'
              : 'Enter the Docker host address reachable from NPM and its published TCP port.'
          }}
        </p>
        <div class="target">
          <label
            >Scheme<select v-model="scheme">
              <option>http</option>
              <option>https</option>
            </select></label
          >
          <label>Forward host<input name="host" v-model.trim="host" required /></label>
          <label
            >Port<input type="number" v-model.number="port" name="port" min="1" max="65535" required
          /></label>
        </div>
        <label
          >Access list<select name="access" v-model="access">
            <option :value="0">Public</option>
            <option v-for="a in choices.access_lists" :key="a.id" :value="a.id">{{ a.name }}</option>
          </select></label
        >
        <label
          >Certificate<select name="tls" v-model="tls">
            <option value="http">New Let’s Encrypt · HTTP</option>
            <option value="dns">New Let’s Encrypt · DNS</option>
            <option value="existing">Use existing certificate</option>
          </select></label
        >
        <p v-if="tls === 'http'" class="muted">
          Point the domain to NPM and make port 80 reachable before issuing.
        </p>
        <template v-if="tls === 'dns'">
          <p v-if="providers.error.value" role="alert" class="error">
            {{ providers.error.value }} <button type="button" @click="providers.reload">Retry</button>
          </p>
          <label
            >DNS provider<select v-model="provider" required>
              <option disabled value="">Select provider</option>
              <option v-for="p in providers.data.value" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select></label
          >
          <label
            >Provider credentials<textarea
              v-model="credentials"
              :placeholder="fields.map((k) => k + ' = …').join('\n')"
              autocomplete="off"
              spellcheck="false"
              required
            />
          </label>
          <label
            >Propagation seconds (optional)<input v-model.number="propagation" type="number" min="0"
          /></label>
        </template>
        <label v-if="tls === 'existing'"
          >Existing certificate<select v-model="cert" name="certificate">
            <option :value="0" disabled>Select certificate</option>
            <option v-if="recovery && !choices.certificates.some((c) => c.id === recovery)" :value="recovery">
              Certificate #{{ recovery }}
            </option>
            <option v-for="c in choices.certificates" :key="c.id" :value="c.id">
              {{ c.nice_name || '#' + c.id }} · {{ c.domain_names?.join(', ') }}
            </option>
          </select></label
        >
        <div class="checks">
          <label><input type="checkbox" v-model="force" />Force SSL</label
          ><label><input type="checkbox" v-model="websocket" />WebSockets</label>
        </div>
        <p class="muted">
          This creates a live NPM route.
          {{ access === 0 ? 'Anyone who can reach NPM can access this service.' : '' }} Removing the stack
          will leave the route in NPM.
        </p>
      </fieldset>
      <p v-if="failure" class="error" role="alert">{{ failure }}</p>
      <div class="toolbar">
        <button type="submit" class="primary" :disabled="busy || blocked">
          {{ busy ? 'Creating…' : 'Create proxy host' }}
        </button>
        <button type="button" :disabled="busy" @click="emit('cancel')">Cancel</button>
      </div>
    </form>
  </LoadState>
</template>
<style scoped>
fieldset,
label {
  display: grid;
  min-width: 0;
  gap: 0.45rem;
}
fieldset {
  gap: 0.85rem;
  margin: 1rem 0;
  padding: 0;
  border: 0;
  max-width: 45rem;
}
legend {
  font-size: 1.1rem;
  font-weight: 600;
  margin-bottom: 1rem;
}
input,
select,
textarea {
  min-width: 0;
}
.target {
  display: grid;
  grid-template-columns: 1fr 3fr 1fr;
  gap: 0.6rem;
}
.checks,
.checks label {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  flex-wrap: wrap;
}
p {
  margin: 0;
}
@media (max-width: 600px) {
  .target {
    grid-template-columns: 1fr;
  }
}
</style>
