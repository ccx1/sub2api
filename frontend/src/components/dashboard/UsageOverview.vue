<template>
  <section class="card overview">
    <div class="overview-top">
      <h2>{{ t(admin ? 'dashboardUI.adminTrend' : 'dashboardUI.userTrend') }}</h2>
      <div class="choices">
        <button
          v-for="item in metrics"
          :key="item.field"
          type="button"
          :aria-pressed="field === item.field"
          @click="field = item.field"
        >
          {{ t(item.label) }}
        </button>
      </div>
      <div class="ml-auto flex min-w-0 flex-wrap items-center gap-2">
        <DateRangePicker
          :start-date="start"
          :end-date="end"
          :rolling24-hours="admin"
          :show-last24-hours="admin"
          @change="changeRange"
        />
        <select
          class="granularity"
          :value="granularity"
          :aria-label="t('dashboard.granularity')"
          @change="emit('resolution', ($event.target as HTMLSelectElement).value as 'hour' | 'day')"
        >
          <option value="day">{{ t('dashboard.day') }}</option>
          <option value="hour">{{ t('dashboard.hour') }}</option>
        </select>
        <div class="choices">
          <button
            v-for="n in [1, 7, 30]"
            :key="n"
            type="button"
            :aria-pressed="preset === n"
            @click="quick(n)"
          >
            {{ n === 1 ? (admin ? '24h' : t('dashboardUI.today')) : t('dashboardUI.days', { n }) }}
          </button>
        </div>
      </div>
    </div>
    <div v-if="loading" class="grid h-32 place-items-center"><LoadingSpinner size="sm" /></div>
    <div v-else-if="error" class="grid h-32 place-items-center" role="alert">
      {{ t('dashboardUI.failed') }}
    </div>
    <div v-else-if="!data.length" class="grid h-32 place-items-center text-sm">
      {{ t('dashboard.noDataAvailable') }}
    </div>
    <template v-else>
      <div class="summary" aria-live="polite">
        <span
          >{{ t('dashboardUI.total') }} <b>{{ display(total) }}</b></span
        >
        <span
          >{{ t(granularity === 'hour' ? 'dashboardUI.hourAvg' : 'dashboardUI.avg') }}
          <b>{{ display(mean) }}</b></span
        >
        <span class="peak"
          >{{ t('dashboardUI.peak') }} <b>{{ display(values[peak]) }}</b> {{ data[peak].date }}</span
        >
        <div class="ml-auto flex items-center gap-2">
          <button
            :disabled="index <= 0"
            type="button"
            :aria-label="t('dashboardUI.previous')"
            @click="index--"
          >
            <Icon name="chevronLeft" size="sm" />
          </button>
          <span>{{ data[index]?.date }} · {{ display(values[index]) }}</span>
          <button
            :disabled="index >= data.length - 1"
            type="button"
            :aria-label="t('dashboardUI.next')"
            @click="index++"
          >
            <Icon name="chevronRight" size="sm" />
          </button>
        </div>
      </div>
      <div class="relative h-28">
        <Bar :data="bars" :options="options" :plugins="[averageLine]" />
      </div>
      <details>
        <summary>{{ t('dashboardUI.breakdown') }}</summary>
        <TokenUsageTrend :trend-data="data" />
      </details>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart,
  BarElement,
  CategoryScale,
  LinearScale,
  Tooltip,
  type ChartOptions,
  type Plugin
} from 'chart.js'
import { Bar } from 'vue-chartjs'
import type { TrendDataPoint } from '@/types'
import { formatCreditValue } from '@/utils/creditDisplay'
import { formatDateLocalInput } from '@/utils/format'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import Icon from '@/components/icons/Icon.vue'

