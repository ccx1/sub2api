<template>
  <BaseDialog :show="show" :title="t('sharedPool.importAccounts')" width="wide" :close-on-escape="!importing" :show-close-button="!importing" @close="close">
    <form id="shared-import-form" class="space-y-5" :aria-busy="importing" @submit.prevent="submit">
      <p class="text-sm text-gray-600 dark:text-dark-300">{{ t('sharedPool.importHint') }}</p>
      <p class="rounded-lg border border-amber-200 bg-amber-50 p-3 text-xs text-amber-600 dark:border-amber-800 dark:bg-amber-900/20 dark:text-amber-400">{{ t(exclusive ? 'sharedPool.exclusive.pendingHint' : 'sharedPool.importPolicy') }}</p>
      <fieldset :disabled="importing" class="min-w-0 space-y-5" @input="result = null">
        <div>
          <label class="input-label" for="shared-import-files">{{ t('admin.accounts.dataImportFile') }}</label>
          <div class="flex items-center justify-between gap-3 rounded-lg border border-dashed px-4 py-3 transition-colors"
            :class="dragDepth ? 'border-primary-400 bg-primary-50/70 dark:border-primary-500 dark:bg-primary-900/20' : 'border-gray-300 bg-gray-50 dark:border-dark-600 dark:bg-dark-800'"
            @dragenter.prevent="!importing && dragDepth++" @dragover.prevent @dragleave.prevent="dragDepth = Math.max(0, dragDepth - 1)" @drop.prevent="drop">
            <div class="min-w-0">
              <p class="truncate text-sm text-gray-700 dark:text-dark-200" :title="fileNames">{{ fileNames || t('admin.accounts.dataImportSelectFile') }}</p>
              <p class="text-xs text-gray-500 dark:text-dark-400">JSON (.json) · {{ t('sharedPool.importTooLarge') }}</p>
            </div>
            <button type="button" class="btn btn-secondary shrink-0" @click="fileInput?.click()">{{ t('common.chooseFile') }}</button>
          </div>
          <input id="shared-import-files" ref="fileInput" type="file" class="sr-only" accept="application/json,.json" multiple @change="fileChanged" />
          <button v-if="files.length" type="button" class="mt-2 text-sm text-primary-600 dark:text-primary-400" @click="files = []; result = null">{{ t('sharedPool.importClear') }}</button>
        </div>
        <div>
          <label class="input-label" for="shared-import-content">{{ t('admin.accounts.dataImportJsonText') }}</label>
          <textarea id="shared-import-content" v-model="content" rows="7" autocomplete="off" spellcheck="false" class="input font-mono text-xs" :placeholder="placeholder" />
        </div>
        <div class="space-y-4 border-t border-gray-200 pt-4 dark:border-dark-700">
          <h4 class="text-sm font-medium text-gray-900 dark:text-white">{{ t('sharedPool.importOptions') }}</h4>
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <label for="shared-import-name" class="input-label">{{ t('sharedPool.importDefaultName') }}</label>
              <input id="shared-import-name" v-model="defaults.name" maxlength="100" class="input" />
              <p class="input-hint">{{ t('sharedPool.importDefaultNameHint') }}</p>
            </div>
            <div>
              <label for="shared-import-concurrency" class="input-label">{{ t('sharedPool.concurrency') }}</label>
              <input id="shared-import-concurrency" v-model.number="defaults.concurrency" required type="number" min="1" :max="config.max_concurrency" step="1" class="input" />
            </div>
          </div>
          <div>
            <label for="shared-import-proxy" class="input-label">{{ t('sharedPool.proxy') }}</label>
            <input id="shared-import-proxy" v-model="defaults.proxy_url" type="password" autocomplete="new-password" class="input" :disabled="execution.mode === 'vm2api'" :placeholder="t('sharedPool.proxyPlaceholder')" />
            <p class="input-hint">{{ t('sharedPool.proxyHint', { rate: config.proxy_rate_bps / 100 }) }}</p>
          </div>
          <ExclusiveChoice v-if="config.exclusive_hosting_enabled" v-model="exclusive" />
          <SharedRevenueSplit v-if="!exclusive" :config="config" :use-random-proxy="!defaults.proxy_url?.trim()" inline />
          <SharedSettlementNotice v-if="!exclusive" :config="config" :platform="defaults.platform" />
          <div class="space-y-2">
            <DailyCooldownSettings v-model="dailyCooldown" :disabled="importing" @update:model-value="dailyCooldownChanged = true; result = null" />
            <p class="input-hint">{{ t('sharedPool.dailyCooldownHint') }}</p>
          </div>
          <div class="space-y-4">
            <label class="block"><span class="input-label">{{ t('admin.accounts.requestTimezone') }}</span><input v-model="openaiRequestTimezone" class="input" placeholder="Asia/Shanghai" data-testid="shared-import-request-timezone" /><span class="input-hint">{{ t('admin.accounts.requestTimezoneHint') }}</span></label>
            <p class="input-hint">{{ t('admin.accounts.excelGrant.batchHint') }}</p>
            <div><label class="flex items-center gap-2 text-sm font-medium"><input v-model="defaults.protection_enabled" type="checkbox" class="h-4 w-4 rounded" />{{ t('sharedPool.protection') }}</label><p class="input-hint">{{ t('sharedPool.protectionHint') }}</p></div>
            <div class="flex items-start justify-between gap-4">
              <div><label for="shared-import-excel-bps" class="input-label">{{ t('sharedPool.excelBPS') }}</label><p class="input-hint">{{ t('sharedPool.excelBPSHint') }}</p></div>
              <Toggle id="shared-import-excel-bps" v-model="defaults.excel_bps_enabled" :aria-label="t('sharedPool.excelBPS')" :disabled="importing || execution.mode === 'vm2api'" @update:model-value="result = null" />
            </div>
            <ExcelBPSOptionsFields v-if="defaults.excel_bps_enabled" v-model="excelBPSOptions" :disabled="importing" test-id-prefix="shared-import-excel-bps"
              class="rounded-lg border border-gray-200 p-3 dark:border-dark-600" @update:model-value="result = null" />
            <div class="flex items-start justify-between gap-4">
              <label for="shared-import-prism" class="input-label">{{ t('admin.accounts.openai.prismBrowser') }}</label>
              <Toggle id="shared-import-prism" v-model="prismEnabled" :aria-label="t('admin.accounts.openai.prismBrowser')" :disabled="importing || execution.mode === 'vm2api'" @update:model-value="result = null" />
            </div>
            <PrismBrowserOptionsFields v-if="prismEnabled" v-model="prismOptions" :disabled="importing" test-id-prefix="shared-import-prism" @update:model-value="result = null" />
            <OpenAIImageSizeTiersField v-model="imageSizeTiers" :disabled="importing" test-id-prefix="shared-import-image-size-tier" @update:model-value="result = null" />
            <label v-if="config.platforms.includes('openai')" class="flex items-center gap-2 text-sm">
              <input v-model="codexCompression" type="checkbox" data-testid="shared-codex-compression" />
              {{ t('admin.accounts.openai.codexRequestCompression') }}
            </label>
            <ModelCapabilitiesFields v-model="modelCapabilities" :allow-image="config.platforms.includes('openai')" :allow-session="config.platforms.includes('openai')" :allow-reasoning="false" :disabled="importing" @update:model-value="result = null" />
            <AccountSchedulingThresholdFields v-if="schedulingThresholdEligible" v-model="defaults.account_scheduling_threshold" :disabled="importing" @update:model-value="result = null" />
            <OpenAIRPMSettings v-if="openAIRPMEligible" v-model="openAIRPMLimit" :disabled="importing" @update:model-value="openAIRPMTouched = true" />
            <CostGuardSettingsFields v-model="defaults.upstream_cost_guard" :disabled="importing" @update:model-value="result = null" />
            <AccountGatewayOptionsFields v-model="gatewayOptions" :allow-cache="false" :disabled="importing" @update:model-value="result = null" />
          </div>
        </div>
      </fieldset>
      <p v-if="error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <div v-if="result" role="status" class="space-y-3 rounded-lg border border-gray-200 p-4 dark:border-dark-700">
        <h4 class="font-medium">{{ t('sharedPool.importResult', { success: result.created, failed: result.failed }) }}</h4>
        <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('sharedPool.importRetryHint') }}</p>
        <ul v-if="result.failed" class="max-h-48 space-y-2 overflow-y-auto text-sm text-red-600 dark:text-red-400">
          <li v-for="item in result.items.filter(item => !item.account_id)" :key="item.index" class="break-words">{{ item.source }} #{{ item.index }} · {{ item.name }} — {{ item.message }}</li>
        </ul>
        <ul v-if="result.warnings.length" class="space-y-1 text-xs text-amber-600 dark:text-amber-400"><li v-for="(warning, index) in result.warnings" :key="index" class="break-words">{{ warning }}</li></ul>
      </div>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="importing" @click="close">{{ t('common.close') }}</button>
      <button type="submit" form="shared-import-form" class="btn btn-primary" :disabled="importing || !config.platforms.length || (!!result && result.failed === 0)">{{ t(importing ? 'admin.accounts.dataImporting' : 'admin.accounts.dataImportButton') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import type { AccountExecutionSelection } from '@/utils/accountExecution'
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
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
import AccountSchedulingThresholdFields from '@/components/account/AccountSchedulingThresholdFields.vue'
import { SCHEDULING_THRESHOLD_PLATFORMS } from '@/constants/schedulingThreshold'
import { readModelCapabilities, type AccountModelCapabilitiesPatch } from '@/utils/accountModelCapabilities'
import OpenAIRPMSettings from '@/components/account/OpenAIRPMSettings.vue'
import { validOpenAIRPM } from '@/utils/openaiRPM'
import AccountGatewayOptionsFields from '@/components/account/AccountGatewayOptionsFields.vue'
import type { AccountGatewayOptionsPatch } from '@/utils/accountGatewayOptions'
import { readOpenAIImageSizeTiers, type OpenAIImageSizeTier } from '@/components/account/openaiImageSizeTiers'
import { normalizePrismBrowserOptions } from '@/utils/prismBrowserOptions'
import { sharedExcelBPSOptions } from '@/utils/excelBPSOptions'
import { dailyCooldownValidationError, normalizeDailyCooldown, withDailyCooldownExtra } from '@/utils/dailyCooldown'
import { sharedPoolAPI, type SharedConfig, type SharedImportDefaults, type SharedImportInput, type SharedImportResult } from '@/api/sharedPool'
import { useAppStore } from '@/stores/app'

const props = defineProps<{ show: boolean; config: SharedConfig; initialDefaults?: SharedImportDefaults }>()
const emit = defineEmits<{ close: []; imported: [] }>()
const { t } = useI18n()
const schedulingThresholdEligible = computed(() => props.config.platforms.some(platform =>
  (SCHEDULING_THRESHOLD_PLATFORMS as readonly string[]).includes(platform)))
const execution = computed<AccountExecutionSelection>(() => ({ mode: props.config.import_defaults?.execution_mode || 'local', connectionId: props.config.import_defaults?.vm2api_connection_id || '' }))
const openaiRequestTimezone = ref(props.initialDefaults?.openai_request_timezone || '')
const app = useAppStore()
const editableDefaults = { ...props.initialDefaults }
delete editableDefaults.codex_ticket_enabled
delete editableDefaults.execution_mode
delete editableDefaults.vm2api_connection_id
const { excel_bps_options: initialExcelBPSOptions, ...initialDefaults } = {
  ...editableDefaults,
  ...resolveSharedAccountImportDefaults(props.config.import_defaults, props.initialDefaults)
}
const defaults = reactive<SharedImportDefaults & { excel_bps_enabled: boolean }>({ name: '', concurrency: 1, proxy_url: '', ...initialDefaults, enabled: true })
const codexCompression = ref(initialDefaults.codex_request_compression)
const modelCapabilities = ref<AccountModelCapabilitiesPatch>(readModelCapabilities({ image_input_models: initialDefaults.image_input_models, openai_chat_session_id: initialDefaults.openai_chat_session_id }))
const exclusive = ref(props.initialDefaults?.exclusive === true)
const excelBPSOptions = ref(sharedExcelBPSOptions(initialExcelBPSOptions))
const prismEnabled = ref(initialDefaults.prism_browser_enabled === true)
const prismOptions = ref(normalizePrismBrowserOptions({ models: initialDefaults.prism_browser_models }))
const imageSizeTiers = ref<OpenAIImageSizeTier[]>(readOpenAIImageSizeTiers({openai_image_size_tiers: initialDefaults.openai_image_size_tiers}))
const openAIRPMLimit = ref<number | null>(initialDefaults.openai_rpm_limit ?? null)
const openAIRPMTouched = ref(false)
const openAIRPMEligible = computed(() => execution.value.mode !== 'vm2api' && !defaults.excel_bps_enabled && !prismEnabled.value)
const gatewayOptions = ref<AccountGatewayOptionsPatch>({ web_search_emulation: initialDefaults.web_search_emulation })
const canConsent = computed(() => hasSettlementPolicy(props.config))
const dailyCooldown = ref(normalizeDailyCooldown(props.initialDefaults?.daily_cooldown))
const dailyCooldownChanged = ref(false)
const fileInput = ref<HTMLInputElement>()
const files = ref<File[]>([])
const content = ref('')
const dragDepth = ref(0)
const importing = ref(false)
const error = ref('')
const result = ref<SharedImportResult | null>(null)
const fileNames = computed(() => files.value.map(file => file.name).join(', '))
const placeholder = computed(() => `${t('admin.accounts.dataImportJsonPlaceholder')}\n[{ "name": "...", "platform": "openai", "type": "oauth", "credentials": {...} }]`)
const maxBytes = 2 * 1024 * 1024
let lastPayload = ''
let operationKey = ''

function selectFiles(incoming: File[]) {
  if (importing.value) return
  result.value = null; error.value = ''
  if (incoming.length > 20 || incoming.reduce((total, file) => total + file.size, 0) > maxBytes) {
    files.value = []; error.value = t('sharedPool.importTooLarge'); return
  }
  if (incoming.some(file => !file.name.toLowerCase().endsWith('.json') && file.type !== 'application/json')) {
    files.value = []; error.value = t('sharedPool.importUnsupported'); return
  }
  files.value = incoming
}
function fileChanged(event: Event) {
  const target = event.target as HTMLInputElement
  selectFiles(Array.from(target.files || [])); target.value = ''
}
function drop(event: DragEvent) { dragDepth.value = 0; selectFiles(Array.from(event.dataTransfer?.files || [])) }
function readFile(file: File): Promise<string> {
  if (typeof file.text === 'function') return file.text()
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error(t('sharedPool.importUnsupported')))
    reader.readAsText(file)
  })
}
async function getSources(): Promise<SharedImportInput['sources']> {
  const text = content.value.trim()
  if (text && files.value.length) throw new Error(t('sharedPool.importSourceConflict'))
  if (!text && !files.value.length) throw new Error(t('admin.accounts.dataImportSelectFile'))
  const sources = text ? [{ name: t('admin.accounts.dataImportJsonText'), content: text }]
    : await Promise.all(files.value.map(async file => ({ name: file.name, content: await readFile(file) })))
  if (sources.reduce((size, source) => size + new TextEncoder().encode(source.content).length, 0) > maxBytes) throw new Error(t('sharedPool.importTooLarge'))
  return sources
}
async function submit() {
  if (importing.value) return
  if (defaults.upstream_cost_guard && !costGuardConfigValid(defaults.upstream_cost_guard)) { error.value = t('admin.accounts.costGuard.invalid'); return }
  if (!validOpenAIRPM(openAIRPMLimit.value)) { error.value = t('common.openaiRPM.invalid'); return }
  if (openAIRPMTouched.value && openAIRPMLimit.value && !openAIRPMEligible.value) { error.value = t('common.openaiRPM.unsupported'); return }
  if (openaiRequestTimezone.value.trim()) {
    try { new Intl.DateTimeFormat('en-US', { timeZone: openaiRequestTimezone.value.trim() }).format() }
    catch { error.value = t('admin.accounts.requestTimezoneInvalid'); return }
  }
  if (!exclusive.value && !canConsent.value) { error.value = t('sharedPool.settlementRequired'); return }
  const cooldownError = dailyCooldownValidationError(dailyCooldown.value)
  if (cooldownError) { error.value = t(cooldownError); result.value = null; return }
  importing.value = true; error.value = ''; result.value = null
  try {
    const cooldown = dailyCooldownChanged.value || props.initialDefaults?.daily_cooldown !== undefined
      ? { daily_cooldown: withDailyCooldownExtra(undefined, dailyCooldown.value).daily_cooldown } : {}
    const input: SharedImportInput = { sources: await getSources(), defaults: { ...defaults, ...(exclusive.value || defaults.exclusive !== undefined ? { exclusive: exclusive.value } : {}), enabled: !exclusive.value, dispatch_consent: !exclusive.value, ...cooldown, name: defaults.name?.trim(),
      web_search_emulation: gatewayOptions.value.web_search_emulation,
      ...(modelCapabilities.value.image_input_models !== undefined ? { image_input_models: [...modelCapabilities.value.image_input_models] } : {}),
      ...(openAIRPMEligible.value && openAIRPMLimit.value !== null ? { openai_rpm_limit: openAIRPMLimit.value } : {}),
      ...(openaiRequestTimezone.value.trim() ? { openai_request_timezone: openaiRequestTimezone.value.trim() } : {}),
      prism_browser_enabled: prismEnabled.value, prism_browser_models: prismEnabled.value ? [...prismOptions.value.models] : [],
      ...(imageSizeTiers.value.length !== 3 || initialDefaults.openai_image_size_tiers !== undefined ? {openai_image_size_tiers: [...imageSizeTiers.value]} : {}),
      ...(defaults.excel_bps_enabled ? { excel_bps_options: sharedExcelBPSOptions(excelBPSOptions.value) } : {}) } }
    // 混合平台文件由后端逐账号应用规则，不能按整批 VM 默认清掉本地账号的设置。
    delete input.defaults.execution_mode
    delete input.defaults.vm2api_connection_id
    if (codexCompression.value !== undefined && props.config.platforms.includes('openai')) input.defaults.codex_request_compression = codexCompression.value
    else delete input.defaults.codex_request_compression
    if (modelCapabilities.value.image_input_models === undefined) delete input.defaults.image_input_models
    if (modelCapabilities.value.openai_chat_session_id === undefined || !props.config.platforms.includes('openai')) delete input.defaults.openai_chat_session_id
    else input.defaults.openai_chat_session_id = modelCapabilities.value.openai_chat_session_id
    if (defaults.account_scheduling_threshold === undefined || !schedulingThresholdEligible.value) delete input.defaults.account_scheduling_threshold
    const payload = JSON.stringify(input)
    // 网络失败重试沿用同一请求号；凭证只在弹窗内存中保留。
    if (payload !== lastPayload) {
      operationKey = `shared-import-${globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`}`
      lastPayload = payload
    }
    result.value = await sharedPoolAPI.importAccounts(input, operationKey)
    lastPayload = ''
    if (result.value.created) emit('imported')
    if (result.value.created > 0 && result.value.failed === 0) {
      app.showSuccess(t('sharedPool.importResult', { success: result.value.created, failed: 0 }))
      if (result.value.warnings.length) app.showWarning(result.value.warnings.join('\n'))
      emit('close')
    }
  } catch (cause: unknown) { error.value = (cause as Error).message || t('sharedPool.actionFailed') }
  finally { importing.value = false }
}
function close() { if (!importing.value) emit('close') }
onBeforeUnmount(() => { files.value = []; content.value = ''; lastPayload = ''; operationKey = '' })
</script>
