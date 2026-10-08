<template>
  <div class="rounded-lg border border-gray-200 p-3 dark:border-dark-600">
    <div class="flex items-start justify-between gap-4">
      <div><p class="text-sm font-medium">{{ t('sharedPool.exclusive.onlyMe') }}</p><p class="input-hint">{{ t(modelValue ? 'sharedPool.exclusive.pendingHint' : 'sharedPool.autoDispatchHint') }}</p></div>
      <Toggle :model-value="modelValue" :disabled="disabled" :aria-label="t('sharedPool.exclusive.onlyMe')" data-test="exclusive-choice" @update:model-value="$emit('update:modelValue', $event)" />
    </div>
  </div>
</template>
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
defineProps<{ modelValue: boolean; disabled?: boolean }>()
defineEmits<{ 'update:modelValue': [value: boolean] }>()
const { t } = useI18n()
</script>
