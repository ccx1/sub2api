<template>
  <BaseDialog :show="show" :title="t('batchUpstreamWhitelist.title')" width="wide" @close="emit('close')">
    <section class="space-y-3">
      <p class="input-hint">{{ t('batchUpstreamWhitelist.hint') }}</p>
      <p class="input-hint">{{ t('batchUpstreamWhitelist.policyHint') }}</p>
      <p class="text-sm">{{ t('batchUpstreamWhitelist.selected', { count: accountIds.length }) }}</p>
      <p v-if="!rows.length" class="break-words text-sm text-gray-500">{{ accountIds.map(id => `#${id}`).join(' · ') }}</p>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-primary" :disabled="disabled || !canStart || busy" data-testid="batch-upstream-start" @click="emit('run', false)">{{ t('batchUpstreamWhitelist.start') }}</button>
        <button v-if="busy && rows.some(row => row.state === 'pending')" type="button" class="btn btn-secondary" data-testid="batch-upstream-stop" @click="emit('stop')">{{ t('batchUpstreamWhitelist.stop') }}</button>
        <button v-if="!busy && rows.some(row => row.state === 'failed')" type="button" class="btn btn-secondary" :disabled="disabled" data-testid="batch-upstream-retry" @click="emit('run', true)">{{ t('batchUpstreamWhitelist.retry') }}</button>
      </div>
      <p v-if="busy && !rows.length" role="status" class="text-sm">{{ t('batchUpstreamWhitelist.draining') }}</p>
      <ul v-if="rows.length" class="max-h-60 overflow-auto text-sm" aria-live="polite">
        <li v-for="row in rows" :key="row.id" :data-sync-account="row.id">
          #{{ row.id }} · {{ t('batchUpstreamWhitelist.' + row.state) }}
          <span v-if="row.detail"> · {{ t('batchUpstreamWhitelist.' + row.detail) }}</span>
        </li>
      </ul>
    </section>
    <template #footer><button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button></template>
  </BaseDialog>
</template>
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { WhitelistRow } from '@/composables/useBatchUpstreamWhitelist'

defineProps<{ show: boolean; rows: WhitelistRow[]; accountIds: number[]; canStart: boolean; busy: boolean; disabled: boolean }>()
const emit = defineEmits<{ close: []; run: [retry: boolean]; stop: [] }>()
const { t } = useI18n()
</script>
