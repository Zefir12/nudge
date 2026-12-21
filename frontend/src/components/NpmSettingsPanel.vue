<script setup lang="ts">
import { computed, ref } from 'vue';
import { connectNpm, getNpmSettings, type NpmSettings } from '../api/client';

const props = defineProps<{ env: number }>();
const saved = ref<NpmSettings>();
const url = ref('');
const identity = ref('');
const password = ref('');
const busy = ref(false);
const error = ref('');
const status = ref('');
const reuse = computed(
  () => !!saved.value?.url && url.value === saved.value.url && identity.value === saved.value.identity,
);

async function open(event: Event) {
  if (!(event.target as HTMLDetailsElement).open) {
    password.value = '';
    status.value = '';
    return;
  }
  if (busy.value || saved.value) return;
  busy.value = true;
  error.value = '';
  try {
    saved.value = await getNpmSettings(props.env);
    url.value = saved.value.url;
    identity.value = saved.value.identity;
  } catch {
    error.value = 'Could not load NPM settings. Close and reopen to retry.';
  } finally {
    busy.value = false;
  }
}

async function submit(event: SubmitEvent) {
  if (busy.value) return;
  const save = event.submitter?.getAttribute('value') === 'save';
  busy.value = true;
  status.value = '';
  error.value = '';
  try {
    const settings = await connectNpm(
      props.env,
      { url: url.value, identity: identity.value, password: password.value || undefined },
      save,
    );
    if (save) {
      saved.value = settings;
      url.value = settings.url;
      identity.value = settings.identity;
      password.value = '';
    }
    status.value = save ? 'Connected and saved.' : 'Connection successful. No changes saved.';
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Connection failed.';
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <details @toggle="open">
    <summary>Nginx Proxy Manager</summary>
    <p class="muted">Use the management URL reachable from the nudge server. Prefer HTTPS.</p>
    <form
      v-if="saved"
      @submit.prevent="submit"
      @input="
        status = '';
        error = '';
      "
    >
      <fieldset :disabled="busy">
        <label
          >Management URL<input v-model.trim="url" type="url" placeholder="https://npm.example.com" required
        /></label>
        <p v-if="url.toLowerCase().startsWith('http:')" class="muted">
          HTTP sends your password without transport encryption.
        </p>
        <label
          >Service account email<input v-model.trim="identity" type="email" autocomplete="off" required
        /></label>
        <label
          >Password<input
            v-model="password"
            type="password"
            autocomplete="new-password"
            :required="!reuse"
            :placeholder="reuse ? 'Leave blank to use saved password' : ''"
        /></label>
        <div class="actions">
          <button type="submit" value="test">Test connection</button>
          <button type="submit" value="save" class="primary">Test and save</button>
        </div>
      </fieldset>
    </form>
    <p v-if="busy || status" role="status">{{ busy ? 'Connecting…' : status }}</p>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
  </details>
</template>

<style scoped>
summary {
  cursor: pointer;
  font-weight: 600;
}
fieldset,
label {
  display: grid;
  gap: 0.5rem;
  min-width: 0;
}
fieldset {
  padding: 0;
  border: 0;
  margin: 0;
  gap: 1rem;
}
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem;
}
</style>
