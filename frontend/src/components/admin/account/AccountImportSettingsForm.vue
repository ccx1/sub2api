<template>
  <div class="space-y-5">
    <OAuthImportSchedulingFields v-model="settings" :disabled="disabled" />
    <section class="space-y-2">
      <select v-model="adoptedPlatform" class="input" data-testid="import-adopted-platform"><option v-for="platform in poolErrorGuardPlatforms" :key="platform" :value="platform">{{ platform }}</option></select>
      <AccountAdoptedOptions :model-value="importAdoptedOptions" :platform="adoptedPlatform" type="apikey" :pool-enabled="null" :disabled="disabled || execution.mode === 'vm2api'" @update:model-value="updateImportAdoptedOptions" />
    </section>
    <AccountExecutionSettings v-model="execution" :disabled="disabled" />
    <label class="flex items-center gap-2 text-sm">
      <input type="checkbox" :checked="settings.extra.codex_request_compression === true" :disabled="disabled"
        data-testid="import-codex-compression" @change="updateExtra({ codex_request_compression: ($event.target as HTMLInputElement).checked })" />
      {{ t('admin.accounts.openai.codexRequestCompression') }}
    </label>
    <ModelCapabilitiesFields v-model="modelCapabilities" :reasoning-disabled="execution.mode === 'vm2api'" :disabled="disabled" />
    <AccountSchedulingThresholdFields v-model="schedulingThreshold" :disabled="disabled" />
  <fieldset :disabled="disabled || execution.mode === 'vm2api'" class="min-w-0 space-y-5" data-testid="import-settings-fields">
    <section class="space-y-3 border-b border-gray-200 pb-4 dark:border-dark-600">
      <h3 class="input-label">{{ t('admin.accounts.quotaPatch.importTitle') }}</h3>
      <AccountQuotaPatchFields v-model="settings.extra" :disabled="disabled" />
    </section>
    <div class="grid gap-4 sm:grid-cols-2">
      <div class="flex items-center justify-between gap-3">
        <span id="import-default-protection" class="text-sm">{{ t('admin.accounts.dataImportProtection') }}</span>
        <Toggle v-model="settings.protection_enabled" :disabled="disabled" aria-labelledby="import-default-protection" />
      </div>
      <div class="flex items-center justify-between gap-3">
        <span id="import-default-ticket" class="text-sm">{{ t('admin.accounts.dataImportCodexTicket') }}</span>
        <Toggle v-model="settings.codex_ticket_enabled" :disabled="disabled" aria-labelledby="import-default-ticket" />
      </div>
      <div class="flex items-center justify-between gap-3">
        <span id="import-default-excel-bps" class="text-sm">{{ t('admin.accounts.dataImportExcelBPS') }}</span>
        <Toggle v-model="settings.excel_bps_enabled" :disabled="disabled" aria-labelledby="import-default-excel-bps" data-testid="import-settings-excel-bps" />
      </div>
    </div>
    <p class="input-hint">{{ t('admin.accountImportSettings.protectionHint') }}</p>
    <label class="block"><span class="input-label">{{ t('admin.accounts.requestTimezone') }}</span><input v-model="openaiRequestTimezone" class="input" placeholder="Asia/Shanghai" data-testid="import-request-timezone" :disabled="disabled" /><span class="input-hint">{{ t('admin.accounts.requestTimezoneHint') }}</span></label>
    <OpenAIUploadTimeoutSettings v-model="uploadTimeout" :disabled="disabled" />
    <OpenAIImageSizeTiersField v-model="imageSizeTiers" :disabled="disabled" test-id-prefix="import-image-size-tier" />
    <AccountGatewayOptionsFields v-model="gatewayOptions" :disabled="disabled" />
    <div class="space-y-3">
      <label class="block">
        <span class="input-label">{{ t('admin.accounts.headerOverride.title') }}</span>
        <select v-model="headerOverrideDefault" class="input" data-testid="import-header-override-mode" :disabled="disabled">
          <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
          <option value="enabled">{{ t('common.enabled') }}</option>
          <option value="disabled">{{ t('common.disabled') }}</option>
        </select>
      </label>
      <HeaderOverrideEditor v-if="headerOverrideDefault === 'enabled'" :rows="headerOverrideRows"
        @update:rows="headerOverrideRows = $event" />
    </div>
    <div class="space-y-3">
      <label class="flex items-center justify-between gap-3 text-sm">
        <span>{{ t('admin.accounts.upstreamBilling.autoProbe') }}</span>
        <Toggle v-model="upstreamBillingProbe" :disabled="disabled" data-testid="import-upstream-billing-probe"
          :aria-label="t('admin.accounts.upstreamBilling.autoProbe')" />
      </label>
      <label class="flex items-center justify-between gap-3 text-sm">
        <span>{{ t('admin.accounts.upstreamBilling.autoSyncGroup') }}</span>
        <Toggle v-model="upstreamGroupSync" :disabled="disabled" data-testid="import-upstream-group-sync"
          :aria-label="t('admin.accounts.upstreamBilling.autoSyncGroup')" />
      </label>
      <p class="input-hint">{{ t('admin.accounts.upstreamBilling.autoSyncGroupHint') }}</p>
    </div>
    <div class="space-y-3">
      <label class="block"><span class="input-label">{{ t('admin.accounts.openai.oauthPassthrough') }}</span>
        <select v-model="passthroughDefault" class="input" data-testid="import-openai-passthrough" :disabled="disabled">
          <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
          <option value="enabled">{{ t('common.enabled') }}</option><option value="disabled">{{ t('common.disabled') }}</option>
        </select>
      </label>
      <label class="block"><span class="input-label">{{ t('admin.accounts.openai.passthroughModelFilter') }}</span>
        <select v-model="passthroughFilterDefault" class="input" data-testid="import-openai-passthrough-model-filter" :disabled="disabled || passthroughDefault === 'disabled'">
          <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
          <option value="enabled">{{ t('common.enabled') }}</option><option value="disabled">{{ t('common.disabled') }}</option>
        </select>
        <span class="input-hint">{{ t('admin.accounts.openai.passthroughModelFilterDesc') }}</span>
      </label>
    </div>
    <label class="block">
      <span class="input-label">{{ t('admin.accounts.openai.ignoreDefaultServiceTierDowngrade') }}</span>
      <select v-model="ignoreDefaultTierDowngradeDefault" class="input" data-testid="import-openai-ignore-default-tier-downgrade" :disabled="disabled">
        <option value="preserve">{{ t('admin.accounts.gatewayOptions.preserve') }}</option>
        <option value="enabled">{{ t('common.enabled') }}</option>
        <option value="disabled">{{ t('common.disabled') }}</option>
      </select>
      <span class="input-hint">{{ t('admin.accounts.openai.ignoreDefaultServiceTierDowngradeDesc') }}</span>
    </label>
    <QwenCacheSettings v-model="qwenCacheOptions" allow-preserve :disabled="disabled" />
    <OpenAIRPMSettings v-model="openAIRPMLimit" :disabled="disabled" />
    <label class="flex items-center gap-2 text-sm"><input v-model="errorRulesConfigured" type="checkbox" :disabled="disabled" data-testid="import-error-rules-configured" />{{ t('admin.accounts.errorRules.defaults') }}</label>
    <TempUnschedRulesFields v-if="errorRulesConfigured" v-model="errorRules" :disabled="disabled" />
    <label class="flex items-center gap-2 text-sm"><input v-model="anthropicStripIdentity" type="checkbox" :disabled="disabled" data-testid="import-strip-identity" />{{ t('admin.accounts.anthropic.stripClaudeCodeIdentity') }}</label>
    <p class="input-hint">{{ t('admin.accounts.anthropic.stripClaudeCodeIdentityDesc') }}</p>
    <p class="input-hint">{{ t('admin.accounts.excelGrant.batchHint') }}</p>
    <p class="input-hint">{{ t('admin.accountImportSettings.excelBPSHint') }}</p>
    <div class="space-y-3">
      <label class="flex items-center gap-2 text-sm">
        <input v-model="prismBrowserEnabled" type="checkbox" data-testid="import-settings-prism-toggle" :disabled="disabled" />
        <span>{{ t('admin.accounts.openai.prismBrowser') }}</span>
      </label>
      <PrismBrowserOptionsFields v-if="prismBrowserEnabled" v-model="prismBrowserOptions" :disabled="disabled" test-id-prefix="import-settings-prism" />
    </div>
    <ExcelBPSOptionsFields v-if="settings.excel_bps_enabled" v-model="excelBPSOptions" :disabled="disabled" test-id-prefix="import-settings-excel-bps" allow-group-move :groups="groups"
      class="rounded-lg border border-gray-200 p-3 dark:border-dark-700" />
    <label class="block">
      <span class="input-label">{{ t('admin.accountImportSettings.proxyMode') }}</span>
      <select v-model="settings.proxy_mode" class="input w-full" data-testid="import-settings-proxy-mode" :disabled="disabled">
        <option v-for="mode in proxyModes" :key="mode" :value="mode">{{ t(`admin.accountImportSettings.proxyModes.${mode}`) }}</option>
      </select>
    </label>
    <ProxySelector v-if="settings.proxy_mode === 'fixed'" v-model="settings.proxy_id" :proxies="availableProxies" :allow-direct="false" :disabled="disabled" :aria-label="t('admin.accountImportSettings.proxyMode')" />
    <RandomProxySettings v-if="settings.proxy_mode === 'random'" v-model:enabled="randomEnabled" v-model:scope="randomScope" v-model:ids="randomIds" v-model:group-id="randomGroupId" v-model:group-error="groupError" v-model:policy="randomPolicy" v-model:region-fallback="randomRegionFallback" v-model:max-reuse-minutes="randomReuseMinutes" :proxies="proxies" :disabled="disabled" :region-country="regionCountry" />
    <div class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700">
      <label class="flex items-center gap-2 text-sm">
        <input v-model="regionConfigured" type="checkbox" data-testid="import-settings-region-configured" :disabled="disabled" />
        {{ t('admin.accountImportSettings.regionConfigured') }}
      </label>
      <p v-if="!regionConfigured" class="input-hint">{{ t('admin.accountImportSettings.regionPreserveHint') }}</p>
      <p v-else-if="region.mode === 'billing'" class="input-hint">{{ t('admin.accountImportSettings.regionFallbackHint') }}</p>
      <label v-if="regionConfigured && region.mode === 'billing'" class="block">
        <span class="input-label">{{ t('admin.accountImportSettings.regionFallbackCountry') }}</span>
        <select v-model="regionFallbackCountry" class="input w-full" data-testid="import-settings-region-fallback-country" :disabled="disabled">
          <option value="">{{ t('admin.accountImportSettings.regionFallbackCountryOptional') }}</option>
          <option v-for="country in fallbackCountries" :key="country" :value="country">{{ country }}</option>
        </select>
      </label>
      <AccountProxyRegionSettings v-model="region" :proxies="proxies" :proxy-id="settings.proxy_mode === 'fixed' ? settings.proxy_id : undefined" :random-enabled="randomEnabled" :empty-pool-policy="randomPolicy" billing-pending :disabled="disabled" />
    </div>
    <div class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-700">
      <label class="flex items-center gap-2 text-sm">
        <input v-model="ticketConfigured" type="checkbox" data-testid="import-settings-ticket-configured" :disabled="disabled" />
        {{ t('admin.accountImportSettings.ticketConfigured') }}
      </label>
      <p class="input-hint">{{ t('admin.accountImportSettings.ticketHint') }}</p>
      <CodexTicketProxySettings v-if="ticketConfigured" v-model="ticket" :proxies="proxies" :region-enabled="regionConfigured && region.mode !== 'off'" :region-country="regionCountry" :disabled="disabled" />
    </div>
  </fieldset>
  </div>
