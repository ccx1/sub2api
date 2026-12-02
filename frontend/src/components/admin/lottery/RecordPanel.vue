<template>
  <section class="card overflow-hidden">
    <div class="flex flex-wrap items-center gap-3 p-4"><h2 class="mr-auto text-base font-medium">{{ t(`lottery.admin.${kind}Title`) }}</h2><label class="sr-only" :for="`${kind}-user-filter`">{{ t('lottery.admin.userId') }}</label><input :id="`${kind}-user-filter`" v-model="userFilter" :data-testid="`${kind}-user-filter`" class="input w-40" type="number" min="1" :placeholder="t('lottery.admin.userId')" @keyup.enter="reload"><select v-if="kind === 'records'" v-model="status" data-testid="record-status" class="input w-40" :aria-label="t('lottery.common.status')" @change="reload"><option value="">{{ t('lottery.common.all') }}</option><option value="pending">{{ t('lottery.status.pending') }}</option><option value="fulfilled">{{ t('lottery.status.fulfilled') }}</option><option value="none">{{ t('lottery.status.none') }}</option></select><button class="btn btn-secondary" :disabled="loading" :data-testid="`${kind}-reload`" @click="reload">{{ t('lottery.common.refresh') }}</button></div>
    <p v-if="error" role="alert" class="px-5 pb-3 text-sm text-[var(--danger)]">{{ error }}</p>
    <DataTable :columns="columns" :data="rows" :loading="loading">
      <template #cell-user="{ row }"><div>#{{ row.user_id ?? '—' }}</div><div class="text-xs text-[var(--text-soft)]">{{ row.masked_account }}</div></template>
      <template #cell-created_at="{ row }">{{ formatDateTime(row.drawn_at || row.created_at) }}</template>
      <template #cell-prize="{ row }"><div>{{ row.prize.name }}<span v-if="row.prize.guarantee_mode" class="ml-2 text-xs text-[var(--primary)]">{{ t('lottery.user.guaranteed') }}</span></div><div v-if="row.prize.description" class="max-w-72 whitespace-normal text-xs text-[var(--text-soft)]">{{ row.prize.description }}</div><div v-if="row.error" class="max-w-72 whitespace-normal text-xs text-[var(--danger)]">{{ row.error }}</div></template>
      <template #cell-fragments="{ row }"><span>{{ row.fragments }} {{ row.source_fragment_name || row.source_fragment_id || t('lottery.admin.defaultFragmentName') }}</span></template>
      <template #cell-reward="{ row }"><span v-if="row.reward_type === 'fragment'">{{ row.target_fragment_count }} {{ row.target_fragment_name || row.target_fragment_id }}</span><span v-else>{{ formatCreditValue(row.balance) }}</span></template>
      <template #cell-status="{ row }"><span :class="row.status === 'pending' ? 'text-[var(--warning)]' : 'text-[var(--success)]'">{{ t(`lottery.status.${row.status}`) }}</span></template>
      <template #cell-balance="{ row }">{{ formatCreditValue(row.balance) }}</template>
      <template #cell-action="{ row }"><button v-if="row.status === 'pending'" class="btn btn-secondary btn-sm" :disabled="!!fulfilling" :data-testid="`fulfill-${row.id}`" @click="confirming = row">{{ t(row.prize.type === 'custom' ? 'lottery.admin.confirmManual' : 'lottery.admin.retryFulfill') }}</button><span v-else class="text-xs text-[var(--text-soft)]">—</span></template>
    </DataTable>
    <Pagination v-if="total > 0" :page="page" :page-size="pageSize" :total="total" @update:page="changePage" @update:pageSize="changeSize" />
    <BaseDialog :show="!!confirming" :title="t('lottery.admin.fulfillTitle')" width="normal" :close-on-escape="!fulfilling" :close-on-click-outside="!fulfilling" :show-close-button="!fulfilling" @close="!fulfilling && (confirming = null)"><p class="text-sm">{{ t(confirming?.prize.type === 'custom' ? 'lottery.admin.manualConfirmHint' : 'lottery.admin.retryHint') }}</p><p class="mt-3 font-medium">{{ confirming?.prize.name }}</p><p v-if="actionError" role="alert" class="mt-3 text-sm text-[var(--danger)]">{{ actionError }}</p><template #footer><button class="btn btn-secondary" :disabled="!!fulfilling" @click="confirming = null">{{ t('lottery.common.cancel') }}</button><button class="btn btn-primary" data-testid="fulfill-confirm" :disabled="!!fulfilling" @click="fulfill">{{ t('lottery.common.confirm') }}</button></template></BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { formatCreditValue } from '@/utils/creditDisplay'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { Column } from '@/components/common/types'
