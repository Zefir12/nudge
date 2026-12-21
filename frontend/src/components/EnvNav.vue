<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { RouterLink, useRoute } from 'vue-router';

import { environments } from '../environments';
import { currentUser } from '../session';
import ConnPlug from './ConnPlug.vue';

// EnvNav is the top bar's row of the open environment's pages (or the one used last):
// its name, then one icon per page with its label. When the labels don't fit, only the
// open page's keeps its label.
const props = defineProps<{ env: string }>();

const route = useRoute();

// Icons are 24×24 stroke paths. users: pages open to users without the admin role.
const sections = [
  { name: 'env', label: 'Overview', users: true, icon: 'M12 14l4-4M3.3 19a10 10 0 1 1 17.4 0' },
  { name: 'stacks', label: 'Stacks', icon: 'M12 2L2 7l10 5 10-5zM2 17l10 5 10-5M2 12l10 5 10-5' },
  { name: 'proxy-hosts', label: 'Proxy hosts', icon: 'M3 5h10v6H3zM11 13h10v6H11zM16 5h5v5M3 14v5h5' },
  { name: 'routing', label: 'Routing', icon: 'M3 5h6v5H3zM15 14h6v5h-6zM9 7h9v4M15 17H6v-4' },
  {
    name: 'certificates',
    label: 'Certificates',
    icon: 'M6 10a6 6 0 1 1 12 0 6 6 0 0 1-12 0M8 15v7l4-3 4 3v-7',
  },
  {
    name: 'containers',
    label: 'Containers',
    users: true,
    icon: 'M21 16V8l-9-5-9 5v8l9 5 9-5zM3.3 7L12 12l8.7-5M12 22V12',
  },
  { name: 'images', label: 'Images', icon: 'M3 3h18v18H3zM3 9h18M9 21V9' },
  {
    name: 'volumes',
    label: 'Volumes',
    users: true,
    icon: 'M22 12H2M5.5 5h13L22 12v6a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-6zM6 16h.01M10 16h.01',
  },
  {
    name: 'networks',
    label: 'Networks',
    users: true,
    icon: 'M18 8a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM6 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM18 22a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM8.6 13.5l6.8 4M15.4 6.5l-6.8 4',
  },
  { name: 'events', label: 'Events', users: true, icon: 'M22 12h-4l-3 9L9 3l-3 9H2' },
];
const visibleSections = computed(() => sections.filter((s) => currentUser.value?.admin || s.users));

const envInfo = computed(() => environments.value?.find((e) => String(e.id) === props.env));

// expanded shows every label. needed is the width of the row's content with them (row is
// max-content, so it doesn't stretch with the nav), measured when what's in it changes;
// the row collapses while the nav has less room than that. A nav with no width yet (not
// laid out) measures nothing.
const nav = ref<HTMLElement | null>(null);
const row = ref<HTMLElement | null>(null);
const expanded = ref(true);
let needed = 0;
const fit = () => {
  if (nav.value && nav.value.clientWidth > 0) expanded.value = nav.value.clientWidth >= needed;
};
async function measure() {
  expanded.value = true;
  await nextTick();
  if (!nav.value?.clientWidth) return;
  needed = row.value?.scrollWidth ?? 0;
  fit();
}
let observer: ResizeObserver | null = null;
onMounted(() => {
  void measure();
  if (typeof ResizeObserver !== 'undefined' && nav.value) {
    observer = new ResizeObserver(fit);
    observer.observe(nav.value);
  }
});
onBeforeUnmount(() => observer?.disconnect());
watch(() => [envInfo.value?.name, visibleSections.value.length], measure);

// A page is active on its list and on its detail and form pages (stack, stack-new); the
// tenant form's pages are the containers'. Nothing is active outside an environment.
function active(name: string) {
  const here = String(route.name ?? '');
  if (!route.params.env) return false;
  if (name === 'env') return here === 'env';
  return here.startsWith(name.slice(0, -1)) || (name === 'containers' && here.startsWith('tenant-'));
}
</script>

<template>
  <nav ref="nav" class="env-nav" :class="{ expanded }" :aria-label="`Environment ${envInfo?.name ?? env}`">
    <span ref="row" class="row">
      <span class="env-name" :title="envInfo?.online ? 'Online' : 'Offline'">
        <ConnPlug :online="!!envInfo?.online" />
        {{ envInfo?.name ?? env }}
      </span>
      <RouterLink
        v-for="s in visibleSections"
        :key="s.name"
        :to="{ name: s.name, params: { env } }"
        :class="{ active: active(s.name) }"
        :title="s.label"
        :aria-label="s.label"
        :aria-current="active(s.name) ? 'page' : undefined"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="s.icon" /></svg>
        <span v-if="expanded || active(s.name)" class="label">{{ s.label }}</span>
      </RouterLink>
    </span>
  </nav>
</template>

<style scoped>
.env-nav {
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}

.row {
  display: flex;
  align-items: center;
  gap: 2px;
  width: max-content;
}

.env-name {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  margin-right: 0.6rem;
  padding-right: 0.85rem;
  font-size: 11px;
  font-weight: 600;
  color: var(--muted);
  text-transform: uppercase;
  letter-spacing: 0.14em;
  white-space: nowrap;
  border-right: 1px solid var(--border);
}

.env-name .plug {
  width: 16px;
  height: 16px;
}

a {
  display: flex;
  flex: none;
  align-items: center;
  gap: 0.45rem;
  height: 32px;
  padding: 0 0.55rem;
  font-size: 13px;
  font-weight: 500;
  color: var(--text-soft);
  text-decoration: none;
  border-radius: var(--radius);
  transition:
    background 0.12s ease,
    color 0.12s ease;
}

a:hover {
  transition-duration: var(--hover-in);
  color: var(--text);
  background: var(--surface-hover);
}

a:hover svg {
  color: var(--accent-strong);
  transform: scale(1.08);
  transition-duration: var(--hover-in);
}

a.active {
  color: var(--accent-strong);
  background: var(--accent-soft);
}

svg {
  width: 17px;
  height: 17px;
  flex-shrink: 0;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
  transition:
    color 0.12s ease,
    transform 0.12s ease;
}
</style>
