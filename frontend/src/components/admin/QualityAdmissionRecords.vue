<template>
  <section class="card min-w-0 overflow-hidden" aria-labelledby="admission-records-title" :aria-busy="loading">
    <header class="flex flex-wrap items-center justify-between gap-3 p-4 sm:p-5"><h3 id="admission-records-title" class="text-base font-semibold">{{ t('qualityAdmission.records') }}</h3><span class="text-xs tabular-nums text-gray-500">{{ total }}</span></header>
    <div class="min-w-0 overflow-x-auto">
      <table class="w-full min-w-[900px] text-left text-xs">
        <thead class="bg-gray-50 text-gray-500 dark:bg-dark-800 dark:text-gray-400"><tr><th v-for="column in columns" :key="column" class="whitespace-nowrap px-4 py-3 font-medium">{{ t(`qualityAdmission.${column}`) }}</th></tr></thead>
        <tbody><tr v-for="item in items" :key="item.account_id" :data-account-id="item.account_id" class="border-t border-gray-100 dark:border-dark-700">
          <td class="max-w-56 px-4 py-4"><strong class="block break-words font-medium">{{ item.account_name || `#${item.account_id}` }}</strong><span class="mt-1 block text-gray-500">#{{ item.account_id }} · {{ t(item.shared ? 'qualityAdmission.shared' : 'qualityAdmission.owned') }}</span></td>
          <td class="px-4 py-4"><span class="inline-block rounded-md px-2 py-1 font-medium" :class="tone(item.status)">{{ te(`qualityAdmission.statuses.${item.status}`) ? t(`qualityAdmission.statuses.${item.status}`) : item.status }}</span></td>
          <td class="whitespace-nowrap px-4 py-4 tabular-nums"><span class="block">{{ t('qualityAdmission.passes', { count: item.consecutive_passes, required: requiredPasses }) }}</span><span class="mt-1 block text-gray-500">{{ t('qualityAdmission.attempts', { count: item.attempts, max: maxAttempts }) }}</span></td>
          <td class="max-w-72 whitespace-pre-wrap break-words px-4 py-4 text-gray-500 dark:text-gray-400">{{ item.reason || '—' }}</td>
          <td v-for="key in ['last_checked_at', 'next_check_at', 'admitted_at'] as const" :key="key" class="whitespace-nowrap px-4 py-4 tabular-nums"><time :datetime="item[key] || undefined">{{ date(item[key]) }}</time></td>
        </tr></tbody>
      </table>
    </div>
    <p v-if="!items.length" role="status" class="px-5 py-10 text-center text-sm text-gray-500 dark:text-gray-400">{{ t(loading ? 'qualityAdmission.loading' : 'qualityAdmission.empty') }}</p>
    <fieldset v-if="total > 0" :disabled="loading" class="border-t border-gray-100 p-4 dark:border-dark-700">
      <Pagination :page="page" :page-size="pageSize" :total="total" :show-page-size-selector="false" @update:page="emit('page', $event)" />
    </fieldset>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Pagination from '@/components/common/Pagination.vue'
import type { QualityAdmissionCandidate } from '@/api/admin/qualityAdmission'

defineProps<{ items: QualityAdmissionCandidate[]; total: number; page: number; pageSize: number; loading: boolean; requiredPasses: number; maxAttempts: number }>()
const emit = defineEmits<{ page: [page: number] }>()
const { t, te } = useI18n()
const columns = ['account', 'status', 'progress', 'reason', 'checked', 'next', 'admitted']
function date(value?: string | null) { return value ? new Date(value).toLocaleString() : '—' }
function tone(status: string) {
  if (status === 'admitted') return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300'
  if (['continuous_checking', 'rechecking'].includes(status)) return 'bg-cyan-50 text-cyan-700 dark:bg-cyan-950/40 dark:text-cyan-300'
  if (['continuous_failed', 'downgraded'].includes(status)) return 'bg-amber-50 text-amber-800 dark:bg-amber-950/40 dark:text-amber-300'
  if (status === 'standby') return 'bg-cyan-50 text-cyan-700 dark:bg-cyan-950/40 dark:text-cyan-300'
  if (['failed', 'conflict'].includes(status)) return 'bg-amber-50 text-amber-800 dark:bg-amber-950/40 dark:text-amber-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-800 dark:text-gray-300'
}
</script>
