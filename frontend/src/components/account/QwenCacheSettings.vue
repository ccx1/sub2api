<template>
  <fieldset :disabled="disabled" class="min-w-0 space-y-3" data-testid="qwen-cache-settings">
    <legend class="input-label">{{ t('common.qwenCache.title') }}</legend>
    <label v-for="field in fields" :key="field.key" class="block">
      <span class="input-label">{{ t(field.label) }}</span>
      <select :value="mode(field.key)" class="input" :data-testid="field.testId" @change="update(field.key, ($event.target as HTMLSelectElement).value)">
        <option v-if="allowPreserve" value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
        <option value="enabled">{{ t('admin.accounts.anthropic.webSearchEnabled') }}</option>
        <option value="disabled">{{ t('admin.accounts.anthropic.webSearchDisabled') }}</option>
      </select>
      <span class="input-hint">{{ t(field.hint) }}</span>
    </label>
  </fieldset>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { QwenCacheOptions } from './qwenCacheSettings'

const props = withDefaults(defineProps<{ modelValue: QwenCacheOptions; allowPreserve?: boolean; disabled?: boolean }>(), { allowPreserve: false, disabled: false })
const emit = defineEmits<{ 'update:modelValue': [value: QwenCacheOptions] }>()
const { t } = useI18n()
const fields = [
  { key: 'qwen_session_cache_enabled', label: 'common.qwenCache.enable', hint: 'common.qwenCache.cacheHint', testId: 'qwen-session-cache' },
  { key: 'qwen_strict_session_affinity', label: 'common.qwenCache.strict', hint: 'common.qwenCache.strictHint', testId: 'qwen-strict-affinity' }
] as const
const mode = (key: keyof QwenCacheOptions) => props.modelValue[key] === undefined && props.allowPreserve ? 'preserve' : props.modelValue[key] ? 'enabled' : 'disabled'
const update = (key: keyof QwenCacheOptions, value: string) => {
  const next = { ...props.modelValue }
  if (value === 'preserve') delete next[key]
  else next[key] = value === 'enabled'
  emit('update:modelValue', next)
}
</script>
