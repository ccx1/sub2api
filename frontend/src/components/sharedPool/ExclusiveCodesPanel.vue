<template>
  <section class="space-y-4" data-test="exclusive-codes-panel">
    <form class="flex flex-wrap items-end gap-3" @submit.prevent="searchCodes">
      <label class="min-w-0 flex-1"><span class="input-label">{{ t('common.search') }}</span><input v-model="search" class="input" :placeholder="t('sharedPool.exclusive.code')" /></label>
      <label><span class="input-label">{{ t('sharedPool.exclusive.status') }}</span><select v-model="status" class="input" data-test="code-status-filter" :disabled="loading" @change="searchCodes"><option value="">{{ t('common.all') }}</option><option v-for="state in states" :key="state" :value="state">{{ t(`sharedPool.exclusive.statuses.${state}`) }}</option></select></label>
      <label><span class="input-label">{{ t('sharedPool.platform') }}</span><select v-model="platform" class="input" data-test="code-platform-filter" :disabled="loading" @change="searchCodes"><option value="">{{ t('common.all') }}</option><option v-for="value in sharedPlatforms" :key="value" :value="value">{{ sharedPlatformNames[value] }}</option></select></label>
      <label class="flex items-center gap-2 py-2 text-sm"><input v-model="remainingOnly" type="checkbox" class="h-4 w-4 rounded" data-test="code-remaining-filter" :disabled="loading" @change="searchCodes" />{{ t('sharedPool.exclusive.remainingOnly') }}</label>
      <button class="btn btn-secondary" :disabled="loading">{{ t('common.search') }}</button>
      <button type="button" class="btn btn-secondary" :disabled="loading || !selected.length" @click="adjusting = { ids: [...selected] }">{{ t('sharedPool.exclusive.batch') }} ({{ selected.length }})</button>
      <button type="button" class="btn btn-primary" @click="generating = true">{{ t('sharedPool.exclusive.generate') }}</button>
    </form>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <p v-if="loading" role="status" class="py-8 text-center">{{ t('common.loading') }}</p>
    <div v-else class="table-container overflow-x-auto">
      <table class="w-full min-w-[900px] text-left text-sm">
        <thead><tr class="border-b dark:border-dark-600"><th class="p-3"><input type="checkbox" :checked="allSelected" :aria-label="t('common.selectAll')" @change="selectVisible(($event.target as HTMLInputElement).checked)" /></th><th class="p-3">{{ t('sharedPool.exclusive.code') }}</th><th class="p-3">{{ t('sharedPool.platform') }}</th><th class="p-3">{{ t('sharedPool.exclusive.usage') }}</th><th class="p-3">{{ t('sharedPool.exclusive.serviceExpiry') }}</th><th class="p-3">{{ t('sharedPool.exclusive.status') }}</th><th class="p-3">{{ t('common.actions') }}</th></tr></thead>
        <tbody><tr v-for="item in items" :key="item.id" class="border-b align-top dark:border-dark-700" :data-test="`exclusive-code-${item.id}`">
          <td class="p-3"><input v-model="selected" type="checkbox" :value="item.id" :aria-label="`${t('sharedPool.exclusive.code')} #${item.id}`" /></td>
          <td class="p-3"><code class="break-all">{{ item.code }}</code><p class="mt-1 text-xs text-gray-500">{{ t('sharedPool.exclusive.boundUser') }}: {{ item.bound_user_id ?? '—' }}</p><p v-if="item.notes" class="max-w-56 break-words text-xs text-gray-500">{{ item.notes }}</p></td>
          <td class="p-3"><p>{{ item.platform }} · {{ item.tiers?.join(', ') || t('sharedPool.exclusive.allTiers') }}</p><p class="mt-1 text-xs text-gray-500">{{ item.validity_days }} {{ t('sharedPool.exclusive.validityDays') }} · {{ t(item.with_proxy ? 'sharedPool.exclusive.withProxy' : 'sharedPool.exclusive.withoutProxy') }}</p></td>
          <td class="p-3 tabular-nums">{{ item.used_activations }} / {{ item.max_activations }}</td>
          <td class="p-3"><p>{{ item.service_expires_at ? formatDateTime(item.service_expires_at) : '—' }}</p><p class="mt-1 text-xs text-gray-500">{{ t('sharedPool.exclusive.deadline') }}: {{ item.expires_at ? formatDateTime(item.expires_at) : '—' }}</p></td>
          <td class="p-3">{{ t(`sharedPool.exclusive.statuses.${item.status}`) }}</td>
          <td class="p-3"><div class="flex flex-wrap gap-2"><button class="btn btn-secondary btn-sm" :disabled="item.status === 'expired'" @click="adjusting = { ids: [item.id], code: item }">{{ t('sharedPool.exclusive.adjust') }}</button><button class="btn btn-secondary btn-sm" @click="details = item.id">{{ t('sharedPool.exclusive.details') }}</button></div></td>
        </tr><tr v-if="!items.length"><td colspan="7" class="p-10 text-center text-gray-500">{{ t('sharedPool.exclusive.noItems') }}</td></tr></tbody>
      </table>
    </div>
    <Pagination v-if="total > 20" :page="page" :page-size="20" :total="total" :show-page-size-selector="false" @update:page="changePage" />
    <ExclusiveCodeForm v-if="generating" @close="generating = false" @saved="generated" />
    <ExclusiveCodeAdjustDialog v-if="adjusting" :ids="adjusting.ids" :code="adjusting.code" @close="adjusting = null; load()" @saved="adjusted" />
    <ExclusiveActivationDialog v-if="details" :key="details" :code-id="details" @close="details = null" @changed="load" />
    <BaseDialog :show="!!newCodes.length" :title="t('sharedPool.exclusive.generate')" @close="newCodes = []"><textarea :value="newCodes.map(item => item.code).join('\n')" readonly class="input font-mono" rows="8" :aria-label="t('sharedPool.exclusive.codes')" /><p class="input-hint">{{ t('sharedPool.exclusive.noRenewal') }}</p></BaseDialog>
  </section>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import ExclusiveCodeForm from './ExclusiveCodeForm.vue'
