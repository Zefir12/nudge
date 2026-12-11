<script setup lang="ts">
import { ref, watch } from 'vue';

// EntityIcon is a stack's or deployment's icon: the one set on it (src), or the default
// for its kind when none is set or it can't be loaded. large is for a page's title.
const props = defineProps<{ kind: 'stack' | 'deployment'; src?: string; large?: boolean }>();

// Default icons: 24×24 stroke paths (layers for a stack, a rocket for a deployment).
const defaults = {
  stack: 'M12 2L2 7l10 5 10-5-10-5zM2 17l10 5 10-5M2 12l10 5 10-5',
  deployment:
    'M4.5 16.5c-1.5 1.26-2 5-2 5s3.74-.5 5-2c.71-.84.7-2.13-.09-2.91a2.18 2.18 0 0 0-2.91-.09zM12 15l-3-3a22 22 0 0 1 2-3.95A12.88 12.88 0 0 1 22 2c0 2.72-.78 7.5-6 11a22.35 22.35 0 0 1-4 2zM9 12H4s.55-3.03 2-4c1.62-1.08 5 0 5 0M12 15v5s3.03-.55 4-2c1.08-1.62 0-5 0-5',
};

const failed = ref(false);
watch(
  () => props.src,
  () => (failed.value = false),
);
</script>

<template>
  <span class="entity-icon" :class="{ large, custom: src && !failed }" aria-hidden="true">
    <img v-if="src && !failed" :src="src" alt="" @error="failed = true" />
    <svg v-else viewBox="0 0 24 24"><path :d="defaults[kind]" /></svg>
  </span>
</template>

<style scoped>
.entity-icon {
  display: inline-grid;
  flex: none;
  place-items: center;
  width: 1.75rem;
  height: 1.75rem;
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  border-radius: var(--radius-lg);
  vertical-align: middle;
}

.entity-icon.custom {
  background: transparent;
  border-color: transparent;
}

.entity-icon.large {
  width: 3rem;
  height: 3rem;
}

img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}

svg {
  width: 60%;
  height: 60%;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
}
</style>
