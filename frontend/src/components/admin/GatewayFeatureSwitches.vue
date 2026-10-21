<template>
  <section class="card p-5" data-testid="gateway-feature-switches">
    <h2 class="mb-4 text-lg font-semibold">{{ t('admin.settings.gatewayFeatures.title') }}</h2>
    <div class="space-y-4">
      <label v-for="item in items" :key="item.key" class="flex items-start justify-between gap-4">
        <span class="min-w-0"><span class="font-medium">{{ t(`admin.settings.gatewayFeatures.${item.key}`) }}</span><span class="mt-1 block text-xs text-gray-500 dark:text-gray-400">{{ t(`admin.settings.gatewayFeatures.${item.key}Hint`) }}</span></span>
        <Toggle :model-value="item.value" :aria-label="t(`admin.settings.gatewayFeatures.${item.key}`)" @update:model-value="item.set" />
      </label>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
const { t } = useI18n()
const excelBps = defineModel<boolean>('excelBps', { required: true })
const timezone = defineModel<boolean>('timezone', { required: true })
const grokSourceUrl = defineModel<boolean>('grokSourceUrl', { required: true })
const items = computed(() => [
  { key: 'excelBps', value: excelBps.value, set: (value: boolean) => { excelBps.value = value } },
  { key: 'timezone', value: timezone.value, set: (value: boolean) => { timezone.value = value } },
  { key: 'grokSourceUrl', value: grokSourceUrl.value, set: (value: boolean) => { grokSourceUrl.value = value } }
])
</script>