import type { DrawRecord, ExchangeRecord, GrantRecord, RewardStatus } from '@/features/lottery/types'
import adminLotteryAPI from '@/api/admin/lottery'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage as getErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
const props = defineProps<{ kind: 'records' | 'grants' | 'exchanges' }>()
const { t } = useI18n(), app = useAppStore()
const rows = ref<Array<DrawRecord | GrantRecord | ExchangeRecord>>([])
const loading = ref(false), error = ref(''), userFilter = ref(''), status = ref<RewardStatus | ''>('')
const page = ref(1), pageSize = ref(20), total = ref(0), fulfilling = ref<number | null>(null)
const confirming = ref<DrawRecord | null>(null), actionError = ref('')
const actionKeys = new Map<number, string>()
let generation = 0
const columns = computed<Column[]>(() => {
  const base = [{ key: 'id', label: t('lottery.common.id') }, { key: 'user', label: t('lottery.admin.user') }]
  if (props.kind === 'records') return [...base, { key: 'prize', label: t('lottery.admin.prizeName') }, { key: 'status', label: t('lottery.common.status') }, { key: 'config_version', label: t('lottery.admin.configVersion') }, { key: 'created_at', label: t('lottery.common.time') }, { key: 'action', label: t('lottery.common.actions') }]
  if (props.kind === 'grants') return [...base, { key: 'count', label: t('lottery.admin.grantCount') }, { key: 'reason', label: t('lottery.admin.reason') }, { key: 'operator_id', label: t('lottery.admin.operator') }, { key: 'created_at', label: t('lottery.common.time') }]
  return [...base, { key: 'fragments', label: t('lottery.admin.exchangeSource') }, { key: 'reward', label: t('lottery.admin.exchangeReceived') }, { key: 'rule_version', label: t('lottery.admin.configVersion') }, { key: 'status', label: t('lottery.common.status') }, { key: 'created_at', label: t('lottery.common.time') }]
})
async function load() {
  const request = ++generation
  if (userFilter.value && !/^[1-9]\d*$/.test(userFilter.value)) { loading.value = false; rows.value = []; total.value = 0; error.value = t('lottery.admin.errors.userRequired'); return }
  loading.value = true; error.value = ''
  try {
    const params = { page: page.value, page_size: pageSize.value, user_id: userFilter.value ? Number(userFilter.value) : undefined, ...(props.kind === 'records' ? { status: status.value } : {}) }
    const result = await (props.kind === 'records' ? adminLotteryAPI.getRecords(params) : props.kind === 'grants' ? adminLotteryAPI.getGrants(params) : adminLotteryAPI.getExchanges(params))
    if (request !== generation) return
    rows.value = result.items; total.value = result.total
  } catch (err) { if (request === generation) { rows.value = []; total.value = 0; error.value = getErrorMessage(err, t('lottery.common.failed')); app.showError(error.value) } }
  finally { if (request === generation) loading.value = false }
}
function reload() { page.value = 1; return load() }
function changePage(value: number) { page.value = value; void load() }
function changeSize(value: number) { pageSize.value = value; void reload() }
async function fulfill() {
  if (!confirming.value || fulfilling.value) return
  const record = confirming.value
  const key = actionKeys.get(record.id) ?? crypto.randomUUID(); actionKeys.set(record.id, key)
  fulfilling.value = record.id; actionError.value = ''
  try { await adminLotteryAPI.fulfill(record.id, key); actionKeys.delete(record.id); confirming.value = null; app.showSuccess(t('lottery.admin.fulfillSuccess')); await load() }
  catch (err) { actionError.value = getErrorMessage(err, t('lottery.common.failed')); app.showError(actionError.value) }
  finally { fulfilling.value = null }
}
onMounted(load)
onUnmounted(() => { generation++ })
defineExpose({ reload })
</script>
