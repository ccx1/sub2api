<template>
  <fieldset :disabled="disabled" class="admission-fields min-w-0 space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h3 class="text-base font-semibold">{{ t('qualityAdmission.policy') }}</h3>
      <label class="flex items-center gap-2 text-sm font-medium"><input :checked="modelValue.enabled" type="checkbox" data-testid="admission-enabled" @change="change('enabled', checked($event))" />{{ t('qualityAdmission.enabled') }}</label>
    </div>
    <QualityAdmissionRoutingFields :model-value="modelValue" :groups="groups" @update:model-value="emit('update:modelValue', $event)" />
    <div class="grid gap-4 md:grid-cols-2">
      <label v-for="field in admissionNumericFields" :key="field.key" class="space-y-1.5"><span>{{ t(`qualityAdmission.fields.${field.key}`) }}</span>
        <input :value="modelValue[field.key]" type="number" :min="field.min" :max="field.max" step="1" :data-testid="`admission-${field.key}`" class="input" @input="change(field.key, numeric($event))" />
        <small>{{ t('qualityAdmission.range', { min: field.min, max: field.max }) }}</small>
      </label>
    </div>
    <p class="hint">{{ t('qualityAdmission.capacityHint') }}</p>
    <fieldset class="space-y-3 border-y border-gray-200 py-5 dark:border-dark-700">
      <legend class="mb-1 text-base font-semibold">{{ t('qualityAdmission.continuous.title') }}</legend>
      <label class="flex items-start gap-2 text-sm font-medium">
        <input :checked="modelValue.continuous_check_enabled" type="checkbox" data-testid="admission-continuous-check" @change="change('continuous_check_enabled', checked($event))" />
        <span>{{ t('qualityAdmission.continuous.enabled') }}<small class="mt-1">{{ t('qualityAdmission.continuous.enabledHint') }}</small></span>
      </label>
      <div v-if="modelValue.continuous_check_enabled" class="grid gap-4 md:grid-cols-2">
        <label v-for="field in continuousAdmissionNumericFields" :key="field.key" class="space-y-1.5"><span>{{ t(`qualityAdmission.fields.${field.key}`) }}</span>
          <input :value="modelValue[field.key]" type="number" :min="field.min" :max="field.max" step="1" :data-testid="`admission-${field.key}`" class="input" @input="change(field.key, numeric($event))" />
          <small>{{ t('qualityAdmission.range', { min: field.min, max: field.max }) }}<template v-if="field.key === 'continuous_max_attempts'"> · {{ t('qualityAdmission.continuous.unlimitedHint') }}</template></small>
        </label>
      </div>
      <p class="hint">{{ t('qualityAdmission.continuous.behaviorHint') }}</p>
    </fieldset>
    <fieldset class="space-y-2.5"><legend class="mb-2 text-sm font-medium">{{ t('qualityAdmission.mode') }}</legend>
      <label v-for="mode in ['append', 'replace'] as const" :key="mode" class="flex cursor-pointer items-start gap-3 rounded-lg border p-3" :class="modelValue.membership_mode === mode ? 'border-primary-400 bg-primary-50/40 dark:border-primary-600 dark:bg-primary-950/20' : 'border-gray-200 dark:border-dark-700'">
        <input type="radio" name="admission-membership" :value="mode" :checked="modelValue.membership_mode === mode" :data-testid="`admission-${mode}`" class="mt-0.5" @change="change('membership_mode', mode)" />
        <span class="min-w-0"><span class="block font-medium">{{ t(`qualityAdmission.${mode}`) }}</span><small class="mt-1">{{ t(`qualityAdmission.${mode}Hint`) }}</small></span>
      </label>
    </fieldset>
    <div class="border-t border-gray-200 pt-5 dark:border-dark-700">
      <h3 class="mb-4 text-base font-semibold">{{ t('qualityAdmission.test') }}</h3>
      <div class="grid gap-4 md:grid-cols-2">
        <label class="space-y-1.5"><span>{{ t('qualityAdmission.model') }}</span><input :value="modelValue.model_id" list="admission-test-models" maxlength="100" class="input" data-testid="admission-model" @input="change('model_id', value($event))" /><small>{{ t('qualityAdmission.modelHint') }}</small></label>
        <label class="space-y-1.5"><span>{{ t('qualityAdmission.effort') }}</span><select :value="modelValue.reasoning_effort" class="input" @change="change('reasoning_effort', value($event))"><option v-for="effort in ['minimal', 'low', 'medium', 'high', 'xhigh']" :key="effort" :value="effort">{{ effort }}</option></select></label>
        <label class="space-y-1.5 md:col-span-2"><span>{{ t('qualityAdmission.prompt') }}</span><textarea :value="modelValue.prompt" rows="4" maxlength="32000" class="input" data-testid="admission-prompt" @input="change('prompt', value($event))" /></label>
        <label class="space-y-1.5 md:col-span-2"><span>{{ t('qualityAdmission.expected') }}</span><textarea :value="modelValue.expected_answer" rows="2" maxlength="4000" class="input" data-testid="admission-expected" @input="change('expected_answer', value($event))" /></label>
      </div>
      <datalist id="admission-test-models"><option v-for="model in models" :key="model" :value="model" /></datalist>
      <p class="hint mt-3">{{ t('qualityAdmission.nativeProbe') }}</p>
    </div>
    <div class="border-t border-gray-200 pt-5 dark:border-dark-700">
      <h3 class="mb-1 text-base font-semibold">{{ t('qualityAdmission.judge') }}</h3><p class="hint mb-4">{{ t('qualityAdmission.judgeHint') }}</p>
      <div class="grid gap-4 md:grid-cols-2">
        <label class="space-y-1.5"><span>{{ t('qualityAdmission.judgeGroup') }}</span>
          <select :value="modelValue.judge?.group_id || 0" class="input" data-testid="admission-judge-group" @change="changeJudge('group_id', numeric($event))">
            <option :value="0">{{ t('qualityAdmission.selectGroup') }}</option>
            <option v-if="modelValue.judge?.group_id && !activeGroups.some(g => g.id === modelValue.judge?.group_id)" :value="modelValue.judge.group_id" disabled>{{ t('qualityAdmission.unavailableGroup', { id: modelValue.judge.group_id }) }}</option>
            <option v-for="group in activeGroups" :key="group.id" :value="group.id">{{ group.name }} #{{ group.id }}</option>
          </select>
        </label>
        <label class="space-y-1.5"><span>{{ t('qualityAdmission.judgeModel') }}</span><input :value="modelValue.judge?.model_id || ''" list="admission-judge-models" maxlength="100" class="input" data-testid="admission-judge-model" @input="changeJudge('model_id', value($event))" /><small>{{ t('qualityAdmission.modelHint') }}</small></label>
        <label class="space-y-1.5 md:col-span-2"><span>{{ t('qualityAdmission.judgePrompt') }}</span><textarea :value="modelValue.judge?.prompt ?? t('qualityOps.defaultJudgePrompt')" rows="3" maxlength="16000" class="input" data-testid="admission-judge-prompt" @input="changeJudge('prompt', value($event))" /></label>
      </div>
      <datalist id="admission-judge-models"><option v-for="model in judgeModels" :key="model" :value="model" /></datalist>
    </div>
    <p class="hint">{{ t('qualityAdmission.criteriaHint') }}</p><p class="hint">{{ t('qualityAdmission.pauseHint') }}</p>
  </fieldset>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { admissionNumericFields, continuousAdmissionNumericFields, type QualityAdmissionPolicy } from '@/api/admin/qualityAdmission'
