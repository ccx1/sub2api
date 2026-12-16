<template>
  <section class="my-3 space-y-2 rounded border border-gray-200 p-3 dark:border-dark-600" data-testid="batch-upstream-status" :aria-label="t('batchUpstreamWhitelist.statusTitle')">
    <p role="status" class="text-sm">{{ t('batchUpstreamWhitelist.pageProgress', { total: rows.length, ...counts }) }}</p>
    <details data-testid="batch-upstream-results">
      <summary class="cursor-pointer text-sm text-primary-600">{{ t('batchUpstreamWhitelist.results') }}</summary>
      <p class="my-2 input-hint">{{ t('batchUpstreamWhitelist.frozenHint') }}</p>
      <div class="mb-2 flex flex-wrap gap-2">
        <button v-if="busy && counts.pending" type="button" class="btn btn-secondary btn-sm" data-testid="batch-upstream-status-stop" @click="emit('stop')">{{ t('batchUpstreamWhitelist.stop') }}</button>
        <button v-if="!busy && counts.failed" type="button" class="btn btn-secondary btn-sm" :disabled="disabled" data-testid="batch-upstream-status-retry" @click="emit('retry')">{{ t('batchUpstreamWhitelist.retry') }}</button>
      </div>
      <ul class="max-h-48 overflow-auto text-sm">
        <li v-for="row in rows" :key="row.id" :data-sync-account="row.id">
          #{{ row.id }} · {{ t('batchUpstreamWhitelist.' + row.state) }}
          <span v-if="row.detail"> · {{ t('batchUpstreamWhitelist.' + row.detail) }}</span>
        </li>
      </ul>
    </details>
  </section>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { WhitelistRow } from '@/composables/useBatchUpstreamWhitelist'

const props = defineProps<{ rows: WhitelistRow[]; busy: boolean; disabled: boolean }>()
const emit = defineEmits<{ stop: []; retry: [] }>()
const { t } = useI18n()
const counts = computed(() => {
  const result = { pending: 0, submitted: 0, saved: 0, unchanged: 0, failed: 0, stopped: 0 }
  for (const row of props.rows) result[row.state]++
  return result
})
</script>
