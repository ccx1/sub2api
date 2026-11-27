<template>
  <fieldset :disabled="disabled" class="min-w-0 space-y-3">
    <legend class="input-label">{{ t('admin.accounts.gatewayOptions.title') }}</legend>
    <label v-if="allowSearch" class="block">
      <span class="input-label">{{ t('admin.accounts.anthropic.webSearchEmulation') }}</span>
      <select v-model="searchMode" class="input" data-testid="gateway-search-mode">
        <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
        <option value="default">{{ t('admin.accounts.anthropic.webSearchDefault') }}</option>
        <option value="enabled">{{ t('admin.accounts.anthropic.webSearchEnabled') }}</option>
        <option value="disabled">{{ t('admin.accounts.anthropic.webSearchDisabled') }}</option>
      </select>
    </label>
    <label v-if="allowCache" class="block">
      <span class="input-label">{{ t('admin.accounts.explicitCacheUpstream') }}</span>
      <select v-model="cacheMode" class="input" data-testid="gateway-cache-mode">
        <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
        <option value="enabled">{{ t('admin.accounts.anthropic.webSearchEnabled') }}</option>
        <option value="disabled">{{ t('admin.accounts.anthropic.webSearchDisabled') }}</option>
      </select>
      <span class="input-hint">{{ t('admin.accounts.gatewayOptions.cacheHint') }}</span>
    </label>
    <label v-if="allowCache && modelValue.explicit_cache_upstream" class="block">
      <span class="input-label">{{ t('admin.accounts.explicitCacheUpstreamMaxTTL') }}</span>
      <input v-model.number="ttl" type="number" min="1" step="1" class="input" data-testid="gateway-cache-ttl" />
      <span class="input-hint">{{ t('admin.accounts.explicitCacheUpstreamMaxTTLHint') }}</span>
    </label>
  </fieldset>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AccountGatewayOptionsPatch, WebSearchEmulationMode } from '@/utils/accountGatewayOptions'

const props = withDefaults(defineProps<{
  modelValue: AccountGatewayOptionsPatch
  disabled?: boolean
  allowSearch?: boolean
  allowCache?: boolean
}>(), { disabled: false, allowSearch: true, allowCache: true })
const emit = defineEmits<{ 'update:modelValue': [value: AccountGatewayOptionsPatch] }>()
const { t } = useI18n()
const searchMode = computed({
  get: () => props.modelValue.web_search_emulation ?? 'preserve',
  set: value => {
    const next = { ...props.modelValue }
    if (value === 'preserve') delete next.web_search_emulation
    else next.web_search_emulation = value as WebSearchEmulationMode
    emit('update:modelValue', next)
  }
})
const cacheMode = computed({
  get: () => props.modelValue.explicit_cache_upstream === undefined ? 'preserve' : props.modelValue.explicit_cache_upstream ? 'enabled' : 'disabled',
  set: value => {
    const next = { ...props.modelValue }
    if (value === 'preserve') delete next.explicit_cache_upstream
    else next.explicit_cache_upstream = value === 'enabled'
    if (value !== 'enabled') delete next.explicit_cache_upstream_max_ttl_seconds
    emit('update:modelValue', next)
  }
})
const ttl = computed({
  get: () => props.modelValue.explicit_cache_upstream_max_ttl_seconds ?? '',
  set: value => emit('update:modelValue', { ...props.modelValue, explicit_cache_upstream_max_ttl_seconds: typeof value === 'number' && Number.isFinite(value) ? value : null })
})
</script>
