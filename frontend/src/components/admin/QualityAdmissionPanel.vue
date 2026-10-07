<template>
  <section class="min-w-0 space-y-5 text-gray-900 dark:text-gray-100" aria-labelledby="admission-title">
    <header class="flex flex-wrap items-start justify-between gap-4">
      <div class="min-w-0"><h2 id="admission-title" class="text-xl font-semibold">{{ t('qualityAdmission.title') }}</h2><p class="mt-1.5 max-w-4xl text-sm leading-relaxed text-gray-500 dark:text-gray-400">{{ t('qualityAdmission.description') }}</p></div>
      <button class="btn btn-secondary inline-flex items-center gap-2" data-testid="admission-refresh" :disabled="loading || saving" :title="t('qualityAdmission.refreshHint')" @click="loadSnapshot()"><Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />{{ t('qualityAdmission.refresh') }}</button>
    </header>
    <p class="text-sm leading-relaxed text-gray-500 dark:text-gray-400">{{ t('qualityAdmission.scope') }}</p>
    <div v-if="loadError" role="alert" class="flex flex-wrap items-center gap-3 rounded-lg bg-red-50 p-4 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">{{ loadError }}<button class="underline" :disabled="loading" @click="loadSnapshot()">{{ t('qualityAdmission.retry') }}</button></div>
    <p v-if="loading && !snapshot" role="status" class="py-8 text-center text-sm text-gray-500">{{ t('qualityAdmission.loading') }}</p>
    <template v-if="snapshot && form">
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-5">
        <div v-for="key in summaryKeys" :key="key" class="card min-w-0 px-4 py-3"><span class="text-xs text-gray-500 dark:text-gray-400">{{ t(`qualityAdmission.${key}`) }}</span><strong class="mt-1 block text-2xl font-semibold tabular-nums">{{ snapshot.summary[key] }}<small v-if="key === 'members'" class="text-sm font-normal text-gray-400"> / {{ snapshot.policy.max_members }}</small></strong></div>
      </div>
      <form class="card min-w-0 space-y-4 p-4 sm:p-5" data-testid="admission-form" novalidate @submit.prevent="save">
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
          <span class="rounded-md px-2 py-1 font-medium" :class="snapshot.policy.enabled ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300' : 'bg-gray-100 dark:bg-dark-800'" data-testid="admission-persisted-state">{{ t(snapshot.policy.enabled ? 'qualityAdmission.enabledState' : 'qualityAdmission.disabledState') }}</span>
          <span>{{ snapshot.policy.activated_at ? t('qualityAdmission.activatedAt', { time: date(snapshot.policy.activated_at) }) : t('qualityAdmission.notActivated') }}</span>
        </div>
        <div v-if="groupsError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ groupsError }} <button type="button" class="underline" :disabled="groupsLoading" @click="loadGroups">{{ t('qualityAdmission.retry') }}</button></div>
        <QualityAdmissionFields v-model="form" :groups="groups" :models="models" :judge-models="judgeModels" :disabled="saving" />
        <p v-if="modelsError || judgeModelsError" role="status" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qualityAdmission.modelsUnavailable') }}</p>
        <p v-if="validationError" role="alert" class="text-sm text-amber-700 dark:text-amber-300">{{ validationError }}</p>
        <div v-if="conflict" role="alert" class="space-y-2 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm text-amber-800 dark:border-amber-900 dark:bg-amber-950/30 dark:text-amber-300"><p>{{ t('qualityAdmission.conflict') }}</p><button type="button" data-testid="admission-reload-policy" :disabled="loading || saving" class="underline" @click="loadSnapshot(snapshot.page, true)">{{ t('qualityAdmission.reloadPolicy') }}</button></div>
        <p v-else-if="saveError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ saveError }}</p>
        <div class="flex flex-wrap items-center justify-end gap-3"><span v-if="saved" role="status" class="text-sm text-emerald-700 dark:text-emerald-300">{{ t('qualityAdmission.saved') }}</span><button type="submit" data-testid="admission-save" class="btn btn-primary" :disabled="saving || loading || conflict || !!validationError">{{ t(saving ? 'qualityAdmission.saving' : 'qualityAdmission.save') }}</button></div>
      </form>
      <QualityAdmissionRecords :items="snapshot.items" :total="snapshot.total" :page="snapshot.page" :page-size="snapshot.page_size" :loading="loading" :required-passes="snapshot.policy.required_passes" :max-attempts="snapshot.policy.max_attempts" @page="loadSnapshot($event)" />
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { admissionNumericFields, getQualityAdmission, saveQualityAdmission, type QualityAdmissionPolicy, type QualityAdmissionSnapshot } from '@/api/admin/qualityAdmission'
import * as groupsAPI from '@/api/admin/groups'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup } from '@/types'
import QualityAdmissionFields from './QualityAdmissionFields.vue'
import QualityAdmissionRecords from './QualityAdmissionRecords.vue'