</template>

<script setup lang="ts">
import { costGuardConfigValid } from '@/utils/upstreamCostGuard'
import type { CostGuardConfig } from '@/api/admin/costGuard'
import AccountExecutionSettings from '@/components/account/AccountExecutionSettings.vue'
import AccountSchedulingThresholdFields from '@/components/account/AccountSchedulingThresholdFields.vue'
import OAuthImportSchedulingFields from './OAuthImportSchedulingFields.vue'
import AccountAdoptedOptions from '@/components/account/AccountAdoptedOptions.vue'
import ModelCapabilitiesFields from '@/components/account/ModelCapabilitiesFields.vue'
import { readModelCapabilities } from '@/utils/accountModelCapabilities'
import { adoptedOptionsValidationError, applyAdoptedOptions, readAdoptedOptions } from '@/utils/accountAdoptedOptions'
import { poolErrorGuardPlatforms, readPoolErrorGuard, validPoolErrorGuard } from '@/utils/poolErrorGuard'
import AccountQuotaPatchFields from '@/components/account/AccountQuotaPatchFields.vue'
import { accountQuotaPatchError } from '@/utils/accountQuota'
import { executionExtra, executionSelectionError, type AccountExecutionSelection } from '@/utils/accountExecution'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Group, Proxy } from '@/types'
import type { AccountImportSettings } from '@/api/admin/accountImportSettings'
import HeaderOverrideEditor from '@/components/account/HeaderOverrideEditor.vue'
import { buildHeaderOverridesObject, splitHeaderOverridesObject, validateHeaderOverrideRows, type HeaderOverrideRow } from '@/components/account/credentialsBuilder'
import Toggle from '@/components/common/Toggle.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'
import RandomProxySettings from '@/components/account/RandomProxySettings.vue'
import AccountProxyRegionSettings from '@/components/account/AccountProxyRegionSettings.vue'
import OpenAIUploadTimeoutSettings from '@/components/account/OpenAIUploadTimeoutSettings.vue'
import OpenAIImageSizeTiersField from '@/components/account/OpenAIImageSizeTiersField.vue'
import AccountGatewayOptionsFields from '@/components/account/AccountGatewayOptionsFields.vue'
import { gatewayOptionsFromMaps, applyGatewayOptionsToMaps } from '@/utils/accountGatewayOptions'
import TempUnschedRulesFields from '@/components/account/TempUnschedRulesFields.vue'
import QwenCacheSettings from '@/components/account/QwenCacheSettings.vue'
import OpenAIRPMSettings from '@/components/account/OpenAIRPMSettings.vue'
import { applyQwenCacheSettings, readQwenCacheSettings, qwenCacheKeys } from '@/components/account/qwenCacheSettings'
import { applyOpenAIImageSizeTiersToExtra, readOpenAIImageSizeTiers, type OpenAIImageSizeTier } from '@/components/account/openaiImageSizeTiers'
import { OPENAI_UPLOAD_TIMEOUT_KEY, openAIUploadTimeoutError, readOpenAIUploadTimeout } from '@/utils/openaiHTTPBudget'
import { OPENAI_IGNORE_DEFAULT_SERVICE_TIER_DOWNGRADE_EXTRA_KEY } from '@/components/account/openaiServiceTierBilling'
import CodexTicketProxySettings from '@/components/account/CodexTicketProxySettings.vue'
import ExcelBPSOptionsFields from '@/components/account/ExcelBPSOptionsFields.vue'
import PrismBrowserOptionsFields from '@/components/account/PrismBrowserOptionsFields.vue'
import { normalizePrismBrowserOptions } from '@/utils/prismBrowserOptions'
import { normalizeExcelBPSOptions } from '@/utils/excelBPSOptions'
import { accountProxyRegionExtra, accountProxyRegionValidationError, BILLING_CURRENCY_COUNTRIES, filterProxiesByRegion, normalizeProxyRegionCountry, readAccountProxyRegion, resolveAccountProxyRegion } from '@/utils/accountProxyRegion'
import { codexTicketProxyExtra, codexTicketProxyValidationError, isAvailableCodexTicketProxy, readCodexTicketProxy } from '@/utils/codexTicketProxy'
import { isValidRandomProxyReuseMinutes, normalizeRandomProxyEmptyPoolPolicy, normalizeRandomProxyGroupId, normalizeRandomProxyPoolIds, normalizeRandomProxyPoolScope, normalizeRandomProxyRegionFallback, type RandomProxyRegionFallback } from '@/utils/randomProxy'

