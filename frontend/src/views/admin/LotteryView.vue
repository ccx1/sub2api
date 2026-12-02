<template>
  <AppLayout>
    <div class="space-y-5">
      <header class="flex flex-wrap items-start justify-between gap-4"><div><h1 class="text-2xl font-medium">{{ t('lottery.admin.heading') }}</h1><p class="mt-2 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.subtitle') }}</p></div><div class="flex gap-3"><button class="btn btn-secondary" data-testid="reload-config" :disabled="loading || saving" @click="requestReload">{{ t('lottery.common.reload') }}</button><button v-if="draft && configTab" class="btn btn-primary" data-testid="save-config" :disabled="loading || saving" @click="save">{{ t(saving ? 'lottery.common.saving' : 'lottery.common.save') }}</button></div></header>
      <p v-if="error" role="alert" data-testid="config-error" class="rounded-md border border-[var(--border)] bg-[var(--surface-subtle)] p-3 text-sm text-[var(--danger)]">{{ error }}</p>
      <p v-if="groupError" role="alert" class="text-sm text-[var(--danger)]">{{ groupError }} <button class="underline" @click="loadGroups">{{ t('lottery.common.retry') }}</button></p>
      <div v-if="draft" class="flex flex-wrap items-center gap-3 text-xs text-[var(--text-soft)]"><span>{{ t('lottery.admin.configVersionLabel', { version: draft.version }) }}</span><span :class="draft.enabled ? 'text-[var(--success)]' : ''">{{ t(draft.enabled ? 'lottery.admin.enabled' : 'lottery.admin.disabled') }}</span><span v-if="dirty" class="text-[var(--warning)]">{{ t('lottery.admin.unsaved') }}</span></div>
      <nav class="flex gap-5 overflow-x-auto border-b border-[var(--border)]" :aria-label="t('lottery.admin.heading')" role="tablist"><button v-for="item in tabs" :id="`lottery-${item}-tab`" :key="item" :data-testid="`tab-${item}`" type="button" role="tab" :aria-controls="`lottery-${item}-panel`" :aria-selected="tab === item" class="whitespace-nowrap border-b-2 px-1 pb-3 text-sm" :class="tab === item ? 'border-[var(--primary)] text-[var(--primary)]' : 'border-transparent text-[var(--text-soft)]'" @click="tab = item">{{ t(`lottery.admin.tabs.${item}`) }}</button></nav>
      <div v-if="loading && !draft" class="p-10 text-center text-[var(--text-soft)]">{{ t('lottery.common.loading') }}</div>
      <template v-if="draft">
        <fieldset :disabled="saving" class="min-w-0 space-y-5">
          <div v-show="tab === 'activity'" id="lottery-activity-panel" role="tabpanel" aria-labelledby="lottery-activity-tab"><ActivityEditor v-model="draft" /></div>
          <div v-show="tab === 'prizes'" id="lottery-prizes-panel" role="tabpanel" aria-labelledby="lottery-prizes-tab"><PrizePanel v-model="draft" :groups="groups" /></div>
          <div v-show="tab === 'fragments'" id="lottery-fragments-panel" role="tabpanel" aria-labelledby="lottery-fragments-tab" class="space-y-5"><FragmentEditor v-model="draft" /><RecordPanel v-if="tab === 'fragments'" kind="exchanges" /></div>
        </fieldset>
        <div v-if="tab === 'grants'" id="lottery-grants-panel" role="tabpanel" aria-labelledby="lottery-grants-tab"><GrantPanel /></div>
        <div v-if="tab === 'records'" id="lottery-records-panel" role="tabpanel" aria-labelledby="lottery-records-tab"><RecordPanel kind="records" /></div>
        <div v-if="tab === 'purchases'" id="lottery-purchases-panel" role="tabpanel" aria-labelledby="lottery-purchases-tab"><PurchaseRecordsPanel /></div>
      </template>
      <BaseDialog :show="reloadConfirm" :title="t('lottery.admin.reloadTitle')" width="normal" @close="reloadConfirm = false"><p class="text-sm">{{ t('lottery.admin.reloadHint') }}</p><template #footer><button class="btn btn-secondary" @click="reloadConfirm = false">{{ t('lottery.common.cancel') }}</button><button class="btn btn-primary" data-testid="reload-confirm" @click="reloadConfirm = false; load()">{{ t('lottery.common.confirm') }}</button></template></BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ActivityEditor from '@/components/admin/lottery/ActivityEditor.vue'
