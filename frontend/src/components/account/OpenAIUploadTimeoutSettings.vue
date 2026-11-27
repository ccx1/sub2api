<template>
  <div class="space-y-2" data-testid="openai-upload-timeout-settings">
    <label :for="id" class="input-label">{{ t('openaiHTTPBudget.title') }}</label>
    <select :id="id" v-model="mode" class="input" :disabled="disabled" data-testid="upload-timeout-mode">
      <option value="inherit">{{ t('openaiHTTPBudget.inherit') }}</option>
      <option value="disabled">{{ t('openaiHTTPBudget.disabled') }}</option>
      <option value="custom">{{ t('openaiHTTPBudget.custom') }}</option>
    </select>
    <label v-if="mode === 'custom'" class="block text-sm">
      <span>{{ t('openaiHTTPBudget.seconds') }}</span>
      <input :value="modelValue" type="number" min="1" max="1800" step="1" required class="input mt-1" :disabled="disabled" data-testid="upload-timeout-seconds" @input="changeSeconds" />
    </label>
    <p class="input-hint">{{ t('openaiHTTPBudget.hint') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
const props = defineProps<{ modelValue: number | null; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [number | null] }>()
const { t } = useI18n()
const id = useId()
const mode = computed({
  get: () => props.modelValue === null ? 'inherit' : props.modelValue === 0 ? 'disabled' : 'custom',
  set: value => emit('update:modelValue', value === 'inherit' ? null : value === 'disabled' ? 0 : props.modelValue || 60)
})
function changeSeconds(event: Event) {
  const raw = (event.target as HTMLInputElement).value
  emit('update:modelValue', raw === '' ? Number.NaN : Number(raw))
}
</script>
