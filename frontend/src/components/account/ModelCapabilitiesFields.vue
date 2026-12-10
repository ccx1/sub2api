<template>
  <fieldset v-if="allowImage || allowReasoning || sessionAllowed" :disabled="disabled" class="min-w-0 space-y-3">
    <legend class="input-label">{{ t('admin.accounts.modelCapabilities.title') }}</legend>
    <div v-if="allowImage" class="space-y-2">
      <label class="flex items-center gap-2 text-sm">
        <input v-model="imageConfigured" type="checkbox" data-testid="model-image-participate" />
        {{ t('admin.accounts.modelCapabilities.imageModels') }}
      </label>
      <textarea v-if="imageConfigured" :value="imageText" class="input min-h-20" data-testid="model-image-models"
        :aria-label="t('admin.accounts.modelCapabilities.imageModels')" @input="updateModels" />
      <p class="input-hint">{{ t('admin.accounts.modelCapabilities.imageHint') }}</p>
    </div>
    <label v-if="allowReasoning" class="block">
      <span class="input-label">{{ t('admin.accounts.modelCapabilities.reasoningContent') }}</span>
      <select v-model="reasoningMode" class="input" data-testid="model-reasoning-content" :disabled="disabled || reasoningDisabled">
        <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
        <option value="enabled">{{ t('common.enabled') }}</option>
        <option value="disabled">{{ t('common.disabled') }}</option>
      </select>
      <span class="input-hint">{{ t(reasoningDisabled ? 'admin.accounts.modelCapabilities.reasoningVMHint' : 'admin.accounts.modelCapabilities.reasoningHint') }}</span>
    </label>
    <label v-if="sessionAllowed" class="block">
      <span class="input-label">{{ t('admin.accounts.modelCapabilities.chatSessionID') }}</span>
      <select v-model="sessionMode" class="input" data-testid="model-chat-session-id" :disabled="disabled || reasoningDisabled">
        <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
        <option value="enabled">{{ t('common.enabled') }}</option>
        <option value="disabled">{{ t('common.disabled') }}</option>
      </select>
      <span class="input-hint">{{ t('admin.accounts.modelCapabilities.chatSessionIDHint') }}</span>
    </label>
  </fieldset>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { normalizeImageInputModels, type AccountModelCapabilitiesPatch } from '@/utils/accountModelCapabilities'

const props = withDefaults(defineProps<{
  modelValue: AccountModelCapabilitiesPatch
  allowImage?: boolean
  allowReasoning?: boolean
  allowSession?: boolean
  disabled?: boolean
  reasoningDisabled?: boolean
}>(), { allowImage: true, allowReasoning: true, allowSession: undefined, disabled: false, reasoningDisabled: false })
const emit = defineEmits<{ 'update:modelValue': [value: AccountModelCapabilitiesPatch] }>()
const { t } = useI18n()
const sessionAllowed = computed(() => props.allowSession ?? props.allowReasoning)
const sessionMode = computed({
  get: () => props.modelValue.openai_chat_session_id === undefined ? 'preserve'
    : props.modelValue.openai_chat_session_id ? 'enabled' : 'disabled',
  set: mode => {
    if (props.disabled || props.reasoningDisabled) return
    const next = { ...props.modelValue }
    if (mode === 'preserve') delete next.openai_chat_session_id
    else next.openai_chat_session_id = mode === 'enabled'
    emit('update:modelValue', next)
  }
})
const imageText = ref('')
watch(() => props.modelValue.image_input_models, models => {
  if (JSON.stringify(normalizeImageInputModels(imageText.value)) !== JSON.stringify(models ?? [])) {
    imageText.value = (models ?? []).join('\n')
  }
}, { immediate: true })
const imageConfigured = computed({
  get: () => props.modelValue.image_input_models !== undefined,
  set: enabled => {
    if (props.disabled) return
    const next = { ...props.modelValue }
    if (enabled) next.image_input_models = normalizeImageInputModels(imageText.value)
    else { delete next.image_input_models; imageText.value = '' }
    emit('update:modelValue', next)
  }
})
const reasoningMode = computed({
  get: () => props.modelValue.openai_chat_reasoning_content === undefined ? 'preserve'
    : props.modelValue.openai_chat_reasoning_content ? 'enabled' : 'disabled',
  set: mode => {
    if (props.disabled || props.reasoningDisabled) return
    const next = { ...props.modelValue }
    if (mode === 'preserve') delete next.openai_chat_reasoning_content
    else next.openai_chat_reasoning_content = mode === 'enabled'
    emit('update:modelValue', next)
  }
})
function updateModels(event: Event) {
  if (props.disabled) return
  imageText.value = (event.target as HTMLTextAreaElement).value
  emit('update:modelValue', { ...props.modelValue, image_input_models: normalizeImageInputModels(imageText.value) })
}
</script>
