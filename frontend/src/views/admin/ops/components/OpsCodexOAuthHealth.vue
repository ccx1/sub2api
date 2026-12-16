<template>
  <section class="card space-y-4 p-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="font-semibold text-gray-900 dark:text-gray-100">{{ t(prefix + 'title') }}</h3>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t(prefix + 'window', { minutes: health.minutes, count: health.requests }) }}
        </p>
      </div>
      <div class="min-w-0 break-words text-xs text-gray-500 dark:text-gray-400">
        <template v-if="check">
          <div
            class="font-medium"
            :class="check.status === 'passed' ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'"
          >
            Codex {{ check.version }} · {{ t(prefix + check.status) }}
            <span v-if="check.reason"> · {{ t(prefix + check.reason) }}</span>
          </div>
          <time :datetime="check.checked_at">{{ new Date(check.checked_at).toLocaleString() }}</time>
        </template>
        <span v-else>{{ t(prefix + 'pending') }}</span>
      </div>
    </div>
    <dl class="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <div v-for="metric in metrics" :key="metric.key" class="min-w-0 rounded-xl bg-gray-50 p-3 dark:bg-dark-900">
        <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t(prefix + metric.key) }}</dt>
        <dd class="mt-1 flex flex-wrap items-baseline gap-x-2 tabular-nums">
          <span class="break-all text-lg font-semibold text-gray-900 dark:text-gray-100">{{ metric.value }}</span>
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ metric.detail }}</span>
        </dd>
      </div>
    </dl>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CodexOAuthHealth } from '@/api/admin/ops'

const props = defineProps<{ health: CodexOAuthHealth }>()
const { t } = useI18n()
const prefix = 'admin.ops.codexOAuth.'
const check = computed(() => props.health.compatibility)

function ratio(key: string, count: number, total: number) {
  return {
    key,
    value: total > 0 ? `${(100 * count / total).toFixed(2)}%` : '—',
    detail: `${count} / ${total}`
  }
}

const metrics = computed(() => {
  const h = props.health
  return [
    {
      key: 'ttft',
      value: h.ttft_avg_ms == null ? '—' : `${Math.round(h.ttft_avg_ms)} ms`,
      detail: t(prefix + 'samples', { count: h.ttft_samples })
    },
    ratio('interrupted', h.interrupted, h.streams),
    ratio('retried', h.retried, h.requests),
    ratio('failures', h.transform_failures, h.requests)
  ]
})
</script>
