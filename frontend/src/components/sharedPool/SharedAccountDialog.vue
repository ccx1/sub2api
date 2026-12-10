<template>
  <BaseDialog :show="show" :title="t(account ? 'sharedPool.edit' : 'sharedPool.create')" :width="account ? 'normal' : 'wide'" :close-on-escape="!saving" :show-close-button="!saving" @close="close">
    <form id="shared-account-form" @submit.prevent="submit">
      <fieldset :disabled="saving" class="min-w-0 space-y-5">
        <SharedVM2APIStatus v-if="account" :account="account" />
        <div v-if="account" class="flex min-w-0 items-center gap-3 border-b border-gray-200 pb-4 dark:border-dark-700">
          <PlatformIcon :platform="account.platform" size="md" />
          <div class="min-w-0"><p class="break-words font-semibold text-gray-900 dark:text-white">{{ account.name }}</p><p class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ platformNames[account.platform] }}</p></div>
        </div>
        <p v-if="!account && !platforms.length" class="text-sm text-amber-600">{{ t('sharedPool.noPlatforms') }}</p>
        <div>
          <label for="shared-name" class="input-label">{{ t('admin.accounts.accountName') }}</label>
          <input id="shared-name" v-model="form.name" required maxlength="100" class="input" :placeholder="t('admin.accounts.enterAccountName')" />
        </div>
        <div v-if="!account">
          <label id="shared-platform-label" class="input-label">{{ t('admin.accounts.platform') }}</label>
          <div class="mt-2 flex flex-wrap rounded-lg bg-gray-100 p-1 dark:bg-dark-700" role="group" aria-labelledby="shared-platform-label">
            <button v-for="platform in platforms" :key="platform" type="button" :data-platform="platform" :disabled="!!account" :aria-pressed="form.platform === platform"
              class="flex flex-1 items-center justify-center gap-2 rounded-md px-4 py-2.5 text-sm font-medium transition-all disabled:cursor-default"
              :class="form.platform === platform ? `bg-white shadow-sm dark:bg-dark-600 ${platformColors[platform]}` : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'"
              @click="form.platform = platform">
              <PlatformIcon :platform="platform" size="sm" />{{ platformNames[platform] }}
            </button>
          </div>
        </div>
        <div v-if="!account">
          <label id="shared-type-label" class="input-label">{{ t('admin.accounts.accountType') }}</label>
          <div class="mt-2 grid grid-cols-1 gap-3 sm:grid-cols-2" role="group" aria-labelledby="shared-type-label">
            <button v-for="type in accountTypes" :key="type" type="button" :data-account-type="type" :disabled="!!account" :aria-pressed="form.type === type"
              class="flex items-center gap-3 rounded-lg border-2 p-3 text-left transition-all disabled:cursor-default"
              :class="form.type === type ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20' : 'border-gray-200 hover:border-primary-300 dark:border-dark-600 dark:hover:border-primary-700'"
              @click="form.type = type">
              <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg" :class="form.type === type ? 'bg-primary-500 text-white' : 'bg-gray-100 text-gray-500 dark:bg-dark-600 dark:text-gray-400'">
                <Icon :name="type === 'oauth' ? 'sparkles' : 'key'" size="sm" />
              </span>
              <span><span class="block text-sm font-medium text-gray-900 dark:text-white">{{ t(`sharedPool.${type}`) }}</span><span class="text-xs text-gray-500 dark:text-gray-400">{{ t(type === 'oauth' ? 'sharedPool.oauthDescription' : 'sharedPool.apiKeyDescription') }}</span></span>
            </button>
          </div>
        </div>
        <div>
          <label for="shared-concurrency" class="input-label">{{ t('sharedPool.concurrency') }}</label>
          <input id="shared-concurrency" v-model.number="form.concurrency" required type="number" min="1" :max="config.max_concurrency" step="1" class="input" />
        </div>
        <div v-if="execution.mode !== 'vm2api'" class="space-y-2">
          <label for="shared-proxy" class="input-label">{{ t('sharedPool.proxy') }}</label>
          <label v-if="account" class="flex items-center gap-2 text-sm"><input v-model="changeProxy" type="checkbox" />{{ t('sharedPool.replaceProxy') }}</label>
          <input v-if="!account || changeProxy" id="shared-proxy" v-model="form.proxy_url" type="password" autocomplete="new-password" class="input" :placeholder="t('sharedPool.proxyPlaceholder')" />
          <p v-else class="text-sm text-gray-500">{{ t('sharedPool.keepProxy') }} · {{ t(account.proxy_mode === 'random' ? 'sharedPool.randomProxy' : 'sharedPool.customProxy') }}</p>
          <p class="input-hint">{{ t('sharedPool.proxyHint', { rate: config.proxy_rate_bps / 100 }) }}</p>
        </div>
        <ExclusiveChoice v-if="!account && config.exclusive_hosting_enabled" v-model="exclusive" />
        <SharedRevenueSplit v-if="!exclusive" :config="config" :use-random-proxy="account && !changeProxy ? account.proxy_mode === 'random' : !form.proxy_url?.trim()" inline />
        <SharedSettlementNotice v-if="!account && !exclusive" :config="config" :platform="form.platform" />
        <p v-if="!account && !exclusive" class="input-hint">{{ t('sharedPool.autoDispatchHint') }}</p>
        <div class="space-y-2">
          <DailyCooldownSettings v-model="dailyCooldown" :disabled="saving" @update:model-value="dailyCooldownChanged = true" />
          <p class="input-hint">{{ t('sharedPool.dailyCooldownHint') }}</p>
        </div>
        <div v-if="!account && execution.mode !== 'vm2api'">
          <label class="flex cursor-pointer items-start gap-3 rounded-lg border border-gray-200 p-4 dark:border-dark-600">
            <input v-model="form.protection_enabled" type="checkbox" class="mt-1 h-4 w-4 rounded text-primary-600" />
            <span><span class="block text-sm font-medium">{{ t('sharedPool.protection') }}</span><span class="mt-1 block text-xs text-gray-500 dark:text-dark-400">{{ t('sharedPool.protectionHint') }}</span></span>
          </label>
        </div>
        <div v-if="supportsExcelBPS && execution.mode !== 'vm2api'" class="space-y-3">
          <p class="input-hint">{{ t('admin.accounts.excelGrant.batchHint') }}</p>
          <div class="flex items-start justify-between gap-4">
            <div><label for="shared-excel-bps" class="input-label">{{ t('sharedPool.excelBPS') }}</label><p class="input-hint">{{ t('sharedPool.excelBPSHint') }}</p></div>
            <Toggle id="shared-excel-bps" v-model="excelBPSEnabled" :aria-label="t('sharedPool.excelBPS')" :disabled="saving || (freePlan && !excelBPSEnabled)" />
          </div>
          <p v-if="freePlan" class="input-hint">{{ t('admin.accounts.openai.excelBPSFreeUnsupported') }}</p>
          <ExcelBPSOptionsFields v-if="excelBPSEnabled" v-model="excelBPSOptions" :disabled="saving" test-id-prefix="shared-excel-bps"
            class="rounded-lg border border-gray-200 p-3 dark:border-dark-600" />
        </div>
        <div v-if="supportsPrism && execution.mode !== 'vm2api'" class="space-y-3">
          <div class="flex items-start justify-between gap-4">
            <label for="shared-prism" class="input-label">{{ t('admin.accounts.openai.prismBrowser') }}</label>
            <Toggle id="shared-prism" v-model="prismEnabled" :aria-label="t('admin.accounts.openai.prismBrowser')" :disabled="saving" />
          </div>
          <PrismBrowserOptionsFields v-if="prismEnabled" v-model="prismOptions" :disabled="saving" test-id-prefix="shared-prism" />
        </div>
        <label v-if="form.platform === 'openai'" class="block"><span class="input-label">{{ t('admin.accounts.requestTimezone') }}</span><input v-model="openaiRequestTimezone" class="input" placeholder="Asia/Shanghai" data-testid="shared-request-timezone" /><span class="input-hint">{{ t('admin.accounts.requestTimezoneHint') }}</span></label>
        <OpenAIImageSizeTiersField v-if="form.platform === 'openai'" v-model="imageSizeTiers" :disabled="saving" test-id-prefix="shared-image-size-tier" />
        <label v-if="form.platform === 'openai' && form.type === 'oauth'" class="flex items-center gap-2 text-sm">
          <input v-model="codexCompression" type="checkbox" data-testid="shared-codex-compression" />
          {{ t('admin.accounts.openai.codexRequestCompression') }}
        </label>
        <ModelCapabilitiesFields v-if="form.platform === 'openai'" v-model="modelCapabilities" :allow-reasoning="false" :allow-session="form.type === 'apikey'" :disabled="saving" />
        <AccountSchedulingThresholdFields v-if="schedulingThresholdEligible" v-model="schedulingThreshold" :allow-preserve="!account" :disabled="saving" />
        <OpenAIRPMSettings v-if="openAIRPMEligible" v-model="openAIRPMLimit" :disabled="saving" @update:model-value="openAIRPMTouched = true" />
        <AccountGatewayOptionsFields v-if="form.type === 'apikey' && (form.platform === 'openai' || form.platform === 'anthropic')" v-model="gatewayOptions" :allow-cache="false" :disabled="saving" />
        <CostGuardSettingsFields v-if="execution.mode !== 'vm2api'" v-model="costGuard" :disabled="saving || (!!account && !account.upstream_cost_guard_revision)" @update:model-value="costGuardTouched = true" />
        <SharedCredentialsForm v-if="!account" :platform="form.platform" :type="form.type" :proxy-url="form.proxy_url" :editing="false" :disabled="saving" @change="credentials = $event" @valid="credentialsValid = $event" @busy="authorizing = $event" />
        <p v-if="error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      </fieldset>
    </form>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-end gap-3">
        <button v-if="!account" type="button" class="btn btn-secondary mr-auto" :disabled="saving || authorizing || !platforms.length" @click="openImport"><Icon name="upload" size="sm" class="mr-2" />{{ t('sharedPool.importAccounts') }}</button>
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
        <button type="submit" form="shared-account-form" class="btn btn-primary" :disabled="saving || authorizing || !platforms.length">{{ saving ? t('common.saving') : t('common.save') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { applyExecutionSelection, supportsVMExecution, type AccountExecutionSelection } from '@/utils/accountExecution'
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Icon from '@/components/icons/Icon.vue'
import SharedCredentialsForm from './SharedCredentialsForm.vue'
import SharedVM2APIStatus from './SharedVM2APIStatus.vue'
import SharedRevenueSplit from './SharedRevenueSplit.vue'
import SharedSettlementNotice from './SharedSettlementNotice.vue'
import ExclusiveChoice from './ExclusiveChoice.vue'
import { hasSettlementPolicy } from './settlementPolicy'
import { resolveSharedAccountImportDefaults } from './sharedAccountImportDefaults'
import DailyCooldownSettings from '@/components/account/DailyCooldownSettings.vue'
import ExcelBPSOptionsFields from '@/components/account/ExcelBPSOptionsFields.vue'
import PrismBrowserOptionsFields from '@/components/account/PrismBrowserOptionsFields.vue'
import OpenAIImageSizeTiersField from '@/components/account/OpenAIImageSizeTiersField.vue'
import ModelCapabilitiesFields from '@/components/account/ModelCapabilitiesFields.vue'
import CostGuardSettingsFields from '@/components/account/CostGuardSettingsFields.vue'
import { costGuardConfigValid } from '@/utils/upstreamCostGuard'
import type { CostGuardConfig } from '@/api/admin/costGuard'
import AccountSchedulingThresholdFields from '@/components/account/AccountSchedulingThresholdFields.vue'
import { SCHEDULING_THRESHOLD_PLATFORMS } from '@/constants/schedulingThreshold'
import { readModelCapabilities, type AccountModelCapabilitiesPatch } from '@/utils/accountModelCapabilities'
import OpenAIRPMSettings from '@/components/account/OpenAIRPMSettings.vue'
import { validOpenAIRPM } from '@/utils/openaiRPM'
import AccountGatewayOptionsFields from '@/components/account/AccountGatewayOptionsFields.vue'
import type { AccountGatewayOptionsPatch } from '@/utils/accountGatewayOptions'
import { readOpenAIImageSizeTiers, type OpenAIImageSizeTier } from '@/components/account/openaiImageSizeTiers'
import { normalizePrismBrowserOptions } from '@/utils/prismBrowserOptions'
import { defaultExcelBPSOptions, isKnownFreePlan, sharedExcelBPSOptions } from '@/utils/excelBPSOptions'
import { dailyCooldownValidationError, normalizeDailyCooldown, withDailyCooldownExtra } from '@/utils/dailyCooldown'
import { sharedPoolAPI, type SharedAccount, type SharedAccountInput, type SharedAccountUpdateInput, type SharedConfig, type SharedImportDefaults, type SharedPlatform } from '@/api/sharedPool'

const props = defineProps<{ show: boolean; account?: SharedAccount | null; config: SharedConfig }>()
const emit = defineEmits<{ close: []; saved: []; import: [defaults: SharedImportDefaults] }>()
const { t } = useI18n()
const execution = computed<AccountExecutionSelection>(() => ({
  mode: props.account ? props.account.execution_mode || 'local'
    : supportsVMExecution(form.platform, form.type, credentials.value) ? props.config.import_defaults?.execution_mode || 'local' : 'local',
  connectionId: props.account?.vm2api_connection_id || props.config.import_defaults?.vm2api_connection_id || ''
}))
const initialRequestTimezone = props.account?.openai_request_timezone || ''
const openaiRequestTimezone = ref(initialRequestTimezone)
function timezoneInput() {
  const timezone = openaiRequestTimezone.value.trim()
  return form.platform === 'openai' && timezone !== initialRequestTimezone ? { openai_request_timezone: timezone } : {}
}
const platforms = computed(() => Array.from(new Set([...props.config.platforms, ...(props.account ? [props.account.platform] : [])])))
const platformNames: Record<SharedPlatform, string> = { anthropic: 'Anthropic', openai: 'OpenAI', gemini: 'Gemini', antigravity: 'Antigravity' }
const platformColors: Record<SharedPlatform, string> = {
  anthropic: 'text-orange-600 dark:text-orange-400', openai: 'text-green-600 dark:text-green-400',
  gemini: 'text-blue-600 dark:text-blue-400', antigravity: 'text-purple-600 dark:text-purple-400'
}
const importDefaults = resolveSharedAccountImportDefaults(props.account ? undefined : props.config.import_defaults)
const costGuard = ref<CostGuardConfig | undefined>(props.account?.upstream_cost_guard ?? importDefaults.upstream_cost_guard)
const initialCostGuardRevision = props.account?.upstream_cost_guard_revision
const costGuardTouched = ref(false)
const costGuardInput = () => execution.value.mode !== 'vm2api' && (costGuardTouched.value || (!props.account && costGuard.value !== undefined))
  ? { upstream_cost_guard: costGuard.value, ...(props.account ? { upstream_cost_guard_revision: initialCostGuardRevision } : {}) } : {}
const initialSchedulingThreshold = props.account
  ? props.account.account_scheduling_threshold : importDefaults.account_scheduling_threshold
const schedulingThreshold = ref<number | null | undefined>(initialSchedulingThreshold)
const schedulingThresholdEligible = computed(() => (SCHEDULING_THRESHOLD_PLATFORMS as readonly string[]).includes(form.platform))
const schedulingThresholdInput = () => schedulingThresholdEligible.value && schedulingThreshold.value !== undefined
  ? { account_scheduling_threshold: schedulingThreshold.value } : {}
const initialCompression = props.account ? props.account.codex_request_compression : importDefaults.codex_request_compression
const codexCompression = ref(initialCompression)
const compressionInput = () => form.platform === 'openai' && form.type === 'oauth' && codexCompression.value !== undefined &&
  (!props.account || initialCompression !== codexCompression.value) ? { codex_request_compression: codexCompression.value } : {}
const initialChatSessionID = props.account ? props.account.openai_chat_session_id : importDefaults.openai_chat_session_id
const modelCapabilities = ref<AccountModelCapabilitiesPatch>(readModelCapabilities({ image_input_models: props.account?.image_input_models ?? importDefaults.image_input_models, openai_chat_session_id: initialChatSessionID }))
const sessionInput = () => form.platform === 'openai' && form.type === 'apikey' &&
  modelCapabilities.value.openai_chat_session_id !== undefined && (!props.account || modelCapabilities.value.openai_chat_session_id !== initialChatSessionID)
  ? { openai_chat_session_id: modelCapabilities.value.openai_chat_session_id } : {}
const imageInput = () => form.platform === 'openai' && modelCapabilities.value.image_input_models !== undefined
  ? { image_input_models: [...modelCapabilities.value.image_input_models] } : {}
const initialRPMLimit = props.account?.openai_rpm_limit ?? importDefaults.openai_rpm_limit ?? null
const openAIRPMLimit = ref<number | null>(initialRPMLimit)
const openAIRPMTouched = ref(false)
const openAIRPMEligible = computed(() => form.platform === 'openai' && form.type === 'oauth' && execution.value.mode !== 'vm2api' && !excelBPSEnabled.value && !prismEnabled.value && (!props.account || props.account.openai_rpm_limit !== undefined))
const rpmInput = () => openAIRPMEligible.value && openAIRPMLimit.value !== null ? { openai_rpm_limit: openAIRPMLimit.value } : {}
const initialImageSizeTiers = readOpenAIImageSizeTiers({ openai_image_size_tiers: props.account?.openai_image_size_tiers ?? importDefaults.openai_image_size_tiers })
const imageSizeTiers = ref<OpenAIImageSizeTier[]>([...initialImageSizeTiers])
const gatewayOptions = ref<AccountGatewayOptionsPatch>({ web_search_emulation: props.account?.web_search_emulation ?? importDefaults.web_search_emulation })
const gatewayInput = () => form.type === 'apikey' && (form.platform === 'openai' || form.platform === 'anthropic') ? { web_search_emulation: gatewayOptions.value.web_search_emulation } : {}
const imageSizeInput = () => form.platform === 'openai' && (imageSizeTiers.value.length !== 3 || props.account?.openai_image_size_tiers !== undefined || importDefaults.openai_image_size_tiers !== undefined)
  ? { openai_image_size_tiers: [...imageSizeTiers.value] } : {}
const exclusive = ref(props.account?.exclusive?.selected === true)
const sharingInput = () => exclusive.value ? { exclusive: true, enabled: false, dispatch_consent: false } : { enabled: true, dispatch_consent: true }
const form = reactive<SharedAccountInput>({
  name: props.account?.name || '', platform: props.account?.platform || props.config.platforms[0] || 'openai',
  type: props.account?.type || 'oauth', concurrency: props.account?.concurrency || 1, proxy_url: '',
  enabled: props.account?.enabled ?? true, protection_enabled: props.account?.protection_enabled ?? importDefaults.protection_enabled
})
const accountTypes = computed<SharedAccountInput['type'][]>(() => form.platform === 'antigravity' ? ['oauth'] : ['oauth', 'apikey'])
const isOpenAIOAuth = computed(() => form.platform === 'openai' && form.type === 'oauth')
const canConsent = computed(() => hasSettlementPolicy(props.config))
// 编辑时仅对后端标记为支持 BPS 的账号显示；只在开关或子选项变化时提交，避免覆盖 403 自动关闭等并行变化。
const supportsExcelBPS = computed(() => props.account ? props.account.excel_bps_enabled !== undefined : isOpenAIOAuth.value)
const initialExcelBPSEnabled = props.account ? props.account.excel_bps_enabled === true : importDefaults.excel_bps_enabled
const initialExcelBPSOptions = sharedExcelBPSOptions(props.account
  ? props.account.excel_bps_options ?? defaultExcelBPSOptions() : importDefaults.excel_bps_options)
const excelBPSEnabled = ref(initialExcelBPSEnabled)
const excelBPSOptions = ref(sharedExcelBPSOptions(initialExcelBPSOptions))
const supportsPrism = computed(() => props.account ? props.account.prism_browser_enabled !== undefined : isOpenAIOAuth.value)
const initialPrismEnabled = props.account ? props.account.prism_browser_enabled === true : importDefaults.prism_browser_enabled === true
const initialPrismOptions = normalizePrismBrowserOptions({ models: props.account ? props.account.prism_browser_models : importDefaults.prism_browser_models })
const prismEnabled = ref(initialPrismEnabled)
const prismOptions = ref(normalizePrismBrowserOptions(initialPrismOptions))
const prismChanged = computed(() => prismEnabled.value !== initialPrismEnabled
  || (prismEnabled.value && JSON.stringify(prismOptions.value.models) !== JSON.stringify(initialPrismOptions.models)))
function prismInput() {
  return { prism_browser_enabled: prismEnabled.value, prism_browser_models: prismEnabled.value ? [...prismOptions.value.models] : [] }
}
function excelBPSInput() {
  return excelBPSEnabled.value
    ? { excel_bps_enabled: true, excel_bps_options: sharedExcelBPSOptions(excelBPSOptions.value) }
    : { excel_bps_enabled: false }
}
const excelBPSChanged = computed(() => excelBPSEnabled.value !== initialExcelBPSEnabled
  || (excelBPSEnabled.value && JSON.stringify(sharedExcelBPSOptions(excelBPSOptions.value)) !== JSON.stringify(initialExcelBPSOptions)))
const dailyCooldown = ref(normalizeDailyCooldown(props.account?.daily_cooldown))
const dailyCooldownChanged = ref(false)
function cooldownInput() {
  return dailyCooldownChanged.value || props.account?.daily_cooldown !== undefined
    ? { daily_cooldown: withDailyCooldownExtra(undefined, dailyCooldown.value).daily_cooldown } : {}
}
watch(() => form.platform, () => { if (!accountTypes.value.includes(form.type)) form.type = 'oauth' })
const changeProxy = ref(false)
const credentials = ref<Record<string, unknown>>()
const freePlan = computed(() => !props.account && isOpenAIOAuth.value && isKnownFreePlan(credentials.value))
watch(freePlan, value => { if (value) excelBPSEnabled.value = false })
const credentialsValid = ref(true)
const authorizing = ref(false)
const saving = ref(false)
const error = ref('')
function close() { if (!saving.value) emit('close') }
function validateCooldown() {
  if (costGuardTouched.value && props.account && !props.account.upstream_cost_guard_revision) { error.value = t('admin.accounts.costGuard.failed'); return false }
  if (costGuard.value && !costGuardConfigValid(costGuard.value)) { error.value = t('admin.accounts.costGuard.invalid'); return false }
  if (form.platform === 'openai' && openaiRequestTimezone.value.trim()) {
    try { new Intl.DateTimeFormat('en-US', { timeZone: openaiRequestTimezone.value.trim() }).format() }
    catch { error.value = t('admin.accounts.requestTimezoneInvalid'); return false }
  }
  const validationError = dailyCooldownValidationError(dailyCooldown.value)
  if (validationError) error.value = t(validationError)
  return !validationError
}
function openImport() {
  if (saving.value || authorizing.value) return
  error.value = ''
  if (validateCooldown()) emit('import', { ...form, ...sharingInput(), ...costGuardInput(), ...excelBPSInput(), ...prismInput(), ...cooldownInput(), ...compressionInput(), ...timezoneInput(), ...imageSizeInput(), ...gatewayInput(), ...rpmInput(), ...imageInput(), ...schedulingThresholdInput(), ...sessionInput() })
}
function importInput<T extends SharedImportDefaults>(input: T): T {
  const result = applyExecutionSelection(input, execution.value, true)
  // 执行方式只由后端导入规则决定；这里只清理与 VM 互斥的表单值。
  delete result.execution_mode
  delete result.vm2api_connection_id
  return result
}
function submit() {
  if (saving.value || authorizing.value) return
  if (!validOpenAIRPM(openAIRPMLimit.value)) { error.value = t('common.openaiRPM.invalid'); return }
  if (openAIRPMTouched.value && openAIRPMLimit.value && !openAIRPMEligible.value) { error.value = t('common.openaiRPM.unsupported'); return }
  if (execution.value.mode === 'vm2api') { excelBPSEnabled.value = false; prismEnabled.value = false }
  error.value = ''
  if (props.account && !form.name.trim()) { error.value = t('admin.accounts.enterAccountName'); return }
  if (!validateCooldown()) return
  if (!props.account && !exclusive.value && !canConsent.value) { error.value = t('sharedPool.settlementRequired'); return }
  if (!props.account && (!credentialsValid.value || !credentials.value)) { error.value = t('sharedPool.credentialsRequired'); return }
  if (freePlan.value && excelBPSEnabled.value) { error.value = t('admin.accounts.openai.excelBPSFreeUnsupported'); return }
  void save()
}
async function save() {
  if (saving.value) return
  saving.value = true; error.value = ''
  try {
    if (props.account) {
      const input: SharedAccountUpdateInput = {
        ...sessionInput(), ...costGuardInput(),
        ...(schedulingThreshold.value !== initialSchedulingThreshold ? schedulingThresholdInput() : {}),
        ...(openAIRPMLimit.value !== initialRPMLimit ? { openai_rpm_limit: openAIRPMLimit.value ?? 0 } : {}),
        ...gatewayInput(),
        ...imageInput(),
        ...(JSON.stringify(imageSizeTiers.value) !== JSON.stringify(initialImageSizeTiers) ? imageSizeInput() : {}),
        name: form.name.trim(), platform: props.account.platform, type: props.account.type,
        enabled: props.account.enabled, protection_enabled: props.account.protection_enabled,
        concurrency: form.concurrency, ...(changeProxy.value ? { proxy_url: form.proxy_url } : {}), ...cooldownInput(),
        ...(supportsExcelBPS.value && excelBPSChanged.value ? excelBPSInput() : {}),
        ...(supportsPrism.value && prismChanged.value ? prismInput() : {}), ...compressionInput(), ...timezoneInput()
      }
      await sharedPoolAPI.update(props.account.id, input)
    } else {
      await sharedPoolAPI.create(importInput({ ...form, ...sharingInput(), ...costGuardInput(), ...cooldownInput(), ...imageSizeInput(), ...gatewayInput(), ...rpmInput(), ...imageInput(), ...schedulingThresholdInput(), ...sessionInput(), name: form.name.trim(), credentials: credentials.value, confirm_disable: false,
        ...(isOpenAIOAuth.value ? { ...excelBPSInput(), ...prismInput() } : {}), ...compressionInput(), ...timezoneInput() }))
    }
    emit('saved')
  } catch (e: unknown) { error.value = (e as Error).message || t('sharedPool.actionFailed') }
  finally { saving.value = false }
}
</script>
