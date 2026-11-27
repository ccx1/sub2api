<template>
  <fieldset :disabled="disabled" class="min-w-0 space-y-2" data-testid="qwen-video-settings">
    <legend class="input-label">{{ t('admin.accounts.qwenVideo.title') }}</legend>
    <p class="input-hint">{{ t('admin.accounts.qwenVideo.description') }}</p>
    <label class="block">
      <span class="input-label">{{ t('admin.accounts.qwenVideo.protocol') }}</span>
      <select v-model="protocol" class="input" data-testid="qwen-video-protocol">
        <option value="openai">{{ t('admin.accounts.qwenVideo.openai') }}</option>
        <option value="dashscope">{{ t('admin.accounts.qwenVideo.dashscope') }}</option>
        <option value="fixed_duration">{{ t('admin.accounts.qwenVideo.fixedDuration') }}</option>
      </select>
    </label>
    <p v-if="protocol === 'fixed_duration'" class="input-hint">{{ t('admin.accounts.qwenVideo.fixedDurationHint') }}</p>
  </fieldset>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{ modelValue?: string; disabled?: boolean }>(), { modelValue: 'openai' })
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const { t } = useI18n()
const protocol = computed({
  get: () => props.modelValue,
  set: value => {
    if (!props.disabled && ['openai', 'dashscope', 'fixed_duration'].includes(value)) emit('update:modelValue', value)
  }
})
</script>
