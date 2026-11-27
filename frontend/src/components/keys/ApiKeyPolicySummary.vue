<template>
  <div v-if="hasPolicy" class="mt-1 space-y-1 text-xs text-amber-700 dark:text-amber-300" data-test="key-policy-summary">
    <div v-for="[source, target] in mappings" :key="source" class="break-all">{{ source }} → {{ target }}</div>
    <div v-if="apiKey.reasoning_effort">{{ t('apiKeyModelPolicy.reasoningEffort') }}: {{ apiKey.reasoning_effort }}</div>
    <div v-if="apiKey.context_token_limit">{{ t('apiKeyModelPolicy.contextTokenLimit') }}: {{ apiKey.context_token_limit }}</div>
    <div v-else-if="apiKey.allow_long_context === false">{{ t('apiKeyModelPolicy.longContextDisabled') }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ApiKey } from '@/types'
const props = defineProps<{ apiKey: ApiKey }>()
const { t } = useI18n()
const mappings = computed(() => Object.entries(props.apiKey.model_mapping ?? {}))
const hasPolicy = computed(() => mappings.value.length > 0 || props.apiKey.reasoning_effort || props.apiKey.context_token_limit || props.apiKey.allow_long_context === false)
</script>
