<template>
  <div class="min-w-0 space-y-5">
    <label class="block space-y-1.5 text-sm"><span>{{ t('qualityAdmission.ruleName') }}</span><input :value="modelValue.name" type="text" maxlength="80" class="input w-full" data-testid="admission-name" @input="change('name', value($event))" /></label>
    <div class="grid min-w-0 gap-4 md:grid-cols-2">
      <label v-for="field in routingGroups" :key="field.key" class="min-w-0 space-y-1.5 text-sm"><span>{{ t(`qualityAdmission.${field.label}`) }}</span>
        <select :value="modelValue[field.key]" :data-testid="`admission-${field.test}`" class="input w-full" @change="change(field.key, Number(value($event)))">
          <option :value="0">{{ t('qualityAdmission.selectGroup') }}</option>
          <option v-if="modelValue[field.key] && !availableGroups.some(g => g.id === modelValue[field.key])" :value="modelValue[field.key]" disabled>{{ t('qualityAdmission.unavailableGroup', { id: modelValue[field.key] }) }}</option>
          <option v-for="group in availableGroups" :key="group.id" :value="group.id">{{ group.name }} #{{ group.id }}</option>
        </select>
      </label>
      <label class="min-w-0 space-y-1.5 text-sm"><span>{{ t('qualityAdmission.failureMode') }}</span><select :value="modelValue.failure_mode" class="input w-full" data-testid="admission-failure-mode" @change="change('failure_mode', value($event) as 'original' | 'group')"><option value="original">{{ t('qualityAdmission.failureOriginal') }}</option><option value="group">{{ t('qualityAdmission.failureGroupMode') }}</option></select></label>
      <label v-if="modelValue.failure_mode === 'group'" class="min-w-0 space-y-1.5 text-sm"><span>{{ t('qualityAdmission.failureGroup') }}</span>
        <select :value="modelValue.failure_group_id" class="input w-full" data-testid="admission-failure-group" @change="change('failure_group_id', Number(value($event)))">
          <option :value="0">{{ t('qualityAdmission.selectGroup') }}</option>
          <option v-if="modelValue.failure_group_id && !availableGroups.some(g => g.id === modelValue.failure_group_id)" :value="modelValue.failure_group_id" disabled>{{ t('qualityAdmission.unavailableGroup', { id: modelValue.failure_group_id }) }}</option>
          <option v-for="group in availableGroups" :key="group.id" :value="group.id">{{ group.name }} #{{ group.id }}</option>
        </select>
      </label>
    </div>
    <p class="hint">{{ t('qualityAdmission.routingHint') }}</p>
    <div class="space-y-3 border-y border-gray-200 py-4 dark:border-dark-700">
      <label class="flex items-center gap-2 text-sm font-medium"><input :checked="modelValue.precheck_enabled" type="checkbox" data-testid="admission-precheck" @change="change('precheck_enabled', ($event.target as HTMLInputElement).checked)" />{{ t('qualityAdmission.precheck') }}</label>
      <p class="hint">{{ t('qualityAdmission.precheckHint') }}</p>
      <fieldset v-if="modelValue.precheck_enabled" class="min-w-0 space-y-2">
        <legend class="mb-2 text-sm font-medium">{{ t('qualityAdmission.matchGroups') }}</legend>
        <p class="hint">{{ t('qualityAdmission.matchGroupsHint') }}</p>
        <div class="grid max-h-48 gap-2 overflow-y-auto overscroll-contain py-1 sm:grid-cols-2">
          <label v-for="group in matchingGroups" :key="group.id" class="flex min-w-0 items-start gap-2 text-sm"><input type="checkbox" :checked="modelValue.match_group_ids.includes(group.id)" :disabled="!modelValue.match_group_ids.includes(group.id) && modelValue.match_group_ids.length >= 50" :data-testid="`admission-match-${group.id}`" class="mt-0.5" @change="toggleMatch(group.id, ($event.target as HTMLInputElement).checked)" /><span class="min-w-0 break-words">{{ group.name }} #{{ group.id }}</span></label>
        </div>
        <p class="hint">{{ modelValue.match_group_ids.length ? t('qualityAdmission.matchSelected', { count: modelValue.match_group_ids.length }) : t('qualityAdmission.matchAll') }}</p>
      </fieldset>
      <p v-else class="hint">{{ t('qualityAdmission.manualSourceHint') }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { isAdmissionGroup } from './QualityAdmissionValidation'
import type { QualityAdmissionPolicy } from '@/api/admin/qualityAdmission'
import type { AdminGroup } from '@/types'

const props = defineProps<{ modelValue: QualityAdmissionPolicy; groups: AdminGroup[] }>()
const emit = defineEmits<{ 'update:modelValue': [value: QualityAdmissionPolicy] }>()
const { t } = useI18n()
const routingGroups = [
  { key: 'source_group_id', label: 'sourceGroup', test: 'source' },
  { key: 'target_group_id', label: 'targetGroup', test: 'target' }
] as const
const availableGroups = computed(() => props.groups.filter(isAdmissionGroup))
const matchingGroups = computed(() => {
  const missing = props.modelValue.match_group_ids.filter(id => !availableGroups.value.some(group => group.id === id))
  return [...availableGroups.value, ...missing.map(id => ({ id, name: t('qualityAdmission.unavailableGroup', { id }) }))]
})
const value = (event: Event) => (event.target as HTMLInputElement).value
function change<K extends keyof QualityAdmissionPolicy>(key: K, next: QualityAdmissionPolicy[K]) {
  emit('update:modelValue', { ...props.modelValue, [key]: next })
}
function toggleMatch(id: number, checked: boolean) {
  change('match_group_ids', checked ? [...new Set([...props.modelValue.match_group_ids, id])] : props.modelValue.match_group_ids.filter(value => value !== id))
}
</script>

<style scoped>
.hint { @apply text-xs leading-relaxed text-gray-500 dark:text-gray-400; }
input[type=checkbox] { @apply h-4 w-4 shrink-0 accent-primary-600; }
</style>
