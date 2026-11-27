<template>
  <details class="rounded-lg border border-gray-200 p-3 dark:border-dark-600" @toggle="expanded = ($event.target as HTMLDetailsElement).open">
    <summary class="cursor-pointer text-sm font-medium">{{ t('accountRuntime.title') }}</summary>
    <div class="mt-3 space-y-2 text-xs">
      <p class="text-gray-500">{{ t('accountRuntime.hint') }}</p>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">{{ t('common.refresh') }}</button>
      <p v-if="loading" role="status">{{ t('common.loading') }}</p>
      <p v-else-if="error" role="alert" class="text-amber-700 dark:text-amber-300">{{ t('accountRuntime.unavailable') }}</p>
      <template v-else-if="metrics">
        <p>{{ t('accountRuntime.status') }}: {{ t(`accountRuntime.${metrics.status}`) }}</p>
        <dl class="grid grid-cols-[1fr_auto] gap-2">
          <dt>{{ t('accountRuntime.samples') }}</dt><dd>{{ metrics.samples }}</dd>
          <dt>{{ t('accountRuntime.ttft') }}</dt><dd>{{ formatMetric(metrics.first_token_ms) }}</dd>
          <dt>{{ t('accountRuntime.errorWeight') }}</dt><dd>{{ formatMetric(metrics.error_rate_ewma == null ? null : metrics.error_rate_ewma * 100, '%') }}</dd>
          <dt>{{ t('accountRuntime.observedAt') }}</dt><dd>{{ metrics.observed_at ? new Date(metrics.observed_at).toLocaleString() : '—' }}</dd>
        </dl>
      </template>
    </div>
  </details>
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getAccountRuntimeObservations, type AccountRuntimeObservation } from '@/api/admin/accountRuntime'
const props = defineProps<{ accountId: number; active: boolean }>()
const { t } = useI18n()
const loading = ref(false), error = ref(false), metrics = ref<AccountRuntimeObservation | null>(null)
const expanded = ref(false)
let controller: AbortController | undefined
const formatMetric = (value: number | null, unit = 'ms') => value == null || !Number.isFinite(value) ? '—' : `${value.toFixed(1)} ${unit}`
async function load() {
  controller?.abort()
  controller = new AbortController()
  const current = controller
  metrics.value = null
  error.value = false
  if (!props.active || !expanded.value || props.accountId <= 0) { loading.value = false; return }
  const id = props.accountId
  loading.value = true
  try {
    const result = await getAccountRuntimeObservations([id], current.signal)
    if (!current.signal.aborted) {
      metrics.value = result[id] ?? null
      error.value = !metrics.value
    }
  } catch {
    if (!current.signal.aborted) error.value = true
  } finally {
    if (controller === current) loading.value = false
  }
}
watch(() => [props.active, props.accountId, expanded.value], load, { immediate: true })
onUnmounted(() => controller?.abort())
</script>
