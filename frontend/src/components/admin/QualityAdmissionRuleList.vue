<template>
  <section class="card min-w-0 overflow-hidden" aria-labelledby="admission-rules-title">
    <header class="flex items-center justify-between gap-3 border-b border-gray-100 p-4 dark:border-dark-700"><h3 id="admission-rules-title" class="text-sm font-semibold">{{ t('qualityAdmission.rules') }} <span class="text-xs font-normal text-gray-500">{{ rules.length }}</span></h3><button type="button" class="btn btn-secondary px-3 py-1.5 text-xs" data-testid="admission-new" :disabled="disabled || !canCreate" @click="emit('create')">{{ t('qualityAdmission.create') }}</button></header>
    <div class="max-h-[36rem] overflow-y-auto p-2">
      <button v-if="selectedId === 0" type="button" aria-current="true" class="mb-1 w-full rounded-lg bg-primary-50 px-3 py-3 text-left text-sm font-medium text-primary-700 dark:bg-primary-950/40 dark:text-primary-300">{{ t('qualityAdmission.unsavedNew') }}</button>
      <button v-for="rule in rules" :key="rule.id" type="button" :data-testid="`admission-rule-${rule.id}`" :aria-current="selectedId === rule.id ? 'true' : undefined" :disabled="disabled" class="mb-1 block w-full rounded-lg px-3 py-3 text-left transition-colors" :class="selectedId === rule.id ? 'bg-primary-50 text-primary-800 dark:bg-primary-950/40 dark:text-primary-200' : 'hover:bg-gray-50 dark:hover:bg-dark-800'" @click="emit('select', rule.id)">
        <span class="flex items-start justify-between gap-2"><strong class="min-w-0 break-words text-sm font-medium">{{ rule.name || `#${rule.id}` }}</strong><span class="shrink-0 text-[10px]" :class="rule.enabled ? 'text-emerald-700 dark:text-emerald-400' : 'text-gray-500'">{{ t(rule.enabled ? 'qualityAdmission.enabledState' : 'qualityAdmission.disabledState') }}</span></span>
        <span class="mt-2 block break-words text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ groupName(rule.source_group_id) }} → {{ groupName(rule.target_group_id) }}</span>
        <span class="mt-1 block break-words text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t('qualityAdmission.failureLabel') }}{{ rule.failure_mode === 'original' ? t('qualityAdmission.failureOriginalShort') : groupName(rule.failure_group_id) }}</span>
        <span class="mt-2 block text-[11px] text-gray-500 dark:text-gray-400">{{ t('qualityAdmission.ruleThresholds', { passes: rule.required_passes, capacity: rule.max_members }) }}</span>
        <span class="mt-1 block text-[11px]" :class="rule.continuous_check_enabled ? 'text-cyan-700 dark:text-cyan-300' : 'text-gray-500 dark:text-gray-400'">
          {{ rule.continuous_check_enabled ? t('qualityAdmission.continuous.cardEnabled', { interval: rule.continuous_check_interval_seconds }) : t('qualityAdmission.continuous.cardDisabled') }}
        </span>
        <span v-if="!rule.source_group_id" class="mt-2 block text-xs text-amber-700 dark:text-amber-300">{{ t('qualityAdmission.needsRouting') }}</span>
      </button>
      <p v-if="!rules.length && selectedId !== 0" class="px-3 py-6 text-sm leading-relaxed text-gray-500 dark:text-gray-400">{{ t(loading ? 'qualityAdmission.loading' : 'qualityAdmission.noRules') }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QualityAdmissionPolicy } from '@/api/admin/qualityAdmission'
import type { AdminGroup } from '@/types'

const props = defineProps<{ rules: QualityAdmissionPolicy[]; groups: AdminGroup[]; selectedId: number | null; disabled: boolean; loading: boolean; canCreate: boolean }>()
const emit = defineEmits<{ select: [id: number]; create: [] }>()
const { t } = useI18n()
const names = computed(() => Object.fromEntries(props.groups.map(group => [group.id, group.name])))
function groupName(id: number) { return id ? `${names.value[id] || t('qualityAdmission.unknownGroup')} #${id}` : t('qualityAdmission.notConfigured') }
</script>