const props = withDefaults(defineProps<{ proxies: Proxy[]; groups?: Group[]; disabled?: boolean }>(), { groups: () => [] })
const settings = defineModel<AccountImportSettings>({ required: true })
const schedulingThreshold = computed({
  get: () => settings.value.credentials?.account_scheduling_threshold as number | null | undefined,
  set: value => {
    const credentials = { ...settings.value.credentials }
    if (value === undefined) delete credentials.account_scheduling_threshold
    else credentials.account_scheduling_threshold = value
    settings.value.credentials = credentials
  }
})
const modelCapabilities = computed({
  get: () => readModelCapabilities(settings.value.extra),
  set: patch => {
    const extra = { ...settings.value.extra }
    delete extra.image_input_models
    delete extra.openai_chat_reasoning_content
    delete extra.openai_chat_session_id
    settings.value.extra = { ...extra, ...patch }
  }
})
const adoptedPlatform = ref('anthropic')
const importAdoptedOptions = computed(() => readAdoptedOptions(settings.value.extra, settings.value.credentials))
function updateImportAdoptedOptions(options: Record<string, unknown>) {
  const extra = {...settings.value.extra}, credentials = {...settings.value.credentials}
  applyAdoptedOptions(adoptedPlatform.value, 'apikey', options, extra, credentials)
  settings.value.extra = extra; settings.value.credentials = credentials
}
const headerOverrideRows = ref<HeaderOverrideRow[]>([])
const headerOverrideDefault = computed({
  get: () => settings.value.credentials?.header_override_enabled === undefined ? 'preserve' :
    settings.value.credentials.header_override_enabled === true ? 'enabled' : 'disabled',
  set: mode => {
    const credentials = { ...settings.value.credentials }
    delete credentials.header_override_enabled
    delete credentials.header_overrides
    if (mode !== 'preserve') {
      credentials.header_override_enabled = mode === 'enabled'
      credentials.header_overrides = mode === 'enabled' ? buildHeaderOverridesObject(headerOverrideRows.value) : {}
    }
    settings.value.credentials = credentials
  }
})
// 只在加载另一份设置时回填，逐键输入不能因存储名归一化而替换行对象。
watch(() => settings.value, value => {
  const rows = splitHeaderOverridesObject(value.credentials?.header_overrides)
  if (JSON.stringify(rows) !== JSON.stringify(headerOverrideRows.value)) headerOverrideRows.value = rows
}, { immediate: true })
watch(headerOverrideRows, rows => {
  if (headerOverrideDefault.value !== 'enabled') return
  const headers = buildHeaderOverridesObject(rows)
  if (JSON.stringify(headers) !== JSON.stringify(settings.value.credentials?.header_overrides)) {
    settings.value.credentials = { ...settings.value.credentials, header_overrides: headers }
  }
}, { deep: true })
const openAIRPMLimit = computed({ get: () => settings.value.openai_rpm_limit ?? null, set: value => { settings.value.openai_rpm_limit = value } })
const validationError = defineModel<string | null>('validationError', { default: null })
const { t } = useI18n()
const upstreamBillingProbe = computed({
  get: () => settings.value.upstream_billing_probe_enabled === true,
  set: enabled => {
    settings.value.upstream_billing_probe_enabled = enabled
    if (!enabled) settings.value.upstream_billing_group_sync_enabled = false
  }
})
const upstreamGroupSync = computed({
  get: () => upstreamBillingProbe.value && settings.value.upstream_billing_group_sync_enabled === true,
  set: enabled => {
    settings.value.upstream_billing_group_sync_enabled = enabled
    if (enabled) settings.value.upstream_billing_probe_enabled = true
  }
})
const execution = computed<AccountExecutionSelection>({
  get: () => ({ mode: settings.value.execution_mode || 'local', connectionId: settings.value.vm2api_connection_id || '' }),
  set: value => {
    settings.value.execution_mode = value.mode === 'vm2api' ? 'vm2api' : 'local'
    settings.value.vm2api_connection_id = value.connectionId
  }
})
watch(() => settings.value.execution_mode, mode => {
  if (mode !== 'vm2api') return
  settings.value.codex_ticket_enabled = false
  settings.value.protection_enabled = false
  settings.value.excel_bps_enabled = false
  settings.value.upstream_billing_probe_enabled = false
  settings.value.upstream_billing_group_sync_enabled = false
  const extra = executionExtra(settings.value.extra, execution.value) || {}
  for (const key of ['execution_mode', 'vm2api_connection_id', 'codex_ticket_enabled', 'openai_codex_ticket_enabled', 'openai_excel_bps', 'anti_degradation', 'protection_scope', 'proxy_mode', 'tls_fingerprint_enabled']) delete extra[key]
  settings.value.extra = extra
  settings.value.proxy_mode = 'preserve'; settings.value.proxy_id = null
}, { immediate: true })
const proxyModes = ['preserve', 'direct', 'fixed', 'random'] as const
const groupError = ref<string | null>(null)
const updateExtra = (patch: Record<string, unknown>) => { settings.value.extra = { ...settings.value.extra, ...patch } }
function importBooleanDefault(key: string) {
  return computed({
    get: () => settings.value.extra[key] === undefined ? 'preserve' : settings.value.extra[key] ? 'enabled' : 'disabled',
    set: value => {
      const extra = { ...settings.value.extra }
      if (value === 'preserve') delete extra[key]
      else extra[key] = value === 'enabled'
      if (key === 'openai_passthrough' && value === 'disabled') extra.openai_passthrough_model_filter = false
      settings.value.extra = extra
    }
  })
}
const passthroughDefault = importBooleanDefault('openai_passthrough')
const passthroughFilterDefault = importBooleanDefault('openai_passthrough_model_filter')
const ignoreDefaultTierDowngradeDefault = importBooleanDefault(OPENAI_IGNORE_DEFAULT_SERVICE_TIER_DOWNGRADE_EXTRA_KEY)
const anthropicStripIdentity = computed({
  get: () => settings.value.extra.anthropic_strip_claude_code_identity === true,
  set: value => updateExtra({ anthropic_strip_claude_code_identity: value })
})
const uploadTimeout = computed({
  get: () => readOpenAIUploadTimeout(settings.value.extra),
  set: value => {
    const extra = { ...settings.value.extra }
    if (value === null) delete extra[OPENAI_UPLOAD_TIMEOUT_KEY]
    else extra[OPENAI_UPLOAD_TIMEOUT_KEY] = value
    settings.value.extra = extra
  }
})
const errorRulesConfigured = computed({get: () => settings.value.error_rules != null, set: value => { settings.value.error_rules = value ? {enabled: false, rules: []} : null }})
const qwenCacheOptions = computed({
  get: () => readQwenCacheSettings(settings.value.credentials, true),
  set: value => {
    const credentials = { ...settings.value.credentials }
    for (const key of qwenCacheKeys) delete credentials[key]
    applyQwenCacheSettings(credentials, value)
    settings.value.credentials = credentials
  }
})
const errorRules = computed({get: () => settings.value.error_rules ?? {enabled: false, rules: []}, set: value => {settings.value.error_rules = value}})
const gatewayOptions = computed({
  get: () => gatewayOptionsFromMaps(settings.value.extra, settings.value.credentials),
  set: value => {
    const extra = { ...settings.value.extra }
    const credentials = { ...settings.value.credentials }
    delete extra.web_search_emulation
    delete credentials.explicit_cache_upstream
    delete credentials.explicit_cache_upstream_max_ttl_seconds
    applyGatewayOptionsToMaps(value, extra, credentials)
    settings.value.extra = extra
    settings.value.credentials = credentials
  }
})
const imageSizeTiers = computed<OpenAIImageSizeTier[]>({
  get: () => readOpenAIImageSizeTiers(settings.value.extra),
  set: value => {
    const extra = { ...settings.value.extra }
    applyOpenAIImageSizeTiersToExtra(extra, value)
    settings.value.extra = extra
  }
})
const openaiRequestTimezone = computed({
  get: () => typeof settings.value.extra.openai_request_timezone === 'string' ? settings.value.extra.openai_request_timezone : '',
  set: value => updateExtra({ openai_request_timezone: value.trim() })
})
const prismBrowserEnabled = computed({
  get: () => settings.value.extra.openai_prism_browser === true,
  set: value => updateExtra({ openai_prism_browser: value, openai_prism_browser_models: value ? prismBrowserOptions.value.models : [] })
})
const prismBrowserOptions = computed({
  get: () => normalizePrismBrowserOptions({ models: settings.value.extra.openai_prism_browser_models as string[] | undefined }),
  set: value => updateExtra({ openai_prism_browser_models: normalizePrismBrowserOptions(value).models })
})
function clearExtra(prefix: string) {
  const extra = { ...settings.value.extra }
  for (const key of Object.keys(extra)) if (key.startsWith(prefix)) delete extra[key]
  settings.value.extra = extra
}
const excelBPSOptions = computed({
  get: () => normalizeExcelBPSOptions(settings.value.excel_bps_options),
  set: value => { settings.value.excel_bps_options = value }
})
const randomEnabled = computed({
  get: () => settings.value.proxy_mode === 'random',
  set: value => { if (!props.disabled) settings.value.proxy_mode = value ? 'random' : 'preserve' }
})
const randomScope = computed({
  get: () => normalizeRandomProxyPoolScope(settings.value.extra.random_proxy_pool_scope),
  set: value => updateExtra({ random_proxy_pool_scope: value })
})
const randomIds = computed({
  get: () => normalizeRandomProxyPoolIds(settings.value.extra.random_proxy_pool_ids),
  set: value => updateExtra({ random_proxy_pool_ids: value })
})
const randomGroupId = computed({
  get: () => normalizeRandomProxyGroupId(settings.value.extra.random_proxy_group_id),
  set: value => updateExtra({ random_proxy_group_id: value })
})
const randomPolicy = computed({
  get: () => normalizeRandomProxyEmptyPoolPolicy(settings.value.extra.random_proxy_empty_pool_policy),
  set: value => updateExtra({ random_proxy_empty_pool_policy: value })
})
const randomRegionFallback = computed<RandomProxyRegionFallback>({
  get: () => normalizeRandomProxyRegionFallback(settings.value.extra.random_proxy_region_fallback),
  set: value => updateExtra({ random_proxy_region_fallback: value })
})
const randomReuseMinutes = computed({
  get: () => settings.value.extra.random_proxy_max_reuse_minutes === undefined ? 0 : settings.value.extra.random_proxy_max_reuse_minutes as number,
  set: value => updateExtra({ random_proxy_max_reuse_minutes: value })
})
const region = computed({
  get: () => readAccountProxyRegion(settings.value.extra),
  set: value => {
    updateExtra(accountProxyRegionExtra(value))
    if (value.mode !== 'billing') clearExtra('proxy_region_fallback_country')
  }
})
const regionConfigured = computed({
  get: () => typeof settings.value.extra.proxy_region_mode === 'string',
  set: value => { if (value) updateExtra(accountProxyRegionExtra({ mode: 'off', country: '' })); else clearExtra('proxy_region_') }
})
const regionFallbackCountry = computed({
  get: () => normalizeProxyRegionCountry(settings.value.extra.proxy_region_fallback_country),
  set: value => updateExtra({ proxy_region_fallback_country: normalizeProxyRegionCountry(value) })
})
const fallbackCountries = computed(() => [...new Set([
  'US', 'DE', 'FR', ...Object.values(BILLING_CURRENCY_COUNTRIES), regionFallbackCountry.value,
  ...props.proxies.map(proxy => normalizeProxyRegionCountry(proxy.country_code))
])].filter(Boolean).sort())
const regionCountry = computed(() => {
  if (!regionConfigured.value) return ''
  const resolved = resolveAccountProxyRegion(region.value).country
  return resolved || (region.value.mode === 'billing' ? regionFallbackCountry.value : '')
})
const availableProxies = computed(() => filterProxiesByRegion(props.proxies.filter(isAvailableCodexTicketProxy), regionCountry.value, settings.value.proxy_id))
const ticket = computed({ get: () => readCodexTicketProxy(settings.value.extra), set: value => updateExtra(codexTicketProxyExtra(value)) })
const ticketConfigured = computed({
  get: () => typeof settings.value.extra.codex_ticket_proxy_mode === 'string',
  set: value => { if (value) updateExtra(codexTicketProxyExtra(readCodexTicketProxy())); else clearExtra('codex_ticket_proxy_') }
})
const error = computed(() => {
  if (!validPoolErrorGuard(readPoolErrorGuard(settings.value.credentials))) return 'admin.accounts.poolErrorGuard.invalid'
  const adoptedError = adoptedOptionsValidationError({ ...importAdoptedOptions.value, openai_video_create_path_modified: settings.value.credentials?.openai_video_create_path !== undefined })
  if (adoptedError) return adoptedError
  if (settings.value.extra.upstream_cost_guard && !costGuardConfigValid(settings.value.extra.upstream_cost_guard as CostGuardConfig)) return 'admin.accounts.costGuard.invalid'
  const quotaError = accountQuotaPatchError(settings.value.extra)
  if (quotaError) return quotaError
  const uploadError = openAIUploadTimeoutError(uploadTimeout.value)
  if (uploadError) return uploadError
  if (execution.value.mode === 'vm2api') return executionSelectionError(execution.value)
  if (headerOverrideDefault.value === 'enabled') {
    const headerError = validateHeaderOverrideRows(headerOverrideRows.value)
    if (headerError) return `admin.accounts.headerOverride.${headerError}`
  }
  if (openaiRequestTimezone.value) {
    try { new Intl.DateTimeFormat('en-US', { timeZone: openaiRequestTimezone.value }).format() }
    catch { return 'admin.accounts.requestTimezoneInvalid' }
  }
  if (settings.value.excel_bps_enabled && excelBPSOptions.value.auto_move_on_403) {
    const target = excelBPSOptions.value.target_group_id
    if (target === null || (target !== 0 && !props.groups.some(group => group.id === target && group.platform === 'openai'))) return 'admin.accounts.openai.excelBPS403SelectTarget'
  }
  if (settings.value.proxy_mode === 'fixed' && !availableProxies.value.some(proxy => proxy.id === settings.value.proxy_id)) return 'admin.accountImportSettings.fixedProxyRequired'
  if (randomEnabled.value && !isValidRandomProxyReuseMinutes(randomReuseMinutes.value)) return 'admin.accounts.randomProxyMaxReuseInvalid'
  if (randomEnabled.value && randomScope.value === 'selected' && !randomIds.value.length) return 'admin.accounts.randomProxyPoolRequired'
  if (randomEnabled.value && randomScope.value === 'group' && (groupError.value || !randomGroupId.value)) return groupError.value || 'accountProxyGroups.required'
  if (regionConfigured.value && accountProxyRegionValidationError(region.value)) return accountProxyRegionValidationError(region.value)
  return ticketConfigured.value ? codexTicketProxyValidationError(ticket.value, props.proxies) : null
})
watch(error, value => { validationError.value = value }, { immediate: true })
</script>
