<template>
  <span
    :class="['inline-flex shrink-0 items-center justify-center rounded-full text-white', sizeClass, fill]"
    role="img"
    :aria-label="label"
    data-testid="monitor-v3-status-dot"
    :data-status="status"
  >
    <Icon :name="symbol" size="xs" :stroke-width="2.5" class="!h-2.5 !w-2.5" aria-hidden="true" />
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import type { MonitorV3CellStatus, MonitorV3Status } from '@/api/channelMonitorV3'

const props = withDefaults(defineProps<{ status: MonitorV3Status | MonitorV3CellStatus; label?: string; size?: 'sm' | 'md' }>(), { label: '', size: 'sm' })

const sizeClass = computed(() => (props.size === 'md' ? 'h-4 w-4' : 'h-3.5 w-3.5'))
const symbol = computed(() => props.status === 'operational' ? 'check' : props.status === 'down' ? 'x' : props.status === 'degraded' ? 'exclamationCircle' : 'more')
const fill = computed(() => ({
  operational: 'bg-[#22c39b]',
  degraded: 'bg-[#f6b928]',
  down: 'bg-[#f2715a]',
  unknown: 'bg-gray-300 dark:bg-dark-500',
  insufficient: 'bg-gray-300 dark:bg-dark-500',
}[props.status]))
</script>
