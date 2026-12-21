<script setup lang="ts">
import { ref, watch } from 'vue';
import { deleteCertificate, listCertificates, renewCertificate, type NpmCertificate } from '../api/client';
import CertificateForm from '../components/CertificateForm.vue';
import LoadState from '../components/LoadState.vue';
import { useParams } from '../composables/params';
import { useLoad } from '../composables/useLoad';
import { formatDate } from '../format';

const { env } = useParams();
const { data, error, loading, reload } = useLoad(env, listCertificates);
const creating = ref(false);
const action = ref('');
const failure = ref('');
watch(env, () => {
  creating.value = false;
  action.value = '';
  failure.value = '';
});
function expiry(cert: NpmCertificate) {
  if (!cert.expires_on) return 'Unknown';
  const left = Date.parse(cert.expires_on) - Date.now();
  if (left <= 0) return 'Expired';
  if (left <= 14 * 86400000) return 'Expiring';
  return 'Valid';
}
async function saved() {
  creating.value = false;
  failure.value = '';
  await reload();
}
async function change(cert: NpmCertificate, kind: 'Renew' | 'Delete') {
  if (
    action.value ||
    !window.confirm(kind + ' certificate “' + (cert.nice_name || '#' + cert.id) + '” in NPM?')
  )
    return;
  const current = env.value;
  action.value = kind === 'Renew' ? 'Renewing certificate…' : 'Deleting certificate…';
  failure.value = '';
  try {
    await (kind === 'Renew' ? renewCertificate : deleteCertificate)(current, cert.id);
    if (current === env.value) await reload();
  } catch (e) {
    if (current === env.value) failure.value = e instanceof Error ? e.message : 'Certificate action failed.';
  } finally {
    if (current === env.value) action.value = '';
  }
}
</script>
<template>
  <h1>Certificates</h1>
  <CertificateForm v-if="creating" :key="env" :env="env" @cancel="creating = false" @saved="saved" />
  <section v-else class="card">
    <div class="toolbar">
      <button class="primary" :disabled="!!action || !data" @click="creating = true">New certificate</button>
      <button :disabled="loading || !!action" @click="reload">Refresh</button>
    </div>
    <p class="muted">
      Enable certificate events in Webhooks for daily alerts from 14 days before expiry and failed renewals
      requested through nudge.
    </p>
    <p v-if="action" role="status">{{ action }}</p>
    <p v-if="failure" class="error" role="alert">{{ failure }}</p>
    <LoadState
      :loading="loading"
      :ready="data !== null"
      :error="error"
      :empty="!data?.length"
      empty-text="No certificates in NPM yet."
      @retry="reload"
    >
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Certificate</th>
              <th>Provider</th>
              <th>Expires</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="cert in data" :key="cert.id">
              <td class="break">
                <strong>{{ cert.nice_name || '#' + cert.id }}</strong>
                <div class="muted">{{ cert.domain_names?.join(', ') }}</div>
              </td>
              <td>{{ cert.provider === 'letsencrypt' ? 'Let’s Encrypt' : 'Custom' }}</td>
              <td>
                {{ formatDate(cert.expires_on) }}
                <span
                  :class="expiry(cert) === 'Expired' ? 'bad' : expiry(cert) === 'Expiring' ? 'warn' : 'muted'"
                  >{{ expiry(cert) }}</span
                >
              </td>
              <td>
                <div class="actions">
                  <button
                    v-if="cert.provider === 'letsencrypt'"
                    :disabled="!!action"
                    @click="change(cert, 'Renew')"
                  >
                    Renew
                  </button>
                  <button class="danger" :disabled="!!action" @click="change(cert, 'Delete')">Delete</button>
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
  gap: 0.5rem;
}
</style>
