<template>
  <section class="card min-w-0">
    <form class="flex flex-wrap items-center gap-2 p-4" @submit.prevent="load(1)">
      <select v-if="mode !== 'orders'" v-model="status" class="input w-auto" :aria-label="t('invoice.all')" @change="load(1)">
        <option value="">{{ t('invoice.all') }}</option>
        <option v-for="key in statuses" :key="key" :value="key">{{ t('invoice.status.' + key) }}</option>
      </select>
      <input v-model="keyword" type="search" class="input min-w-0 flex-1 basis-52" maxlength="100"
        :placeholder="searchLabel" :aria-label="searchLabel" @search="!keyword && load(1)" />
      <button class="btn btn-secondary" type="submit" :disabled="loading">
        <Icon name="search" size="sm" />{{ t('common.search') }}
      </button>
      <button type="button" class="btn btn-secondary" :disabled="loading" :aria-label="t('common.refresh')" @click="load(page)">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
      </button>
    </form>

    <div v-if="loading || error || !rows.length" class="flex flex-col items-center gap-3 px-4 py-14 text-sm text-gray-500 dark:text-gray-400" aria-live="polite">
      <Icon :name="loading ? 'refresh' : 'inbox'" size="xl" :class="{ 'animate-spin': loading }" />
      <span v-if="loading">{{ t('common.loading') }}</span>
      <template v-else-if="error">
        <p role="alert">{{ error }}</p>
        <button class="btn btn-secondary" @click="load(page)">{{ t('invoice.retry') }}</button>
      </template>
      <span v-else>{{ t(status || appliedKeyword ? 'invoice.noMatch' : mode === 'orders' ? 'invoice.emptyOrders' : 'invoice.emptyHistory') }}</span>
    </div>

    <ul v-else class="divide-y divide-gray-200/70 border-t border-gray-200/70 dark:divide-white/10 dark:border-white/10">
      <li v-for="row in rows" :key="'id' in row ? row.id : row.order_id"
        class="grid grid-cols-2 items-center gap-3 px-4 py-4 text-sm hover:bg-primary-500/[.035] lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.2fr)_auto]">
        <div class="col-span-2 min-w-0 space-y-1 lg:col-span-1">
          <div class="flex flex-wrap items-center gap-2">
            <strong class="break-all font-medium">{{ 'id' in row ? row.title : row.out_trade_no || '#' + row.order_id }}</strong>
            <span v-if="'id' in row" class="badge" :class="badge[row.status]">{{ t('invoice.status.' + row.status) }}</span>
          </div>
          <p class="break-all text-xs text-gray-500 dark:text-gray-400">
            <template v-if="'id' in row">#{{ row.order_id }} · {{ row.out_trade_no }}</template>
            <template v-else>{{ t(row.order_type === 'balance' ? 'billing.recharge' : 'billing.subscriptions') }} · #{{ row.order_id }}</template>
          </p>
          <p v-if="mode === 'admin' && 'id' in row" class="break-all text-xs">{{ row.email }} · UID {{ row.user_id }}</p>
        </div>
        <div>
          <p class="mb-1 text-xs text-gray-500 dark:text-gray-400">{{ t('invoice.paid') }}</p>
          <strong class="font-medium tabular-nums">¥{{ Number(row.pay_amount).toFixed(2) }}</strong>
        </div>
        <div class="break-words">
          <p class="mb-1 text-xs text-gray-500 dark:text-gray-400">{{ 'id' in row && row.status === 'rejected' && Number(row.fee) > 0 ? t('invoice.refunded') : t('invoice.fee') }}</p>
          <span class="tabular-nums">{{ formatCreditValue(row.fee) }}</span>
        </div>
        <div class="text-xs text-gray-500 dark:text-gray-400">
          <p class="mb-1">{{ 'id' in row ? t('invoice.submittedAt') : t('invoice.completedAt') }}</p>
          {{ new Date('id' in row ? row.created_at : row.completed_at).toLocaleString() }}
        </div>
        <div class="flex flex-wrap justify-end gap-2 max-sm:col-span-2">
          <template v-if="'id' in row">
            <a v-if="row.status === 'issued' && safeInvoiceURL(row.download_url)" :href="row.download_url" target="_blank" rel="noopener noreferrer"
              class="btn btn-secondary"><Icon name="download" size="sm" />{{ t('invoice.download') }}</a>
            <button class="btn" :class="review(row) ? 'btn-primary' : 'btn-secondary'" @click="emit('record', row)">
              {{ t(review(row) ? 'invoice.review' : 'invoice.detail') }}
            </button>
          </template>
          <button v-else class="btn btn-primary" @click="emit('apply', row)">{{ t('invoice.apply') }}</button>
        </div>
      </li>
    </ul>
    <Pagination v-if="total" :total="total" :page="page" :page-size="size" :page-size-options="[10, 20, 50, 100]"
      @update:page="load" @update:page-size="resize" />
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { invoiceAPI, safeInvoiceURL, type InvoiceOrder, type InvoiceRecord } from '@/api/invoice'
import { formatCreditValue } from '@/utils/creditDisplay'
import { extractI18nErrorMessage } from '@/utils/apiError'
import Icon from '@/components/icons/Icon.vue'
import Pagination from '@/components/common/Pagination.vue'

const props = defineProps<{ mode: 'orders' | 'history' | 'admin' }>()
const emit = defineEmits<{ apply: [order: InvoiceOrder], record: [item: InvoiceRecord] }>()
const { t } = useI18n()
const rows = ref<(InvoiceOrder | InvoiceRecord)[]>([])
const statuses = ['pending', 'issued', 'rejected']
const badge = { pending: 'badge-warning', issued: 'badge-success', rejected: 'badge-danger' }
const status = ref('')
const keyword = ref('')
const appliedKeyword = ref('')
const loading = ref(false)
const error = ref('')
const page = ref(1)
const size = ref(10)
const total = ref(0)
const searchLabel = computed(() => t(props.mode === 'orders' ? 'invoice.searchOrders' : 'invoice.searchHistory'))
const review = (row: InvoiceRecord) => props.mode === 'admin' && row.status === 'pending'
let request = 0

async function load(target = page.value) {
  const current = ++request
  loading.value = true
  rows.value = []
  total.value = 0
  error.value = ''
  page.value = target
  appliedKeyword.value = keyword.value.trim()
  const params = { page: target, page_size: size.value, status: status.value || undefined, keyword: appliedKeyword.value || undefined }
  try {
    const { data } = props.mode === 'orders' ? await invoiceAPI.orders(params) : await invoiceAPI.history(props.mode === 'admin', params)
    if (request !== current) return
    const lastPage = Math.max(1, Math.ceil(data.total / size.value))
    if (target > lastPage) return void load(lastPage)
    rows.value = data.items
    total.value = data.total
  } catch (e) {
    if (current === request) error.value = extractI18nErrorMessage(e, t, 'invoice.errors', t('invoice.loadError'))
  } finally {
    if (current === request) loading.value = false
  }
}

function resize(value: number) {
  size.value = value
  void load(1)
}
onMounted(() => load())
defineExpose({ reload: () => load() })
</script>
