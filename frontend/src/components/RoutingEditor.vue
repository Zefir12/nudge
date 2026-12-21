<script setup lang="ts">
import { ref } from 'vue';
import { listCertificates, saveRule, type RoutingKind, type RoutingRule } from '../api/client';
import { useLoad } from '../composables/useLoad';

const props = defineProps<{ env: string; kind: RoutingKind; row: RoutingRule | null }>();
const emit = defineEmits<{ saved: []; cancel: [] }>();
const draft = ref<RoutingRule>(
  props.row
    ? { ...props.row }
    : {
        id: 0,
        enabled: true,
        certificate_id: 0,
        domain_names: [],
        ssl_forced: false,
        http2_support: false,
        hsts_enabled: false,
        hsts_subdomains: false,
        advanced_config: '',
        forward_scheme: 'https',
        forward_http_code: 301,
        forward_domain_name: '',
        preserve_path: true,
        block_exploits: false,
        incoming_port: 8080,
        forwarding_host: '',
        forwarding_port: 8080,
        tcp_forwarding: true,
        udp_forwarding: false,
      },
);
const domains = ref(props.row?.domain_names?.join(', ') ?? '');
const { data: certs, error: certError, reload } = useLoad(() => props.env, listCertificates);
const busy = ref(false);
const failure = ref('');
async function save() {
  if (busy.value) return;
  const d = draft.value;
  if (props.kind === 'streams' && !d.tcp_forwarding && !d.udp_forwarding) {
    failure.value = 'Select TCP, UDP or both.';
    return;
  }
  busy.value = true;
  failure.value = '';
  try {
    await saveRule(props.env, props.kind, {
      ...d,
      domain_names: domains.value.split(/[,\s]+/).filter(Boolean),
    });
    emit('saved');
  } catch (e) {
    failure.value = e instanceof Error ? e.message : 'Could not save rule.';
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <form @submit.prevent="save">
    <fieldset :disabled="busy">
      <legend>
        {{ row ? 'Edit' : 'New' }}
        {{ kind === 'streams' ? 'stream' : kind === 'dead-hosts' ? '404 host' : 'redirect' }}
      </legend>
      <template v-if="kind === 'streams'">
        <label
          >Incoming port<input
            v-model.number="draft.incoming_port"
            type="number"
            min="1"
            max="65535"
            required
        /></label>
        <label
          >Forward hostname or IP<input v-model.trim="draft.forwarding_host" name="target" required
        /></label>
        <label
          >Forward port<input
            v-model.number="draft.forwarding_port"
            type="number"
            min="1"
            max="65535"
            required
        /></label>
        <div class="checks">
          <label><input v-model="draft.tcp_forwarding" type="checkbox" name="tcp" />TCP</label
          ><label><input v-model="draft.udp_forwarding" type="checkbox" name="udp" />UDP</label>
        </div>
      </template>
      <template v-else>
        <label
          >Domain names<input
            v-model="domains"
            name="domains"
            placeholder="old.example.org, www.example.org"
            required
        /></label>
        <template v-if="kind === 'redirection-hosts'">
          <label
            >Destination scheme<select v-model="draft.forward_scheme">
              <option>https</option>
              <option>http</option>
              <option value="auto">Match incoming scheme</option>
            </select></label
          >
          <label
            >Destination domain or path<input
              v-model.trim="draft.forward_domain_name"
              name="target"
              placeholder="example.org/new"
              required
          /></label>
          <label
            >Redirect code<select v-model="draft.forward_http_code">
              <option v-for="code in [300, 301, 302, 303, 304, 305, 306, 307, 308]" :key="code" :value="code">
                {{ code }}
              </option>
            </select></label
          >
          <div class="checks">
            <label><input v-model="draft.preserve_path" type="checkbox" />Preserve path</label
            ><label><input v-model="draft.block_exploits" type="checkbox" />Block common exploits</label>
          </div>
        </template>
      </template>
      <label
        >Certificate<select v-model="draft.certificate_id">
          <option :value="0">None</option>
          <option
            v-if="draft.certificate_id && !certs?.some((c) => c.id === draft.certificate_id)"
            :value="draft.certificate_id"
          >
            Current certificate #{{ draft.certificate_id }}
          </option>
          <option v-for="cert in certs" :key="cert.id" :value="cert.id">
            {{ cert.nice_name || cert.domain_names?.join(', ') || '#' + cert.id }}
          </option>
        </select></label
      >
      <div v-if="certError" class="error">
        {{ certError }} <button type="button" @click="reload">Retry</button>
      </div>
      <template v-if="kind !== 'streams'">
        <div class="checks">
          <label><input v-model="draft.ssl_forced" type="checkbox" />Force SSL</label>
          <label><input v-model="draft.http2_support" type="checkbox" />HTTP/2</label>
          <label><input v-model="draft.hsts_enabled" type="checkbox" />HSTS</label>
          <label><input v-model="draft.hsts_subdomains" type="checkbox" />Include subdomains</label>
        </div>
        <label
          >Advanced nginx configuration<textarea
            v-model="draft.advanced_config"
            rows="4"
            spellcheck="false"
          />
        </label>
      </template>
      <p v-if="failure" role="alert" class="error">{{ failure }}</p>
      <div class="toolbar">
        <button class="primary" type="submit">Save</button
        ><button type="button" @click="emit('cancel')">Cancel</button>
      </div>
    </fieldset>
  </form>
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
  border: 0;
  padding: 0;
  margin: 0;
  max-width: 42rem;
}
legend {
  font-size: 1.15rem;
  font-weight: 600;
  margin-bottom: 1rem;
}
input,
select,
textarea {
  min-width: 0;
}
.checks,
.checks label {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
  align-items: center;
}
.checks {
  gap: 1rem;
}
</style>
