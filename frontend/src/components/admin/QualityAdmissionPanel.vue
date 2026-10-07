<template>
  <section class="min-w-0 space-y-5 text-gray-900 dark:text-gray-100" aria-labelledby="admission-title">
    <header class="flex flex-wrap items-start justify-between gap-4">
      <div class="min-w-0"><h2 id="admission-title" class="text-xl font-semibold">{{ t('qualityAdmission.title') }}</h2><p class="mt-1.5 max-w-4xl text-sm leading-relaxed text-gray-500 dark:text-gray-400">{{ t('qualityAdmission.description') }}</p></div>
      <button class="btn btn-secondary inline-flex items-center gap-2" data-testid="admission-refresh" :disabled="loading || busy" :title="t('qualityAdmission.refreshHint')" @click="loadRules"><Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />{{ t('qualityAdmission.refresh') }}</button>
    </header>
    <p class="text-sm leading-relaxed text-gray-500 dark:text-gray-400">{{ t('qualityAdmission.scope') }}</p>
    <div v-if="listError" role="alert" class="flex flex-wrap items-center gap-3 rounded-lg bg-red-50 p-4 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">{{ listError }}<button class="underline" :disabled="loading" @click="loadRules">{{ t('qualityAdmission.retry') }}</button></div>
    <div class="admission-columns">
      <QualityAdmissionRuleList :rules="rules" :groups="groups" :selected-id="selectedId" :disabled="busy" :loading="listLoading" :can-create="!!defaults" @select="requestSelection({ kind: 'select', id: $event })" @create="requestSelection({ kind: 'new' })" />
      <div class="min-w-0 space-y-4">
        <div v-if="loadError" role="alert" class="rounded-lg bg-red-50 p-4 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">{{ loadError }} <button class="underline" :disabled="loading" @click="loadSnapshot()">{{ t('qualityAdmission.retry') }}</button></div>
        <p v-if="detailLoading && !form" role="status" class="py-8 text-center text-sm text-gray-500">{{ t('qualityAdmission.loading') }}</p>
        <p v-else-if="!form && !loadError" class="card p-6 text-sm leading-relaxed text-gray-500 dark:text-gray-400">{{ t(listLoading ? 'qualityAdmission.loading' : 'qualityAdmission.getStarted') }}</p>
        <div v-if="snapshot" class="grid grid-cols-2 gap-3 sm:grid-cols-3 2xl:grid-cols-5">
          <div v-for="key in summaryKeys" :key="key" class="card min-w-0 px-4 py-3"><span class="text-xs text-gray-500 dark:text-gray-400">{{ t('qualityAdmission.' + key) }}</span><strong class="mt-1 block text-2xl font-semibold tabular-nums">{{ snapshot.summary[key] }}<small v-if="key === 'members'" class="text-sm font-normal text-gray-400"> / {{ snapshot.policy.max_members }}</small></strong></div>
        </div>
        <form v-if="form" class="card min-w-0 space-y-4 p-4 sm:p-5" data-testid="admission-form" novalidate @submit.prevent="save(validationError)">
          <div class="flex flex-wrap items-center justify-between gap-3 text-xs text-gray-500 dark:text-gray-400">
            <div class="flex flex-wrap items-center gap-2"><span class="rounded-md px-2 py-1 font-medium" :class="persisted?.enabled ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300' : 'bg-gray-100 dark:bg-dark-800'" data-testid="admission-persisted-state">{{ t(!form.id ? 'qualityAdmission.unsavedNew' : persisted?.enabled ? 'qualityAdmission.enabledState' : 'qualityAdmission.disabledState') }}</span><span v-if="persisted?.activated_at">{{ t('qualityAdmission.activatedAt', { time: date(persisted.activated_at) }) }}</span><span v-if="dirty">{{ t('qualityAdmission.unsaved') }}</span></div>
            <div v-if="form.id" class="flex gap-3"><button v-if="persisted?.enabled" type="button" class="text-amber-700 disabled:opacity-40 dark:text-amber-300" data-testid="admission-pause" :disabled="busy || loading || dirty || conflict || missing" @click="pause">{{ t('qualityAdmission.pause') }}</button><button type="button" class="text-red-600 disabled:opacity-40 dark:text-red-400" data-testid="admission-delete" :disabled="busy || loading || dirty || conflict || !!persisted?.enabled || missing" :title="t('qualityAdmission.deleteHint')" @click="deleteError = ''; deletePrompt = true">{{ t('qualityAdmission.delete') }}</button></div>
          </div>
          <p v-if="form.id && !form.source_group_id" role="status" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-950/30 dark:text-amber-300">{{ t('qualityAdmission.legacyHint') }}</p>
          <div v-if="groupsError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ groupsError }} <button type="button" class="underline" :disabled="groupsLoading" @click="loadGroups">{{ t('qualityAdmission.retry') }}</button></div>
          <QualityAdmissionFields v-model="form" :groups="groups" :models="models" :judge-models="judgeModels" :disabled="busy || missing" />
          <p v-if="modelsError || judgeModelsError" role="status" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qualityAdmission.modelsUnavailable') }}</p>
          <p v-if="validationError" role="alert" class="text-sm text-amber-700 dark:text-amber-300">{{ validationError }}</p>
          <p v-if="missing" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('qualityAdmission.ruleRemoved') }}</p>
          <div v-else-if="conflict" role="alert" class="space-y-2 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm text-amber-800 dark:border-amber-900 dark:bg-amber-950/30 dark:text-amber-300"><p>{{ t('qualityAdmission.conflict') }}</p><button type="button" data-testid="admission-reload-policy" :disabled="loading || busy" class="underline" @click="loadSnapshot(snapshot?.page || 1, true)">{{ t('qualityAdmission.reloadPolicy') }}</button></div>
          <p v-else-if="saveError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ saveError }}</p>
          <div class="flex flex-wrap items-center justify-end gap-3"><span v-if="saved && !dirty" role="status" class="text-sm text-emerald-700 dark:text-emerald-300">{{ t('qualityAdmission.saved') }}</span><button type="submit" data-testid="admission-save" class="btn btn-primary" :disabled="busy || loading || conflict || missing || !!validationError">{{ t(saving ? 'qualityAdmission.saving' : 'qualityAdmission.save') }}</button></div>
        </form>
        <QualityAdmissionRecords v-if="snapshot" :items="snapshot.items" :total="snapshot.total" :page="snapshot.page" :page-size="snapshot.page_size" :loading="detailLoading" :required-passes="snapshot.policy.required_passes" :max-attempts="snapshot.policy.max_attempts" @page="loadSnapshot($event)" />
      </div>
    </div>
    <BaseDialog :show="!!pendingAction" :title="t('qualityAdmission.unsavedTitle')" width="narrow" @close="pendingAction = null"><p class="text-sm leading-relaxed">{{ t('qualityAdmission.unsavedHint') }}</p><template #footer><div class="flex flex-wrap justify-end gap-2"><button type="button" class="btn btn-secondary" data-testid="admission-keep-editing" @click="pendingAction = null">{{ t('qualityAdmission.keepEditing') }}</button><button type="button" class="btn btn-primary" data-testid="admission-discard-switch" @click="discardAndSwitch">{{ t('qualityAdmission.discardSwitch') }}</button></div></template></BaseDialog>
    <BaseDialog :show="deletePrompt" :title="t('qualityAdmission.deleteTitle')" width="narrow" :close-on-escape="!deleting" @close="!deleting && (deletePrompt = false)"><p class="text-sm leading-relaxed">{{ t('qualityAdmission.deleteConfirm', { name: persisted?.name || '' }) }}</p><p class="mt-2 text-xs leading-relaxed text-gray-500">{{ t('qualityAdmission.deleteHint') }}</p><p v-if="deleteError" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ deleteError }}</p><template #footer><div class="flex justify-end gap-2"><button class="btn btn-secondary" :disabled="deleting" @click="deletePrompt = false">{{ t('qualityAdmission.cancel') }}</button><button class="btn bg-red-600 text-white hover:bg-red-700" :disabled="deleting" data-testid="admission-confirm-delete" @click="remove">{{ t(deleting ? 'qualityAdmission.deleting' : 'qualityAdmission.delete') }}</button></div></template></BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import * as groupsAPI from '@/api/admin/groups'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup } from '@/types'
