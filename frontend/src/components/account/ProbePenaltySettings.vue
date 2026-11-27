<template>
  <fieldset :disabled="disabled" class="min-w-0 space-y-2" data-testid="probe-penalty-settings">
    <legend class="input-label">{{ t('admin.accounts.probePenalty.title') }}</legend>
    <p class="input-hint">{{ t('admin.accounts.probePenalty.description') }}</p>
    <label class="flex items-center gap-2 text-sm">
      <input v-model="enabled" type="checkbox" class="h-4 w-4 rounded border-gray-300" data-testid="probe-penalty-enabled" />
      <span>{{ t('admin.accounts.probePenalty.enabled') }}</span>
    </label>
    <label v-if="enabled" class="block">
      <span class="input-label">{{ t('admin.accounts.probePenalty.minimumCharge') }}</span>
      <input :value="modelValue.minimum_charge" type="number" min="0.00000001" max="1000" step="0.00000001" required class="input" data-testid="probe-penalty-minimum" @input="changeMinimum" />
      <span class="input-hint">{{ t('admin.accounts.probePenalty.minimumChargeHint') }}</span>
    </label>
  </fieldset>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ modelValue: { enabled: boolean; minimum_charge: number }; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: { enabled: boolean; minimum_charge: number }] }>()
const { t } = useI18n()
const enabled = computed({
  get: () => props.modelValue.enabled,
  set: value => {
    if (props.disabled) return
    const previous = props.modelValue.minimum_charge
    emit('update:modelValue', { enabled: value, minimum_charge: value ? previous > 0 && Number.isFinite(previous) ? previous : 0.001 : 0 })
  }
})
function changeMinimum(event: Event) {
  if (props.disabled) return
  const value = (event.target as HTMLInputElement).value
  emit('update:modelValue', { enabled: props.modelValue.enabled, minimum_charge: value === '' ? Number.NaN : Number(value) })
}
</script>
