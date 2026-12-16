<template>
  <AppLayout>
    <section class="mx-auto max-w-6xl space-y-5">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t('invoice.title') }}</h1>
        <nav class="flex max-w-full flex-wrap gap-1 rounded-lg bg-gray-100 p-1 dark:bg-white/5" :aria-label="t('invoice.title')">
          <button v-for="tab in tabs" :key="tab" :aria-pressed="mode === tab" class="rounded-md px-3 py-2 text-sm font-medium"
            :class="mode === tab ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500 dark:text-gray-400'"
            @click="mode = tab">{{ t('invoice.' + tab) }}</button>
        </nav>
      </header>
      <div v-if="error" class="card flex flex-wrap items-center gap-3 p-5" role="alert">
        {{ error }}<button class="btn btn-secondary" @click="load">{{ t('invoice.retry') }}</button>
      </div>
      <template v-else-if="config">
        <section v-if="mode === 'orders'" class="card space-y-2 p-5 text-sm">
          <h2 class="flex items-center gap-2 font-semibold">
            <Icon name="infoCircle" size="md" class="text-primary-500" />{{ t('invoice.instructions') }}
          </h2>
          <p v-if="config.instructions" class="max-h-52 overflow-y-auto whitespace-pre-wrap break-words leading-6">{{ config.instructions }}</p>
          <p class="leading-6 text-gray-600 dark:text-gray-300">{{ t('invoice.rules', {
            threshold: config.threshold, fixed: formatCreditValue(formatBalance(config.fixed_fee)), percent: config.percent,
          }) }} {{ t('invoice.chargeHint') }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('invoice.orderHint') }}</p>
        </section>
        <InvoiceList :key="mode" ref="list" :mode="mode" @apply="selection = { order: $event }" @record="detail = $event" />
      </template>
      <p v-else role="status">{{ t('common.loading') }}</p>
    </section>
    <InvoiceApplyDialog v-if="selection" v-bind="selection" @close="selection = null" @submitted="submitted" @stale="refresh" />
    <InvoiceDetail v-if="detail" :record="detail" @close="detail = null" @reapply="reapply" />
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { invoiceAPI, type InvoiceConfig, type InvoiceOrder, type InvoiceRecord } from '@/api/invoice'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { formatCreditValue } from '@/utils/creditDisplay'
import { formatBalance } from '@/features/lottery/money'
import { extractI18nErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import InvoiceApplyDialog from '@/components/invoice/InvoiceApplyDialog.vue'
import InvoiceDetail from '@/components/invoice/InvoiceDetail.vue'
import InvoiceList from '@/components/invoice/InvoiceList.vue'

const app = useAppStore()
const auth = useAuthStore()
const { t } = useI18n()
const tabs = ['orders', 'history'] as const
const mode = ref<typeof tabs[number]>('orders')
const config = ref<InvoiceConfig>()
const error = ref('')
const list = ref<InstanceType<typeof InvoiceList>>()
const detail = ref<InvoiceRecord | null>(null)
const selection = ref<{ order: InvoiceOrder, previous?: InvoiceRecord } | null>(null)

async function load() {
  error.value = ''
  try {
    config.value = (await invoiceAPI.config()).data
  } catch (e) {
    config.value = undefined
    error.value = extractI18nErrorMessage(e, t, 'invoice.errors', t('invoice.loadError'))
  }
}
function refresh() {
  void load()
  void list.value?.reload()
}
async function reapply(record: InvoiceRecord) {
  try {
    const { data } = await invoiceAPI.orders({ page: 1, page_size: 1, order_id: record.order_id })
    if (detail.value?.id !== record.id) return
    detail.value = null
    const order = data.items[0]
    if (!order || order.previous_id !== record.id) {
      app.showError(t('invoice.errors.INVOICE_CHANGED'))
      return refresh()
    }
    selection.value = { order, previous: record }
  } catch (e) {
    app.showError(extractI18nErrorMessage(e, t, 'invoice.errors', t('invoice.loadError')))
  }
}
function submitted() {
  selection.value = null
  app.showSuccess(t('invoice.submitted'))
  if (mode.value === 'history') void list.value?.reload()
  mode.value = 'history'
  void auth.refreshUser().catch(() => app.showError(t('billing.balanceError')))
}
onMounted(load)
</script>
