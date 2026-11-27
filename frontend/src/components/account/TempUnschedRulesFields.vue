<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { TempUnschedulableRule } from '@/types'

defineProps<{ disabled?: boolean }>()
const model = defineModel<{enabled: boolean; rules: TempUnschedulableRule[]}>({required: true})
const { t } = useI18n()
const add = () => { model.value.rules.push({error_code: 503, keywords: ['overloaded'], duration_minutes: 5, description: '', scope: 'model'}) }
</script>

<template>
  <div class="space-y-3">
    <label class="flex items-center gap-2 text-sm"><input v-model="model.enabled" type="checkbox" :disabled="disabled" data-testid="temp-rules-enabled" />{{ t('admin.accounts.errorRules.enabled') }}</label>
    <div v-for="(rule, index) in model.rules" :key="index" class="grid grid-cols-2 gap-2 rounded-lg border p-3 dark:border-dark-600">
      <label class="text-xs">{{ t('admin.accounts.errorRules.status') }}<input v-model.number="rule.error_code" type="number" min="400" max="599" class="input" :disabled="disabled" /></label>
      <label class="text-xs">{{ t('admin.accounts.errorRules.minutes') }}<input v-model.number="rule.duration_minutes" type="number" min="1" max="1440" class="input" :disabled="disabled" /></label>
      <label class="col-span-2 text-xs">{{ t('admin.accounts.errorRules.keywords') }}<input :value="rule.keywords.join(', ')" class="input" :disabled="disabled" @input="rule.keywords = ($event.target as HTMLInputElement).value.split(',').map(x => x.trim()).filter(Boolean)" /></label>
      <label class="col-span-2 text-xs">{{ t('admin.accounts.errorRulesDescription') }}<input v-model="rule.description" class="input" :disabled="disabled" /></label>
      <label class="text-xs">{{ t('admin.accounts.errorRules.scope') }}<select v-model="rule.scope" class="input" :disabled="disabled"><option value="">{{ t('admin.accounts.errorRules.auto') }}</option><option value="model">{{ t('admin.accounts.errorRules.model') }}</option><option value="account">{{ t('admin.accounts.errorRules.account') }}</option></select></label>
      <label class="text-xs">{{ t('admin.accounts.tempUnschedulable.streamTiming') }}<select v-model="rule.stream_timing" class="input" :disabled="disabled" data-testid="temp-rules-stream"><option :value="undefined">{{ t('admin.accounts.errorRules.auto') }}</option><option value="before_stream">{{ t('admin.accounts.tempUnschedulable.streamTimingBefore') }}</option><option value="after_stream">{{ t('admin.accounts.tempUnschedulable.streamTimingAfter') }}</option></select></label>
      <label class="text-xs">{{ t('admin.accounts.tempUnschedulable.triggerCount') }}<input v-model.number="rule.trigger_count" type="number" min="1" max="1000" class="input" :disabled="disabled" data-testid="temp-rules-count" /></label>
      <label class="text-xs">{{ t('admin.accounts.tempUnschedulable.triggerWindowMinutes') }}<input v-model.number="rule.trigger_window_minutes" type="number" min="1" max="10080" class="input" :disabled="disabled" data-testid="temp-rules-window" /></label>
      <button type="button" class="btn btn-secondary self-end" :disabled="disabled" @click="model.rules.splice(index, 1)">{{ t('common.delete') }}</button>
    </div>
    <button type="button" class="btn btn-secondary" :disabled="disabled || model.rules.length >= 100" @click="add">{{ t('admin.accounts.errorRules.add') }}</button>
  </div>
</template>
