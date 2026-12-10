<template>
  <section class="space-y-2" data-testid="scheduling-threshold-fields">
    <label class="input-label">{{ t('admin.accounts.accountSchedulingThresholdOverride') }}</label>
    <select v-model="mode" class="input" data-testid="scheduling-threshold-mode" :disabled="disabled" :aria-label="t('admin.accounts.accountSchedulingThresholdOverride')">
      <option v-if="allowPreserve" value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
      <option value="system">{{ t('admin.accounts.schedulingThresholdSystem') }}</option>
      <option value="override">{{ t('admin.accounts.schedulingThresholdCustom') }}</option>
    </select>
    <input v-if="mode === 'override'" v-model.number="value" class="input" type="number" min="1" max="100" step="1"
      data-testid="scheduling-threshold-value" :disabled="disabled" :aria-label="t('admin.accounts.accountSchedulingThresholdOverrideValue')" />
    <p class="input-hint">{{ t('admin.accounts.accountSchedulingThresholdOverrideDisabledHint') }}</p>
    <p v-if="allowPreserve" class="input-hint">{{ t('admin.accounts.schedulingThresholdDefaultsHint') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{ modelValue?: number | null; allowPreserve?: boolean; disabled?: boolean }>(), { allowPreserve: true })
const emit = defineEmits<{ 'update:modelValue': [value: number | null | undefined] }>()
const { t } = useI18n()
const mode = computed({
  get: () => props.modelValue === undefined && props.allowPreserve ? 'preserve' : props.modelValue == null ? 'system' : 'override',
  set: next => {
    if (!props.disabled) emit('update:modelValue', next === 'preserve' ? undefined : next === 'system' ? null : 100)
  }
})
const value = computed({
  get: () => props.modelValue ?? 100,
  set: next => {
    if (props.disabled) return
    const numeric = Number(next)
    emit('update:modelValue', Number.isFinite(numeric) ? Math.min(100, Math.max(1, Math.trunc(numeric))) : 100)
  }
})
</script>
