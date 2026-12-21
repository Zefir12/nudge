<script setup lang="ts">
import { computed, ref } from 'vue';
import { listExposures, type StackService } from '../api/client';
import { useLoad } from '../composables/useLoad';
import { formatDate } from '../format';
import FoldCard from './FoldCard.vue';
import ExposureForm from './ExposureForm.vue';

const props = defineProps<{ env: string; stack: string; services: StackService[] }>();
const { data, error, loading, reload } = useLoad(
  () => [props.env, props.stack] as const,
  ([env, stack]) => listExposures(env, stack),
);
const available = computed(() => props.services.filter((s) => s.containers.length && s.name));
const open = ref(false);
const notice = ref('');
function done(hostID: number) {
  open.value = false;
  notice.value = 'NPM proxy host #' + hostID + ' created.';
  void reload();
}
</script>
<template>
  <FoldCard fold-id="stack.exposure" :force-open="open">
    <template #title>Domains and certificates</template>
    <div class="toolbar">
      <button
        type="button"
        v-if="!open"
        :disabled="!available.length"
        @click="
          open = true;
          notice = '';
        "
      >
        Expose this service
      </button>
      <button type="button" :disabled="loading" @click="reload">Refresh domains</button>
    </div>
    <p v-if="!available.length" class="muted">Create a service container before exposing it.</p>
    <ExposureForm
      v-if="open"
      :env="env"
      :stack="stack"
      :services="available"
      @cancel="open = false"
      @saved="done"
    />
    <p v-if="notice" role="status" class="good">{{ notice }}</p>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-if="data?.length === 0" class="muted">No proxy hosts linked to this stack.</p>
    <div v-for="link in data" :key="link.host_id" class="link">
      <strong class="break">{{ link.domain_names.join(', ') }}</strong>
      <span
        >{{ link.service }} → {{ link.forward_host }}:{{ link.forward_port }}
        {{ link.enabled ? '' : '(disabled)' }}</span
      >
      <span :class="link.certificate_status === 'valid' ? 'good' : 'warn'"
        >Certificate {{ link.certificate_status }}
        {{ link.expires_on ? '· ' + formatDate(link.expires_on) : '' }}</span
      >
    </div>
  </FoldCard>
</template>
<style scoped>
.link {
  display: flex;
  flex-wrap: wrap;
  gap: 0.65rem 1.25rem;
  border-top: 1px solid var(--border);
  padding: 0.75rem 0;
}
</style>
