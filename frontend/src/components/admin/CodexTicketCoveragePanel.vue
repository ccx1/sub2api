<template>
  <section class="card space-y-3 p-5" aria-labelledby="ticket-coverage-title">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 id="ticket-coverage-title" class="text-lg font-semibold">{{ t('codexTicketCoverage.title') }}</h2>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">{{ t('codexTicketCoverage.refresh') }}</button>
    </div>
    <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('codexTicketCoverage.hint') }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <template v-if="coverage">
      <p class="text-sm font-medium">{{ t('codexTicketCoverage.overall', { count: coverage.account_count, percent: percent(coverage.average_percent) }) }}</p>
      <div v-if="rows.length" class="overflow-x-auto">
        <table class="w-full min-w-[440px] text-left text-sm">
          <thead><tr><th>{{ t('codexTicketCoverage.account') }}</th><th>{{ t('codexTicketCoverage.ready') }}</th><th>{{ t('codexTicketCoverage.missing') }}</th><th>{{ t('codexTicketCoverage.ratio') }}</th></tr></thead>
          <tbody><tr v-for="row in rows" :key="row.id"><td>#{{ row.id }}</td><td>{{ duration(row.ready_seconds) }}</td><td>{{ duration(row.missing_seconds) }}</td><td>{{ percent(row.percent) }}</td></tr></tbody>
        </table>
      </div>
      <p v-else class="text-sm text-gray-500">{{ t('codexTicketCoverage.empty') }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getTicketCoverage, type TicketCoverage } from '@/api/admin/codexTicketCoverage'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const coverage = ref<TicketCoverage | null>(null)
const loading = ref(false)
const error = ref('')
let controller: AbortController | null = null
const rows = computed(() => Object.entries(coverage.value?.accounts ?? {}).map(([id, value]) => ({ ...value, id })).sort((a, b) => Number(a.id) - Number(b.id)))
const percent = (value: number | null) => value == null || !Number.isFinite(value) ? '—' : `${value.toFixed(1)}%`
const duration = (seconds: number) => `${Math.floor(seconds / 3600)}h ${Math.floor(seconds % 3600 / 60)}m ${Math.floor(seconds % 60)}s`

async function load() {
  if (loading.value) return
  controller = new AbortController()
  const request = controller
  loading.value = true
  error.value = ''
  try {
    const result = await getTicketCoverage(request.signal)
    if (!request.signal.aborted) coverage.value = result
  } catch (cause) {
    if (!request.signal.aborted) error.value = extractApiErrorMessage(cause, t('codexTicketCoverage.failed'))
  } finally {
    loading.value = false
  }
}
onMounted(load)
onBeforeUnmount(() => controller?.abort())
</script>
