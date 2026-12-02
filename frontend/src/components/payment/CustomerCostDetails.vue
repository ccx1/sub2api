<template>
  <div v-if="details" data-testid="customer-cost-details" class="my-2 space-y-1 border-t border-gray-700 pt-2">
    <div class="font-semibold text-cyan-300">{{ details.free_ultrafast ? 'UltraFast · Standard' : details.free_fast ? 'Fast · Standard' : t('usage.costDetails') }}<span v-if="details.retry_factor"> · ×{{ details.retry_factor }}</span></div>
    <div v-for="item in items" :key="item.label" class="flex justify-between gap-4">
      <span class="text-gray-400">{{ item.label }}</span><span>{{ formatCreditValue(item.value.toFixed(8)) }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { formatCreditValue } from '@/utils/creditDisplay'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CustomerCostDetails } from '@/types'

const props = defineProps<{ details?: CustomerCostDetails | null }>()
const { t } = useI18n()
const items = computed(() => {
  const detail = props.details
  if (!detail || detail.version !== 1) return []
  return [
    { label: t('admin.usage.inputCost'), value: detail.input_cost + detail.image_input_cost },
    { label: t('admin.usage.outputCost'), value: detail.output_cost + detail.image_output_cost },
    { label: t('admin.usage.cacheCreationCost'), value: detail.cache_creation_cost },
    { label: t('admin.usage.cacheReadCost'), value: detail.cache_read_cost },
    { label: t('usage.userBilled'), value: detail.actual_cost },
  ].filter(item => Number.isFinite(item.value) && item.value >= 0)
})
</script>
