<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { createCertificate, listDnsProviders, type CertificateRequest } from '../api/client';
import { useLoad } from '../composables/useLoad';

const props = defineProps<{ env: string }>();
const emit = defineEmits<{ saved: []; cancel: [] }>();
const method = ref<'http' | 'dns' | 'other'>('http');
const domains = ref('');
const name = ref('');
const provider = ref('');
const credentials = ref('');
const propagation = ref<number | ''>('');
const saving = ref(false);
const error = ref('');
const providers = useLoad(() => (method.value === 'dns' ? props.env : ''), listDnsProviders);
const fields = computed(() => providers.data.value?.find((p) => p.id === provider.value)?.fields ?? []);
watch([method, provider], () => {
  credentials.value = '';
  error.value = '';
  propagation.value = '';
});
async function pem(form: HTMLFormElement, key: string, optional = false) {
  const file = (form.elements.namedItem(key) as HTMLInputElement).files?.[0];
  if (!file) {
    if (optional) return undefined;
    throw new Error('Choose a certificate and private key.');
  }
  if (file.size > 60 * 1024) throw new Error('Choose a smaller PEM file. The request limit is 64 KiB.');
  return file.text();
}
async function submit(event: Event) {
  if (saving.value) return;
  saving.value = true;
  error.value = '';
  const form = event.currentTarget as HTMLFormElement;
  try {
    let input: CertificateRequest;
    if (method.value === 'other') {
      const [leaf, key, chain] = await Promise.all([
        pem(form, 'certificate'),
        pem(form, 'certificate_key'),
        pem(form, 'intermediate_certificate', true),
      ]);
      if (!leaf || !key) throw new Error('Certificate and key cannot be empty.');
      input = {
        provider: 'other',
        nice_name: name.value,
        certificate: leaf,
        certificate_key: key,
        intermediate_certificate: chain,
      };
    } else {
      const names = domains.value.split(/[,\s]+/).filter(Boolean);
      if (!names.length) throw new Error('Enter at least one domain.');
      if (method.value === 'http' && names.some((d) => d.includes('*')))
        throw new Error('Use a DNS challenge for wildcard domains.');
      input = { provider: 'letsencrypt', domain_names: names };
      if (method.value === 'dns') {
        if (!provider.value || !credentials.value.trim())
          throw new Error('Select a provider and enter its credentials.');
        input.dns_provider = provider.value;
        input.dns_provider_credentials = credentials.value;
        if (propagation.value !== '') input.propagation_seconds = propagation.value;
      }
    }
    if (new Blob([JSON.stringify(input)]).size > 65536) throw new Error('Request exceeds the 64 KiB limit.');
    await createCertificate(props.env, input);
    emit('saved');
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Certificate request failed.';
  } finally {
    saving.value = false;
  }
}
</script>
<template>
  <form class="card" @submit.prevent="submit">
    <fieldset :disabled="saving">
      <legend>New certificate</legend>
      <label
        >Method<select v-model="method" name="method">
          <option value="http">Let’s Encrypt · HTTP challenge</option>
          <option value="dns">Let’s Encrypt · DNS challenge</option>
          <option value="other">Custom PEM upload</option>
        </select></label
      >
      <template v-if="method === 'other'">
        <label>Certificate name<input v-model.trim="name" name="nice_name" required /></label>
        <label>Certificate (PEM)<input type="file" name="certificate" required /></label>
        <label>Unencrypted private key (PEM)<input type="file" name="certificate_key" required /></label>
        <label>Intermediate chain (optional)<input type="file" name="intermediate_certificate" /></label>
      </template>
      <template v-else>
        <label
          >Domain names<input
            v-model="domains"
            name="domains"
            required
            placeholder="example.org, www.example.org"
        /></label>
        <p v-if="method === 'http'" class="muted">
          Each domain must reach NPM on port 80. Wildcards require DNS.
        </p>
        <template v-else>
          <p v-if="providers.error.value" class="error" role="alert">
            {{ providers.error.value }} <button type="button" @click="providers.reload">Retry</button>
          </p>
          <label
            >DNS provider<select v-model="provider" name="dns_provider" required>
              <option value="" disabled>
                {{ providers.loading.value ? 'Loading…' : 'Select a provider' }}
              </option>
              <option v-for="p in providers.data.value" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select></label
          >
          <label
            >Provider credentials<textarea
              v-model="credentials"
              name="credentials"
              rows="4"
              autocomplete="off"
              spellcheck="false"
              :placeholder="fields.map((k) => k + ' = …').join('\n')"
              required
            />
          </label>
          <p v-if="provider === 'cloudflare'" class="muted">
            Enter dns_cloudflare_api_token = followed by your scoped Cloudflare API token.
          </p>
          <label
            >Propagation delay in seconds (optional)<input
              v-model.number="propagation"
              name="propagation"
              type="number"
              min="0"
              step="1"
          /></label>
        </template>
      </template>
      <p class="muted">
        NPM stores the certificate and any credentials used for renewal. Use HTTPS between nudge and NPM.
      </p>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <div class="toolbar">
        <button type="submit" class="primary">
          {{ saving ? 'Submitting…' : method === 'other' ? 'Upload certificate' : 'Request certificate' }}
        </button>
        <button type="button" @click="emit('cancel')">Cancel</button>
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
  margin: 0;
  padding: 0;
  border: 0;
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
textarea {
  font-family: monospace;
  resize: vertical;
}
p {
  margin: 0;
}
</style>
