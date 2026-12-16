<template>
  <BaseDialog show :title="t(previous ? 'invoice.reapply' : 'invoice.apply')" @close="!busy && emit('close')">
    <form id="invoice-apply" class="space-y-4" @submit.prevent="submit">
      <InvoiceSummary :quote="order" />
      <p v-if="previous" class="whitespace-pre-wrap break-words text-sm text-amber-700 dark:text-amber-300">{{ previous.reason }}</p>
      <fieldset class="space-y-3" :disabled="busy">
        <legend class="input-label">{{ t('invoice.buyer') }}</legend>
        <div class="flex items-center gap-5 text-sm">
          <label v-for="kind in ['personal', 'company']" :key="kind" class="inline-flex items-center gap-2">
            <input v-model="buyer.kind" type="radio" name="kind" :value="kind" />{{ t('invoice.' + kind) }}
          </label>
        </div>
        <label class="block">
          <span class="input-label">{{ t('invoice.heading') }}</span>
          <input v-model="buyer.title" name="title" class="input" required maxlength="200"
            :placeholder="t(buyer.kind === 'company' ? 'invoice.companyHint' : 'invoice.personalHint')" />
        </label>
        <label v-if="buyer.kind === 'company'" class="block">
          <span class="input-label">{{ t('invoice.taxId') }}</span>
          <input v-model.trim="buyer.tax_id" name="tax_id" class="input uppercase" required pattern="[A-Za-z0-9]{6,40}" maxlength="40" />
        </label>
        <label class="block">
          <span class="input-label">{{ t('invoice.email') }}</span>
          <input v-model.trim="buyer.email" name="email" class="input" type="email" required maxlength="254" />
        </label>
      </fieldset>
      <div class="space-y-1 text-sm">
        <p>{{ t('invoice.balance') }} <strong>{{ formatCreditValue(formatBalance(auth.user?.balance ?? 0)) }}</strong></p>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('invoice.chargeHint') }}</p>
        <p v-if="low" class="text-amber-700 dark:text-amber-300">{{ t('invoice.insufficient') }}</p>
        <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">{{ error }}</p>
      </div>
    </form>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="submit" form="invoice-apply" class="btn btn-primary" :disabled="busy || stale || !valid">
          {{ t(busy ? 'common.processing' : 'invoice.submit') }} · {{ formatCreditValue(order.fee) }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { invoiceAPI, type InvoiceBuyer, type InvoiceOrder, type InvoiceRecord } from '@/api/invoice'
import { useAuthStore } from '@/stores/auth'
import { formatCreditValue } from '@/utils/creditDisplay'
import { formatBalance } from '@/features/lottery/money'
import { extractApiErrorCode, extractI18nErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'
import InvoiceSummary from './InvoiceSummary.vue'

const props = defineProps<{ order: InvoiceOrder, previous?: InvoiceRecord }>()
const emit = defineEmits<{ close: [], submitted: [], stale: [] }>()
const auth = useAuthStore()
const { t } = useI18n()
const buyer = reactive<InvoiceBuyer>({
  kind: props.previous?.kind ?? 'personal', title: props.previous?.title ?? '',
  tax_id: props.previous?.tax_id ?? '', email: props.previous?.email ?? auth.user?.email ?? '',
})
const low = computed(() => Number(props.order.fee) > 0 && Number(props.order.fee) > (auth.user?.balance ?? 0))
const valid = computed(() => !!buyer.title.trim() && !!buyer.email && (buyer.kind === 'personal' || /^[a-z0-9]{6,40}$/i.test(buyer.tax_id)))
const busy = ref(false)
const stale = ref(false)
const error = ref('')

async function submit() {
  if (!valid.value || busy.value || stale.value) return
  busy.value = true
  error.value = ''
  try {
    await invoiceAPI.apply(props.order, buyer)
    emit('submitted')
  } catch (e) {
    error.value = extractI18nErrorMessage(e, t, 'invoice.errors', t('common.error'))
    if (['INVOICE_CHANGED', 'INVOICE_DISABLED'].includes(extractApiErrorCode(e) ?? '')) {
      stale.value = true
      emit('stale')
    }
  } finally {
    busy.value = false
  }
}
</script>
