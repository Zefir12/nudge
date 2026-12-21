<script setup lang="ts">
import { ref, watch } from 'vue';
import { deleteRule, listRules, type RoutingKind, type RoutingRule } from '../api/client';
import LoadState from '../components/LoadState.vue';
import RoutingEditor from '../components/RoutingEditor.vue';
import { useParams } from '../composables/params';
import { useLoad } from '../composables/useLoad';

const { env } = useParams();
const kinds = { 'redirection-hosts': 'Redirects', streams: 'Streams', 'dead-hosts': '404 hosts' } as const;
const kind = ref<RoutingKind>('redirection-hosts');
const editing = ref<RoutingRule | null>();
const pending = ref(false);
const failure = ref('');
const { data, error, loading, reload } = useLoad(
  () => [env.value, kind.value] as const,
  ([id, k]) => listRules(id, k),
);
watch([env, kind], () => {
  editing.value = undefined;
  pending.value = false;
  failure.value = '';
});
function source(row: RoutingRule) {
  return kind.value === 'streams' ? String(row.incoming_port) : row.domain_names?.join(', ');
}
async function remove(row: RoutingRule) {
  if (!window.confirm('Delete ' + source(row) + ' from NPM?')) return;
  const current = env.value;
  failure.value = '';
  pending.value = true;
  try {
    await deleteRule(current, kind.value, row.id);
    if (current === env.value) await reload();
  } catch (e) {
    if (current === env.value) failure.value = e instanceof Error ? e.message : 'Could not delete rule.';
  } finally {
    if (current === env.value) pending.value = false;
  }
}
function done() {
  editing.value = undefined;
  failure.value = '';
  void reload();
}
</script>
<template>
  <h1>Routing</h1>
  <section class="card">
    <div class="toolbar">
      <button
        v-for="(label, k) in kinds"
        :key="k"
        :disabled="pending || editing !== undefined"
        :aria-pressed="kind === k"
        :class="{ primary: kind === k }"
        @click="kind = k"
      >
        {{ label }}
      </button>
    </div>
    <RoutingEditor
      v-if="editing !== undefined"
      :key="env"
      :env="env"
      :kind="kind"
      :row="editing"
      @cancel="editing = undefined"
      @saved="done"
    />
    <template v-else>
      <p class="muted">
        {{
          kind === 'streams'
            ? 'NPM forwards TCP and UDP traffic by port. Publish the incoming port on the NPM host.'
            : kind === 'dead-hosts'
              ? 'These domains return HTTP 404 from NPM.'
              : 'Send visitors to a different domain or URL.'
        }}
      </p>
      <div class="toolbar">
        <button :disabled="pending || !data" @click="editing = null">
          New {{ kind === 'streams' ? 'stream' : kind === 'dead-hosts' ? '404 host' : 'redirect' }}
        </button>
        <button :disabled="pending || loading" @click="reload">Refresh</button>
      </div>
      <p v-if="failure" class="error" role="alert">{{ failure }}</p>
      <LoadState
        :ready="data !== null"
        :loading="loading"
        :error="error"
        :empty="!data?.length"
        empty-text="No rules in NPM yet."
        @retry="reload"
      >
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th>{{ kind === 'streams' ? 'Port' : 'Domains' }}</th>
                <th>Destination</th>
                <th>Status</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in data" :key="row.id">
                <td class="break">{{ source(row) }}</td>
                <td v-if="kind === 'streams'">
                  {{ row.forwarding_host }}:{{ row.forwarding_port }} {{ row.tcp_forwarding ? 'TCP' : '' }}
                  {{ row.udp_forwarding ? 'UDP' : '' }}
                </td>
                <td v-else-if="kind === 'redirection-hosts'">
                  {{ row.forward_http_code }} ·
                  {{ row.forward_scheme === 'auto' ? '' : row.forward_scheme + '://'
                  }}{{ row.forward_domain_name }}
                </td>
                <td v-else>404 Not Found</td>
                <td>{{ row.enabled ? 'Enabled' : 'Disabled' }}</td>
                <td>
                  <div class="actions">
                    <button :disabled="pending" @click="editing = row">Edit</button
                    ><button class="danger" :disabled="pending" @click="remove(row)">Delete</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div></LoadState
      >
    </template>
  </section>
</template>
<style scoped>
.actions {
  display: flex;
  gap: 0.45rem;
}
</style>
