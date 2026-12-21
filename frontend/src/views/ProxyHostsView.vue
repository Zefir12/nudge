<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { changeProxyHost, listProxyHosts, type ProxyHost } from '../api/client';
import LoadState from '../components/LoadState.vue';
import ProxyHostEditor from '../components/ProxyHostEditor.vue';
import { useParams } from '../composables/params';
import { useLoad } from '../composables/useLoad';

const { env } = useParams();
const { data, error, loading, reload } = useLoad(env, listProxyHosts);
const editing = ref<number | 'new'>();
const query = ref('');
const failure = ref('');
const busy = ref(false);
const shown = computed(() =>
  (data.value ?? []).filter((h) =>
    [...h.domain_names, h.forward_host].some((s) =>
      s.toLowerCase().includes(query.value.trim().toLowerCase()),
    ),
  ),
);
watch(env, () => {
  editing.value = undefined;
  query.value = '';
  failure.value = '';
  busy.value = false;
});
function edit(id: number | 'new') {
  failure.value = '';
  editing.value = id;
}
async function saved() {
  editing.value = undefined;
  query.value = '';
  await reload();
}
async function change(host: ProxyHost, action: 'enable' | 'disable' | 'delete') {
  const current = env.value;
  if (
    action === 'delete' &&
    !window.confirm('Delete the proxy host for ' + host.domain_names.join(', ') + ' from NPM?')
  )
    return;
  busy.value = true;
  failure.value = '';
  try {
    await changeProxyHost(current, host.id, action);
    if (current === env.value) await reload();
  } catch (e) {
    if (current === env.value)
      failure.value = e instanceof Error ? e.message : 'Could not update proxy host.';
  } finally {
    if (current === env.value) busy.value = false;
  }
}
</script>
<template>
  <h1>Proxy hosts</h1>
  <ProxyHostEditor
    v-if="editing !== undefined"
    :key="env"
    :env="env"
    :id="editing === 'new' ? undefined : editing"
    @cancel="editing = undefined"
    @saved="saved"
  />
  <section v-else class="card">
    <div class="toolbar">
      <button class="primary" :disabled="busy || !data" @click="edit('new')">New proxy host</button>
      <input
        v-model="query"
        class="search"
        type="search"
        aria-label="Search proxy hosts"
        placeholder="Search domain or target"
      />
      <button :disabled="busy || loading" @click="reload">Refresh</button>
    </div>
    <p v-if="failure" role="alert" class="error">{{ failure }}</p>
    <LoadState
      :loading="loading"
      :ready="data !== null"
      :error="error"
      :empty="!shown.length"
      :empty-text="data?.length ? 'No matching proxy hosts.' : 'No proxy hosts in NPM yet.'"
      @retry="reload"
    >
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Domains</th>
              <th>Destination</th>
              <th>SSL</th>
              <th>Status</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="host in shown" :key="host.id">
              <td class="break">
                <div v-for="domain in host.domain_names" :key="domain">{{ domain }}</div>
              </td>
              <td>{{ host.forward_scheme }}://{{ host.forward_host }}:{{ host.forward_port }}</td>
              <td>{{ host.certificate_id ? (host.ssl_forced ? 'Forced' : 'Enabled') : 'Off' }}</td>
              <td>
                <span :class="!host.enabled ? 'muted' : host.meta.nginx_online === false ? 'bad' : 'good'">{{
                  !host.enabled ? 'Disabled' : host.meta.nginx_online === false ? 'Offline' : 'Enabled'
                }}</span>
              </td>
              <td>
                <div class="actions">
                  <button :disabled="busy" @click="edit(host.id)">Edit</button>
                  <button :disabled="busy" @click="change(host, host.enabled ? 'disable' : 'enable')">
                    {{ host.enabled ? 'Disable' : 'Enable' }}
                  </button>
                  <button :disabled="busy" class="danger" @click="change(host, 'delete')">Delete</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </LoadState>
  </section>
</template>
<style scoped>
.actions {
  display: flex;
  gap: 0.45rem;
}
</style>
