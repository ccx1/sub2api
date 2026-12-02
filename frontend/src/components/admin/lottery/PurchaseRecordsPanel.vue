<template>
  <section class="card overflow-hidden" :aria-busy="loading">
    <form class="flex flex-wrap items-end gap-3 p-4" data-testid="purchase-filters" @submit.prevent="applyFilters">
      <h2 class="mr-auto self-center text-base font-medium">{{ t('lottery.admin.purchasesTitle') }}</h2>
      <label class="min-w-0 text-sm" for="purchase-user-filter">
        {{ t('lottery.admin.userId') }}
        <input id="purchase-user-filter" v-model="userFilter" data-testid="purchase-user-filter" class="input mt-1 w-40" inputmode="numeric" :placeholder="t('lottery.admin.userId')">
      </label>
      <label class="min-w-0 flex-1 text-sm sm:max-w-72" for="purchase-email-filter">
        {{ t('lottery.admin.purchaseEmail') }}
        <input id="purchase-email-filter" v-model="emailFilter" data-testid="purchase-email-filter" class="input mt-1 w-full" type="search" :placeholder="t('lottery.admin.purchaseEmailSearch')">
      </label>
      <button type="submit" class="btn btn-secondary" data-testid="purchase-search">{{ t('lottery.common.search') }}</button>
      <button type="button" class="btn btn-secondary" :disabled="loading" data-testid="purchase-refresh" @click="load">{{ t('lottery.common.refresh') }}</button>
    </form>
    <p v-if="error" role="alert" data-testid="purchase-error" class="px-4 pb-3 text-sm text-[var(--danger)]">{{ error }}</p>
    <p v-if="loading" role="status" class="sr-only">{{ t('lottery.common.loading') }}</p>
    <DataTable :columns="columns" :data="rows" :loading="loading">
      <template #cell-user="{ row }">
        <div>#{{ row.user_id }}</div>
        <div class="min-w-40 max-w-80 whitespace-normal break-all text-xs text-[var(--text-soft)]">{{ row.user_email || '—' }}</div>
      </template>
      <template #cell-cost="{ row }"><span class="text-[var(--danger)]">{{ formatCreditValue('-' + formatBalance(row.cost)) }}</span></template>
      <template #cell-balance_after="{ row }">{{ formatCreditValue(formatBalance(row.balance_after)) }}</template>
      <template #cell-created_at="{ row }">{{ formatDateTime(row.created_at) }}</template>
      <template #empty><p v-if="!error" data-testid="purchase-empty" class="p-8 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.noPurchases') }}</p></template>
    </DataTable>
    <Pagination v-if="total > 0" :page="page" :page-size="pageSize" :total="total" @update:page="changePage" @update:pageSize="changeSize" />
  </section>
</template>

<script setup lang="ts">
import { formatCreditValue } from '@/utils/creditDisplay'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import type { Column } from '@/components/common/types'
import type { PurchaseListParams, PurchaseRecord } from '@/features/lottery/types'
import { formatBalance } from '@/features/lottery/money'
import adminLotteryAPI from '@/api/admin/lottery'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'

const { t } = useI18n()
const rows = ref<PurchaseRecord[]>([]), loading = ref(false), error = ref('')
const userFilter = ref(''), emailFilter = ref('')
const page = ref(1), pageSize = ref(20), total = ref(0)
let filters: Pick<PurchaseListParams, 'user_id' | 'search'> = {}
let generation = 0
const columns = computed<Column[]>(() => [
  { key: 'id', label: t('lottery.common.id') },
  { key: 'user', label: t('lottery.admin.user') },
  { key: 'count', label: t('lottery.admin.purchaseCount') },
  { key: 'cost', label: t('lottery.admin.purchaseDeducted') },
  { key: 'balance_after', label: t('lottery.admin.purchaseBalanceAfter') },
  { key: 'config_version', label: t('lottery.admin.configVersion') },
  { key: 'created_at', label: t('lottery.common.time') }
])

async function load() {
  const request = ++generation
  loading.value = true; error.value = ''; rows.value = []; total.value = 0
  try {
    const result = await adminLotteryAPI.getPurchases({ ...filters, page: page.value, page_size: pageSize.value })
    if (request !== generation) return
    rows.value = result.items; total.value = result.total
  } catch (err) {
    if (request === generation) error.value = extractApiErrorMessage(err, t('lottery.common.failed'))
  } finally {
    if (request === generation) loading.value = false
  }
}

function applyFilters() {
  const value = userFilter.value.trim(), id = Number(value)
  if (value && (!/^[1-9]\d*$/.test(value) || !Number.isSafeInteger(id))) {
    generation++; loading.value = false; rows.value = []; total.value = 0
    error.value = t('lottery.admin.purchaseUserInvalid')
    return
  }
  filters = { user_id: value ? id : undefined, search: emailFilter.value.trim() || undefined }
  page.value = 1
  void load()
}
function changePage(value: number) { page.value = value; void load() }
function changeSize(value: number) { pageSize.value = value; page.value = 1; void load() }
onMounted(load)
onUnmounted(() => { generation++ })
</script>
