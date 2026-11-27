<template>
  <label class="block" data-testid="openai-rpm-settings">
    <span class="input-label">{{ t('common.openaiRPM.title') }}</span>
    <input :value="modelValue ?? ''" type="number" min="0" max="1000000" step="1" class="input" data-testid="openai-rpm-limit" :disabled="disabled" :placeholder="t('admin.accounts.gatewayOptions.preserve')" @input="update(($event.target as HTMLInputElement).value)" />
    <span class="input-hint">{{ t('common.openaiRPM.hint') }}</span>
  </label>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
defineProps<{ modelValue: number | null; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: number | null] }>()
const { t } = useI18n()
const update = (value: string) => emit('update:modelValue', value.trim() === '' ? null : Number(value))
</script>
