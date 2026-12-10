<script setup lang="ts">
import { ref } from 'vue';

import EntityIcon from './EntityIcon.vue';

// IconPicker is a page title's icon that can be changed: a click picks a PNG or SVG to
// upload, and a custom icon can be reset to the default. upload and remove call the API;
// changed gets the new hash ('' after a reset). Without editable it only shows the icon.
const props = defineProps<{
  kind: 'stack' | 'deployment';
  src: string;
  editable?: boolean;
  upload: (file: File) => Promise<{ icon: string }>;
  remove: () => Promise<void>;
}>();
const emit = defineEmits<{ changed: [hash: string] }>();

// The server's limit; checked here too so a wrong file fails before it's sent.
const maxSize = 256 * 1024;
const types = ['image/png', 'image/svg+xml'];

const input = ref<HTMLInputElement | null>(null);
const busy = ref(false);
const error = ref('');

async function run(fn: () => Promise<string>) {
  busy.value = true;
  error.value = '';
  try {
    emit('changed', await fn());
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
  }
}

function onFile() {
  const file = input.value?.files?.[0];
  if (input.value) input.value.value = '';
  if (!file) return;
  if (!types.includes(file.type)) {
    error.value = 'The icon must be a PNG or an SVG.';
    return;
  }
  if (file.size > maxSize) {
    error.value = 'The icon is larger than 256 KiB.';
    return;
  }
  void run(async () => (await props.upload(file)).icon);
}

function onReset() {
  void run(async () => {
    await props.remove();
    return '';
  });
}
</script>

<template>
  <span class="icon-picker">
    <template v-if="editable">
      <button
        type="button"
        class="pick"
        :disabled="busy"
        title="Change icon (PNG or SVG, up to 256 KiB)"
        aria-label="Change icon"
        @click="input?.click()"
      >
        <EntityIcon :kind="kind" :src="src" large />
      </button>
      <button
        v-if="src"
        type="button"
        class="reset"
        :disabled="busy"
        title="Use the default icon"
        aria-label="Use the default icon"
        @click="onReset"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
      </button>
      <input ref="input" type="file" accept="image/png,image/svg+xml" hidden @change="onFile" />
    </template>
    <EntityIcon v-else :kind="kind" :src="src" large />
    <span v-if="error" class="error" role="alert">{{ error }}</span>
  </span>
</template>

<style scoped>
.icon-picker {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 0.75rem;
}

.pick {
  display: grid;
  padding: 0;
  background: transparent;
  border: 1px dashed transparent;
  border-radius: var(--radius-lg);
}

.pick:hover:not(:disabled),
.pick:focus-visible {
  border-color: var(--accent-border);
}

.reset {
  position: absolute;
  top: -0.4rem;
  left: 2.55rem;
  display: none;
  place-items: center;
  width: 1.1rem;
  height: 1.1rem;
  padding: 0;
  color: var(--text);
  background: var(--surface-solid);
  border: 1px solid var(--border-strong);
  border-radius: 50%;
}

.icon-picker:hover .reset,
.reset:focus-visible {
  display: grid;
}

.reset svg {
  width: 0.65rem;
  height: 0.65rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 2.4;
  stroke-linecap: round;
}

.error {
  font-size: 0.875rem;
}
</style>