import PrizePanel from '@/components/admin/lottery/PrizePanel.vue'
import FragmentEditor from '@/components/admin/lottery/FragmentEditor.vue'
import GrantPanel from '@/components/admin/lottery/GrantPanel.vue'
import RecordPanel from '@/components/admin/lottery/RecordPanel.vue'
import PurchaseRecordsPanel from '@/components/admin/lottery/PurchaseRecordsPanel.vue'
import { cloneConfig, normalizePrize, retryKey, validateConfig } from '@/components/admin/lottery/form'
import { hydrateFragments, normalizeFragments } from '@/components/admin/lottery/fragmentForm'
import type { Config } from '@/features/lottery/types'
import type { AdminGroup } from '@/types'
import adminLotteryAPI from '@/api/admin/lottery'
import groupsAPI from '@/api/admin/groups'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
const { t } = useI18n(), app = useAppStore()
const tabs = ['activity', 'prizes', 'fragments', 'grants', 'records', 'purchases'] as const
const tab = ref<(typeof tabs)[number]>('activity'), draft = ref<Config | null>(null), groups = ref<AdminGroup[]>([])
const loading = ref(false), saving = ref(false), error = ref(''), groupError = ref(''), reloadConfirm = ref(false)
const original = ref(''), mutation = retryKey()
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== original.value)
const configTab = computed(() => ['activity', 'prizes', 'fragments'].includes(tab.value))
async function load() {
  loading.value = true; error.value = ''
  try { const config = hydrateFragments(cloneConfig(await adminLotteryAPI.getConfig())); draft.value = config; original.value = JSON.stringify(config); mutation.clear() }
  catch (err) { error.value = extractApiErrorMessage(err, t('lottery.common.failed')); app.showError(error.value) }
  finally { loading.value = false }
}
async function loadGroups() {
  groupError.value = ''
  try { groups.value = (await groupsAPI.getAll()).filter(group => group.status === 'active' && group.subscription_type === 'subscription') }
  catch (err) { groupError.value = extractApiErrorMessage(err, t('lottery.admin.groupsFailed')) }
}
function requestReload() { if (dirty.value) reloadConfirm.value = true; else void load() }
async function save() {
  if (!draft.value || saving.value) return
  const payload = cloneConfig(draft.value)
  payload.title = payload.title.trim(); payload.rules = payload.rules.trim(); payload.prizes = payload.prizes.map(normalizePrize)
  normalizeFragments(payload)
  const validation = validateConfig(payload)
  if (validation) { error.value = t(`lottery.admin.errors.${validation}`); return }
  if (payload.prizes.some(prize => prize.type === 'subscription' && !groups.value.some(group => group.id === prize.group_id))) { error.value = t('lottery.admin.errors.subscriptionInvalid'); return }
  saving.value = true; error.value = ''
  try { const saved = hydrateFragments(cloneConfig(await adminLotteryAPI.saveConfig(payload, mutation.for(payload)))); draft.value = saved; original.value = JSON.stringify(saved); mutation.clear(); app.showSuccess(t('lottery.admin.saveSuccess')) }
  catch (err) { error.value = extractApiErrorMessage(err, t('lottery.common.failed')); app.showError(error.value) }
  finally { saving.value = false }
}
onMounted(() => { void load(); void loadGroups() })
</script>