import ExclusiveCodeAdjustDialog from './ExclusiveCodeAdjustDialog.vue'
import ExclusiveActivationDialog from './ExclusiveActivationDialog.vue'
import { exclusiveAdminAPI, type ExclusiveCode, type ExclusiveCodeFilters } from '@/api/admin/exclusive'
import type { SharedPlatform } from '@/api/sharedPool'
import { sharedPlatforms, sharedPlatformNames } from './settlementPolicy'
import { formatDateTime } from '@/utils/format'
const { t } = useI18n()
const states = ['unused', 'active', 'used', 'expired', 'disabled']
const items = ref<ExclusiveCode[]>([]), page = ref(1), total = ref(0), loading = ref(false), error = ref('')
const search = ref(''), status = ref(''), applied = ref<ExclusiveCodeFilters>({ search: '', status: '' }), selected = ref<number[]>([])
const platform = ref<SharedPlatform | ''>(''), remainingOnly = ref(false)
const generating = ref(false), adjusting = ref<{ ids: number[]; code?: ExclusiveCode } | null>(null), details = ref<number | null>(null), newCodes = ref<ExclusiveCode[]>([])
let revision = 0
const allSelected = computed(() => items.value.length > 0 && items.value.every(item => selected.value.includes(item.id)))
function selectVisible(checked: boolean) { selected.value = checked ? items.value.map(item => item.id) : [] }
async function load() {
  const request = ++revision; loading.value = true; error.value = ''
  try { const result = await exclusiveAdminAPI.codes(page.value, applied.value); if (request !== revision) return; items.value = result.items || []; total.value = result.total }
  catch (e) { if (request === revision) error.value = (e as Error).message || t('sharedPool.loadFailed') }
  finally { if (request === revision) loading.value = false }
}
function searchCodes() {
  if (loading.value) return
  applied.value = { search: search.value.trim(), status: status.value, ...(platform.value ? { platform: platform.value } : {}), ...(remainingOnly.value ? { remaining_only: true } : {}) }
  page.value = 1; selected.value = []; void load()
}
function changePage(value: number) { if (loading.value) return; page.value = value; selected.value = []; void load() }
function generated(codes: ExclusiveCode[]) { generating.value = false; newCodes.value = codes; selected.value = []; page.value = 1; void load() }
function adjusted() { adjusting.value = null; selected.value = []; void load() }
onMounted(load)
onBeforeUnmount(() => revision++)
</script>
