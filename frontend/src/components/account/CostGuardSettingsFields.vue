<template>
  <fieldset :disabled="disabled" class="space-y-3" data-testid="cost-guard-settings">
    <label class="flex items-center gap-2 text-sm"><input type="checkbox" :checked="config.enabled" data-testid="cost-guard-config-enable" @change="change('enabled', ($event.target as HTMLInputElement).checked)" />{{ t('admin.accounts.costGuard.title') }}</label>
    <p class="input-hint">{{ t('admin.accounts.costGuard.hint') }}</p>
    <div v-if="config.enabled" class="grid gap-3 sm:grid-cols-3">
      <label class="text-xs">{{ t('admin.accounts.costGuard.threshold') }}<input class="input" type="number" min="0.0001" max="1000" step="any" required :value="config.max_rate_multiplier" data-testid="cost-guard-config-rate" @input="change('max_rate_multiplier', Number(($event.target as HTMLInputElement).value))" /></label>
      <label class="text-xs">{{ t('admin.accounts.costGuard.age') }}<input class="input" type="number" min="60" max="3600" step="1" required :value="config.max_age_seconds" @input="change('max_age_seconds', Number(($event.target as HTMLInputElement).value))" /></label>
      <label class="text-xs">{{ t('admin.accounts.costGuard.hysteresis') }}<input class="input" type="number" min="0.1" max="50" step="0.1" required :value="config.hysteresis_percent" @input="change('hysteresis_percent', Number(($event.target as HTMLInputElement).value))" /></label>
      <label class="flex items-center gap-2 text-xs"><input type="checkbox" :checked="config.auto_resume" @change="change('auto_resume', ($event.target as HTMLInputElement).checked)" />{{ t('admin.accounts.costGuard.resume') }}</label>
    </div>
    <p v-if="!costGuardConfigValid(config)" role="alert" class="text-sm text-red-600">{{ t('admin.accounts.costGuard.invalid') }}</p>
  </fieldset>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { CostGuardConfig } from '@/api/admin/costGuard'
import { costGuardConfigValid, readCostGuardConfig } from '@/utils/upstreamCostGuard'
const props = defineProps<{ modelValue?: CostGuardConfig; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: CostGuardConfig] }>()
const { t } = useI18n()
const config = computed(() => readCostGuardConfig(props.modelValue))
function change<Key extends keyof CostGuardConfig>(key: Key, value: CostGuardConfig[Key]) {
  if (!props.disabled) emit('update:modelValue', { ...config.value, [key]: value })
}
</script>
