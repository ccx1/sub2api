<template>
  <section class="space-y-2 rounded-lg bg-primary-500/[.06] p-4 text-sm ring-1 ring-inset ring-primary-500/20">
    <p class="break-all text-xs text-gray-500 dark:text-gray-400">#{{ quote.order_id }} · {{ quote.out_trade_no }}</p>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <span>{{ t('invoice.paid') }}</span><strong class="text-lg tabular-nums">¥{{ Number(quote.pay_amount).toFixed(2) }}</strong>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <span>{{ t('invoice.fee') }}</span>
      <strong class="text-primary-700 dark:text-primary-300">{{ formatCreditValue(quote.fee) }}</strong>
    </div>
    <p class="text-right text-xs text-gray-500 dark:text-gray-400">
      <template v-if="Number(quote.pay_amount) >= quote.threshold">
        {{ t('invoice.base') }} {{ formatCreditValue(quote.base_amount) }} × {{ quote.percent }}%
      </template>
      <template v-else>{{ t('invoice.fixedLabel') }}</template>
    </p>
  </section>
</template>
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { InvoiceQuote } from '@/api/invoice'
import { formatCreditValue } from '@/utils/creditDisplay'
defineProps<{ quote: InvoiceQuote }>()
const { t } = useI18n()
</script>