const { t } = useI18n()
const snapshot = ref<QualityAdmissionSnapshot | null>(null)
const form = ref<QualityAdmissionPolicy | null>(null)
const groups = ref<AdminGroup[]>([])
const models = ref<string[]>([]), judgeModels = ref<string[]>([])
const loading = ref(false), saving = ref(false), saved = ref(false), conflict = ref(false)
const loadError = ref(''), saveError = ref(''), groupsError = ref('')
const groupsLoading = ref(false), modelsError = ref(false), judgeModelsError = ref(false)
const summaryKeys = ['members', 'managed_members', 'standby', 'checking', 'failed'] as const
let alive = true, snapshotRequest = 0, judgeRequest = 0
const clone = (policy: QualityAdmissionPolicy): QualityAdmissionPolicy => ({ ...policy, judge: policy.judge ? { ...policy.judge } : null })
const date = (value: string) => new Date(value).toLocaleString()
const bytes = (value = '') => new TextEncoder().encode(value).length
const validationError = computed(() => {
  const policy = form.value
  if (!policy) return ''
  const invalid = admissionNumericFields.find(field => !Number.isInteger(policy[field.key]) || policy[field.key] < field.min || policy[field.key] > field.max)
  if (invalid) return t('qualityAdmission.invalidRange', { field: t(`qualityAdmission.fields.${invalid.key}`), min: invalid.min, max: invalid.max })
  if (policy.max_attempts < policy.required_passes) return t('qualityAdmission.invalidAttempts')
  if (!['minimal', 'low', 'medium', 'high', 'xhigh'].includes(policy.reasoning_effort)) return t('qualityAdmission.invalidEffort')
  if (bytes(policy.model_id) > 100 || bytes(policy.prompt) > 32000 || bytes(policy.expected_answer) > 4000 || bytes(policy.judge?.model_id) > 100 || bytes(policy.judge?.prompt) > 16000) return t('qualityAdmission.invalidText')
  if (/[*\r\n\t]/.test(policy.model_id) || /[*\r\n\t]/.test(policy.judge?.model_id || '')) return t('qualityAdmission.invalidModel')
  if (policy.judge && (!policy.judge.group_id || !policy.judge.model_id.trim() || !policy.judge.prompt.trim())) return t('qualityAdmission.missingConfig')
  if (!policy.enabled) return ''
  if (!policy.model_id.trim() || !policy.prompt.trim() || !policy.expected_answer.trim() || !policy.judge?.group_id || !policy.judge.model_id.trim() || !policy.judge.prompt.trim()) return t('qualityAdmission.missingConfig')
  if (!groups.value.some(g => g.id === policy.target_group_id && g.status === 'active' && g.platform === 'openai' && g.subscription_type === 'standard') || !groups.value.some(g => g.id === policy.judge?.group_id && g.status === 'active')) return t('qualityAdmission.invalidGroup')
  return ''
})

async function loadSnapshot(page = snapshot.value?.page || 1, replaceDraft = false) {
  const request = ++snapshotRequest
  loading.value = true
  loadError.value = ''
  try {
    const next = await getQualityAdmission(page, 20)
    if (!alive || request !== snapshotRequest) return
    snapshot.value = next
    if (!form.value || replaceDraft) {
      form.value = clone(next.policy)
      conflict.value = false
      saveError.value = ''
    } else if (next.policy.revision !== form.value.revision) conflict.value = true
  } catch (error) {
    if (alive && request === snapshotRequest) loadError.value = extractApiErrorMessage(error, t('qualityAdmission.loadFailed'))
  } finally { if (alive && request === snapshotRequest) loading.value = false }
}

async function loadGroups() {
  if (groupsLoading.value) return
  groupsLoading.value = true
  groupsError.value = ''
  try { const result = await groupsAPI.getAllIncludingInactive(); if (alive) groups.value = result }
  catch (error) { if (alive) groupsError.value = extractApiErrorMessage(error, t('qualityAdmission.groupsUnavailable')) }
  finally { if (alive) groupsLoading.value = false }
}

async function loadModels() {
  try { const result = await groupsAPI.getModelAllowlistCandidates(0, 'openai'); if (alive) models.value = result }
  catch { if (alive) modelsError.value = true }
}

async function loadJudgeModels(id: number) {
  const request = ++judgeRequest
  judgeModels.value = []
  judgeModelsError.value = false
  if (!id) return
  try { const result = await groupsAPI.getModelAllowlistCandidates(id); if (alive && request === judgeRequest) judgeModels.value = result }
  catch { if (alive && request === judgeRequest) judgeModelsError.value = true }
}

async function save() {
  if (saving.value || loading.value || conflict.value || !form.value || validationError.value) return
  saving.value = true
  saved.value = false
  saveError.value = ''
  try {
    const policy = await saveQualityAdmission(clone(form.value))
    if (!alive) return
    form.value = clone(policy)
    if (snapshot.value) snapshot.value.policy = clone(policy)
    saved.value = true
    await loadSnapshot()
  } catch (error) {
    if (!alive) return
    const status = (error as { status?: number; response?: { status?: number } })?.status ?? (error as { response?: { status?: number } })?.response?.status
    conflict.value = status === 409
    saveError.value = extractApiErrorMessage(error, t('qualityAdmission.saveFailed'))
  } finally { if (alive) saving.value = false }
}

watch(() => form.value?.judge?.group_id || 0, id => { void loadJudgeModels(id) })
watch(form, () => { saved.value = false }, { deep: true, flush: 'sync' })
onMounted(() => { void loadSnapshot(); void loadGroups(); void loadModels() })
onBeforeUnmount(() => { alive = false; snapshotRequest++; judgeRequest++ })
</script>