import QualityAdmissionFields from './QualityAdmissionFields.vue'
import QualityAdmissionRecords from './QualityAdmissionRecords.vue'
import QualityAdmissionRuleList from './QualityAdmissionRuleList.vue'
import { validateAdmissionPolicy } from './QualityAdmissionValidation'
import { useQualityAdmissionRules } from './useQualityAdmissionRules'

const { t } = useI18n()
const { rules, defaults, selectedId, form, snapshot, listLoading, detailLoading, saving, deleting, loading, busy, dirty, persisted, listError, loadError, saveError, deleteError, conflict, missing, saved, deletePrompt, pendingAction, loadRules, loadSnapshot, requestSelection, discardAndSwitch, save, remove } = useQualityAdmissionRules(t)
const groups = ref<AdminGroup[]>([]), models = ref<string[]>([]), judgeModels = ref<string[]>([])
const groupsLoading = ref(false), groupsError = ref(''), modelsError = ref(false), judgeModelsError = ref(false)
const summaryKeys = ['members', 'managed_members', 'standby', 'checking', 'failed'] as const
const validationError = computed(() => validateAdmissionPolicy(form.value, groups.value, t))
const date = (value: string) => new Date(value).toLocaleString()
let alive = true, judgeRequest = 0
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
async function pause() {
  if (!form.value || busy.value || dirty.value) return
  form.value = { ...form.value, enabled: false }
  await save()
}
watch(() => form.value?.judge?.group_id || 0, id => { void loadJudgeModels(id) })
onMounted(() => { void loadRules(); void loadGroups(); void loadModels() })
onBeforeUnmount(() => { alive = false; judgeRequest++ })
</script>

<style scoped>
.admission-columns { display: grid; grid-template-columns: minmax(240px, 290px) minmax(0, 1fr); gap: 20px; align-items: start; }
@media (max-width: 1023px) { .admission-columns { grid-template-columns: minmax(0, 1fr); } }
</style>
