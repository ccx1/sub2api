<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { accountQuotaFields } from '@/utils/accountQuota'

defineProps<{ disabled?: boolean }>()
const extra = defineModel<Record<string, unknown>>({ required: true })
const { t } = useI18n()
const owns = (key: string) => Object.prototype.hasOwnProperty.call(extra.value, key)
function select(key: string, kind: string, event: Event) {
  const next = { ...extra.value }
  if ((event.target as HTMLInputElement).checked) {
    next[key] = kind === 'mode' ? 'rolling' : kind === 'thresholdType' ? 'percentage' : kind === 'boolean' ? false : kind === 'text' ? 'UTC' : 0
  } else delete next[key]
  extra.value = next
}
function change(key: string, kind: string, event: Event) {
  const input = event.target as HTMLInputElement
  const value = kind === 'number' ? (input.value === '' ? null : Number(input.value)) : kind === 'boolean' ? input.value === 'true' : input.value
  extra.value = { ...extra.value, [key]: value }
}
</script>

<template>
  <fieldset :disabled="disabled" class="space-y-2" data-testid="quota-patch-fields">
    <p class="input-hint">{{ t('admin.accounts.quotaPatch.hint') }}</p>
    <div v-for="[key, label, kind] in accountQuotaFields" :key="key" class="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] items-center gap-3">
      <label class="flex min-w-0 items-center gap-2 text-sm">
        <input type="checkbox" :checked="owns(key)" :data-testid="`quota-select-${key}`" @change="select(key, kind, $event)" />
        {{ t(`admin.accounts.quotaPatch.${label}`) }}
      </label>
      <select v-if="['mode', 'thresholdType', 'boolean'].includes(kind)" class="input min-w-0" :disabled="!owns(key)" :value="extra[key]" :aria-label="t(`admin.accounts.quotaPatch.${label}`)" :data-testid="`quota-value-${key}`" @change="change(key, kind, $event)">
        <template v-if="kind === 'mode'"><option value="rolling">{{ t('admin.accounts.quotaResetModeRolling') }}</option><option value="fixed">{{ t('admin.accounts.quotaResetModeFixed') }}</option></template>
        <template v-else-if="kind === 'boolean'"><option value="true">{{ t('common.enabled') }}</option><option value="false">{{ t('common.disabled') }}</option></template>
        <template v-else><option value="percentage">%</option><option value="fixed">USD</option></template>
      </select>
      <input v-else :type="kind === 'number' ? 'number' : 'text'" :disabled="!owns(key)" :value="extra[key] ?? ''" min="0" :max="key.endsWith('_day') ? 6 : key.endsWith('_hour') ? 23 : undefined" :step="key.endsWith('_day') || key.endsWith('_hour') ? 1 : 'any'" class="input min-w-0" :aria-label="t(`admin.accounts.quotaPatch.${label}`)" :data-testid="`quota-value-${key}`" @input="change(key, kind, $event)" />
    </div>
  </fieldset>
</template>