import type { AdminGroup, QualityJudgeConfig } from '@/types'
import QualityAdmissionRoutingFields from './QualityAdmissionRoutingFields.vue'

const props = defineProps<{ modelValue: QualityAdmissionPolicy; disabled: boolean; groups: AdminGroup[]; models: string[]; judgeModels: string[] }>()
const emit = defineEmits<{ 'update:modelValue': [value: QualityAdmissionPolicy] }>()
const { t } = useI18n()
const activeGroups = computed(() => props.groups.filter(group => group.status === 'active'))
const value = (event: Event) => (event.target as HTMLInputElement).value
const numeric = (event: Event) => Number(value(event))
const checked = (event: Event) => (event.target as HTMLInputElement).checked
function change<K extends keyof QualityAdmissionPolicy>(key: K, next: QualityAdmissionPolicy[K]) {
  emit('update:modelValue', { ...props.modelValue, [key]: next })
}
function changeJudge<K extends keyof QualityJudgeConfig>(key: K, next: QualityJudgeConfig[K]) {
  change('judge', { group_id: 0, model_id: '', prompt: t('qualityOps.defaultJudgePrompt'), ...props.modelValue.judge, [key]: next })
}
</script>

<style scoped>
.admission-fields label { @apply min-w-0 text-sm; }
.admission-fields .input { @apply w-full min-w-0; }
.admission-fields small, .hint { @apply block text-xs leading-relaxed text-gray-500 dark:text-gray-400; }
.admission-fields input[type=radio], .admission-fields input[type=checkbox] { @apply h-4 w-4 shrink-0 accent-primary-600; }
</style>
