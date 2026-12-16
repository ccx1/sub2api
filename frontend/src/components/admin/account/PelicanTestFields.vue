<template>
  <div class="space-y-3">
    <label class="block text-xs">{{ t('admin.accounts.pelicanTest.question') }}</label>
    <Select :model-value="modelValue.question_kind || 'pelican'" :options="questionOptions" @update:model-value="selectQuestion" />
    <template v-if="!modelValue.question_kind || modelValue.question_kind === 'pelican'">
      <label class="block text-xs">{{ t('pelicanQuestionBank.mode') }}</label>
      <Select :model-value="modelValue.prompt_mode || 'custom'" :options="promptModes" data-test="pelican-prompt-mode" @update:model-value="selectMode" />
      <p v-if="modelValue.prompt_mode === 'random'" class="input-hint">{{ t('pelicanQuestionBank.roundHint') }}</p>
    </template>
    <TextArea v-if="modelValue.prompt_mode !== 'random'" :model-value="modelValue.prompt" :label="t('admin.accounts.pelicanTest.promptLabel')" :rows="3" @update:model-value="update('prompt', $event)" />
    <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div>
        <label class="mb-1 block text-xs text-gray-600 dark:text-gray-400">{{ t('admin.accounts.pelicanTest.reasoning') }}</label>
        <Select :model-value="modelValue.reasoning_effort" :options="reasoningOptions" @update:model-value="update('reasoning_effort', $event)" />
      </div>
      <Input :model-value="String(modelValue.parallel_count)" type="number" :label="t('admin.accounts.pelicanTest.parallel')" :hint="t('admin.accounts.pelicanTest.parallelHint')" @update:model-value="update('parallel_count', Number($event))" />
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { questionPrompt } from '@/utils/intelligenceTest'
import { useI18n } from 'vue-i18n'
import Input from '@/components/common/Input.vue'
import Select from '@/components/common/Select.vue'
import TextArea from '@/components/common/TextArea.vue'
import type { PelicanTestConfig } from '@/types'
const props = defineProps<{ modelValue: PelicanTestConfig }>()
const emit = defineEmits<{ 'update:modelValue': [value: PelicanTestConfig] }>()
const { t } = useI18n()
const reasoningOptions = computed(() => ['low', 'medium', 'high'].map(value => ({ value, label: t(`admin.accounts.pelicanTest.reasoning${value[0].toUpperCase()}${value.slice(1)}`) })))
const questionOptions = computed(() => ['candy', 'pelican'].map(value => ({ value, label: t(`admin.accounts.pelicanTest.${value}Question`) })))
const promptModes = computed(() => [{ value: 'custom', label: t('pelicanQuestionBank.customMode') }, { value: 'random', label: t('pelicanQuestionBank.randomMode') }])
function selectQuestion(value: string | number | boolean | null) {
  if (value !== 'candy' && value !== 'pelican') return
  emit('update:modelValue', { ...props.modelValue, question_kind: value, prompt_mode: 'custom', prompt: questionPrompt(value), pelican_question: undefined, actual_prompt: undefined })
}
function selectMode(value: string | number | boolean | null) {
  if (value !== 'custom' && value !== 'random') return
  emit('update:modelValue', { ...props.modelValue, prompt_mode: value, prompt: value === 'random' ? '' : questionPrompt('pelican'), pelican_question: undefined, actual_prompt: undefined })
}
function update(key: keyof PelicanTestConfig, value: string | number | boolean | null) {
  emit('update:modelValue', { ...props.modelValue, [key]: value })
}
</script>