Chart.register(BarElement, CategoryScale, LinearScale, Tooltip)
type Range = { startDate: string; endDate: string; preset: string | null }
const props = defineProps<{
  data: TrendDataPoint[]
  start: string
  end: string
  granularity: string
  loading: boolean
  error?: boolean
  admin?: boolean
}>()
const emit = defineEmits<{ range: [value: Range]; resolution: [unit: 'day' | 'hour'] }>()
const { t } = useI18n()
const metrics = [
  { field: 'requests', label: 'dashboard.requests' },
  { field: 'total_tokens', label: 'dashboard.tokens' },
  { field: 'actual_cost', label: 'dashboardUI.spend' }
] as const
const field = ref<(typeof metrics)[number]['field']>('total_tokens')
const index = ref(0)
const values = computed(() =>
  props.data.map((row) => (Number.isFinite(row[field.value]) ? row[field.value] : 0))
)
const total = computed(() => values.value.reduce((a, b) => a + b, 0))
// 后端只返回有用量的时间段，均值按选择的完整区间计算。
const mean = computed(() => {
  const millis = Date.parse(props.end) - Date.parse(props.start)
  if (!Number.isFinite(millis) || millis < 0) return 0
  const rolling = props.start.includes('T')
  const days = millis / 86400000 + (rolling ? 0 : 1)
  const units = days * (props.granularity === 'hour' ? 24 : 1)
  return total.value / Math.max(1, units)
})
const peak = computed(() => values.value.reduce((i, v, j, a) => (v > a[i] ? j : i), 0))
watch(
  values,
  () => {
    index.value = peak.value
  },
  { immediate: true }
)
function display(value: number) {
  if (field.value === 'actual_cost') return formatCreditValue(value.toFixed(4))
  return value.toLocaleString('en-US', { notation: 'compact', maximumFractionDigits: 2 })
}
const bars = computed(() => ({
  labels: props.data.map((row) => row.date.slice(5).replace('T', ' ')),
  datasets: [
    {
      data: values.value,
      borderRadius: 8,
      maxBarThickness: 32,
      label: t(metrics.find((m) => m.field === field.value)!.label),
      backgroundColor: values.value.map((_, i) => (i === index.value ? '#0ea5e9' : '#45bada88'))
    }
  ]
}))
const averageLine: Plugin<'bar'> = {
  id: 'overviewAverage',
  afterDatasetsDraw(chart) {
    const y = chart.scales.y.getPixelForValue(mean.value)
    if (y < chart.chartArea.top || y > chart.chartArea.bottom) return
    const { ctx, chartArea } = chart
    ctx.save()
    ctx.strokeStyle = '#6f9bb799'
    ctx.setLineDash([3, 4])
    ctx.beginPath()
    ctx.moveTo(chartArea.left, y)
    ctx.lineTo(chartArea.right, y)
    ctx.stroke()
    ctx.restore()
  }
}
const options: ChartOptions<'bar'> = {
  maintainAspectRatio: false,
  responsive: true,
  animation: false,
  onClick: (_, elements) => {
    if (elements[0]) index.value = elements[0].index
  },
  plugins: {
    legend: { display: false },
    tooltip: { callbacks: { label: (c) => display(Number(c.raw)) } }
  },
  scales: {
    x: { grid: { display: false }, ticks: { color: '#7399b1', maxTicksLimit: 12, maxRotation: 0 } },
    y: { display: false, beginAtZero: true, grace: '10%' }
  }
}
const preset = computed(() => {
  if (props.admin && props.start.includes('T'))
    return Date.parse(props.end) - Date.parse(props.start) === 86400000 ? 1 : 0
  if (props.end !== formatDateLocalInput(new Date()) || (props.admin && props.start === props.end))
    return 0
  return 1 + Math.round((Date.parse(props.end) - Date.parse(props.start)) / 86400000)
})
function changeRange(range: Range) {
  emit('range', range)
}
function quick(n: number) {
  const end = new Date()
  const start = new Date(end)
  if (n === 1 && props.admin) {
    changeRange({
      startDate: new Date(end.getTime() - 86400000).toISOString(),
      endDate: end.toISOString(),
      preset: 'last24Hours'
    })
    return
  }
  start.setDate(end.getDate() - n + 1)
  changeRange({
    startDate: formatDateLocalInput(start),
    endDate: formatDateLocalInput(end),
    preset: n === 1 ? 'today' : n + 'days'
  })
}
</script>

<style scoped>
.overview .overview-top,
.overview h2,
.choices,
.summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}
.overview h2 {
  font-weight: 700;
  font-size: 16px;
  gap: 8px;
}
.overview h2::before {
  content: '';
  width: 8px;
  height: 8px;
  background: var(--primary);
  border-radius: 50%;
}
.choices {
  background: var(--surface-subtle);
  padding: 3px;
  gap: 2px;
  border-radius: 22px;
  font-size: 13px;
}
.choices button,
.granularity {
  border-radius: 22px;
  padding: 5px 12px;
  font-size: 13px;
  color: var(--text-muted);
  background-color: var(--surface-subtle);
}
.choices button[aria-pressed='true'] {
  color: var(--text);
  font-weight: 700;
  background: var(--surface-elevated);
  box-shadow:
    0 1px 4px #12345633,
    inset 0 0 0 1px rgba(var(--border-rgb), 0.65);
}
.granularity {
  padding-right: 24px;
  border: 1px solid var(--border);
}
.summary {
  padding: 7px 14px;
  border-radius: 15px;
  margin: 10px auto;
  background: rgba(var(--surface-strong-rgb), 0.46);
  color: var(--text-muted);
  font-size: 13px;
}
.summary b {
  margin-left: 6px;
  color: var(--text);
}
.peak {
  padding: 2px 10px;
  border-radius: 16px;
  background: rgba(var(--primary-rgb), 0.09);
}
.summary button {
  padding: 3px;
  background: var(--surface);
  border-radius: 50%;
}
.summary button:disabled {
  opacity: 0.4;
}
summary {
  width: fit-content;
  margin-left: auto;
  font-size: 12px;
  cursor: pointer;
  color: var(--text-muted);
}
@media (max-width: 620px) {
  .summary {
    gap: 6px;
  }
  .summary > div {
    margin-left: 0;
  }
}
</style>
