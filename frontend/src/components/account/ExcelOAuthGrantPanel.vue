<template>
  <fieldset class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600" :disabled="busy" data-testid="excel-oauth-grant">
    <legend class="px-1 text-sm font-medium">{{ t('admin.accounts.excelGrant.title') }}</legend>
    <p class="input-hint">{{ t('admin.accounts.excelGrant.hint') }}</p>
    <ExcelBPSCredentialStatus :state="state" />
    <ExcelOAuthAutoAuthorization :account-id="accountId" :active="active" />
    <p v-if="error" role="alert" class="break-words text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <p v-if="saved" role="status" class="text-sm text-green-600">{{ t('admin.accounts.excelGrant.saved') }}</p>
    <label class="block">
      <span class="input-label">{{ t('admin.accounts.excelGrant.json') }}</span>
      <textarea v-model="draft" class="input font-mono text-xs" rows="4" autocomplete="off" spellcheck="false" data-testid="excel-grant-json" />
    </label>
    <div class="flex flex-wrap gap-2">
      <button type="button" class="btn btn-secondary" @click="refresh">{{ t('common.refresh') }}</button>
      <button type="button" class="btn btn-primary" :disabled="!state || !draft.trim()" data-testid="excel-grant-save" @click="save">{{ t(busy ? 'common.saving' : 'common.save') }}</button>
    </div>
  </fieldset>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import ExcelBPSCredentialStatus from './ExcelBPSCredentialStatus.vue'
import ExcelOAuthAutoAuthorization from './ExcelOAuthAutoAuthorization.vue'
import { getExcelOAuthState, saveExcelOAuthGrant, type ExcelOAuthState } from '@/api/admin/excelOAuth'

const props = withDefaults(defineProps<{ accountId: number; active?: boolean }>(), { active: true })
const { t } = useI18n()
const state = ref<ExcelOAuthState | null>(null)
const draft = ref(''), error = ref(''), busy = ref(false), saved = ref(false)
let generation = 0
let controller: AbortController | null = null
const errorText = (cause: unknown) => cause && typeof cause === 'object' && 'message' in cause && typeof cause.message === 'string' ? cause.message : t('admin.accounts.excelGrant.failed')
function reset() {
  generation++; controller?.abort(); controller = null
  state.value = null; draft.value = ''; error.value = ''; saved.value = false; busy.value = false
}
async function refresh() {
  if (!props.active || busy.value) return
  const current = ++generation
  controller?.abort(); controller = new AbortController()
  busy.value = true; error.value = ''; saved.value = false
  try {
    const result = await getExcelOAuthState(props.accountId, controller.signal)
    if (current === generation) state.value = result
  } catch (cause) {
    if (current === generation) { state.value = null; error.value = errorText(cause) }
  } finally { if (current === generation) busy.value = false }
}
async function save() {
  if (!props.active || busy.value || !state.value) return
  let credentials: Record<string, unknown>
  try {
    const value: unknown = JSON.parse(draft.value)
    if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error()
    const raw = 'credentials' in value ? value.credentials : value
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) throw new Error()
    credentials = raw as Record<string, unknown>
  } catch { error.value = t('admin.accounts.excelGrant.invalidJSON'); return }
  const current = ++generation
  busy.value = true; error.value = ''; saved.value = false
  try {
    const result = await saveExcelOAuthGrant(props.accountId, state.value.revision, credentials)
    if (current === generation) { state.value = result; draft.value = ''; saved.value = true }
  } catch (cause) {
    if (current === generation) { error.value = errorText(cause); state.value = null }
  } finally { if (current === generation) busy.value = false }
}
watch(() => [props.accountId, props.active], () => { reset(); if (props.active) void refresh() }, { immediate: true })
onBeforeUnmount(reset)
</script>
