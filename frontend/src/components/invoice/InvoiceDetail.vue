<template>
  <BaseDialog show :title="t(review ? 'invoice.review' : 'invoice.detail') + ' #' + record.id" @close="!busy && emit('close')">
    <div class="space-y-4 text-sm">
      <InvoiceSummary :quote="record" />
      <dl class="grid grid-cols-[minmax(5rem,32%)_minmax(0,1fr)] gap-x-4 gap-y-2 break-words">
        <dt>{{ t('payment.orders.status') }}</dt><dd class="font-medium">{{ t('invoice.status.' + record.status) }}</dd>
        <template v-if="admin"><dt>{{ t('invoice.applicant') }}</dt><dd>UID {{ record.user_id }}</dd></template>
        <dt>{{ t('invoice.heading') }}</dt><dd>{{ record.title }} · {{ t('invoice.' + record.kind) }}</dd>
        <template v-if="record.tax_id"><dt>{{ t('invoice.taxId') }}</dt><dd>{{ record.tax_id }}</dd></template>
        <dt>{{ t('invoice.email') }}</dt><dd>{{ record.email }}</dd>
        <dt>{{ t('invoice.submittedAt') }}</dt><dd>{{ new Date(record.created_at).toLocaleString() }}</dd>
        <template v-if="record.processed_at">
          <dt>{{ t('invoice.processedAt') }}</dt><dd>{{ new Date(record.processed_at).toLocaleString() }}</dd>
        </template>
        <template v-if="record.status === 'issued'">
          <dt>{{ t('invoice.invoiceNo') }}</dt><dd>{{ record.invoice_no }}</dd>
        </template>
      </dl>
      <div v-if="record.status === 'rejected'" class="space-y-2 rounded-lg bg-amber-500/10 p-3">
        <strong>{{ t('invoice.reason') }}</strong>
        <p class="whitespace-pre-wrap break-words">{{ record.reason }}</p>
        <p v-if="Number(record.fee)" class="text-xs">{{ t('invoice.refunded') }} · {{ formatCreditValue(record.fee) }}</p>
      </div>
      <p v-else-if="!admin && record.status === 'pending'">{{ t('invoice.pendingHint') }}</p>
      <form v-if="review" id="invoice-review" @submit.prevent="process">
        <fieldset class="space-y-3 border-t border-gray-200 pt-4 dark:border-white/10" :disabled="busy">
          <div class="flex flex-wrap gap-5">
            <label class="flex items-center gap-2">
              <input v-model="decision" name="decision" type="radio" value="issued" :disabled="!record.eligible" />
              {{ t('invoice.issue') }}
            </label>
            <label class="flex items-center gap-2">
              <input v-model="decision" name="decision" type="radio" value="rejected" />{{ t('invoice.reject') }}
            </label>
          </div>
          <p v-if="!record.eligible" class="text-amber-600 dark:text-amber-400">{{ t('invoice.orderChanged') }}</p>
          <template v-if="decision === 'issued'">
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('invoice.issueHint') }}</p>
            <label class="block"><span class="input-label">{{ t('invoice.invoiceNo') }}</span>
              <input v-model.trim="number" class="input" name="invoice_no" required maxlength="80" />
            </label>
            <label class="block"><span class="input-label">{{ t('invoice.link') }}</span>
              <input v-model.trim="link" class="input" type="url" name="download_url" placeholder="https://" required maxlength="2048" />
            </label>
            <p v-if="link && !safeInvoiceURL(link)" class="text-red-500">{{ t('invoice.errors.INVOICE_URL_INVALID') }}</p>
          </template>
          <template v-else>
            <label class="block"><span class="input-label">{{ t('invoice.reason') }}</span>
              <textarea v-model="reason" class="input" name="reason" rows="3" maxlength="500" :placeholder="t('invoice.reasonHint')" required />
            </label>
            <p>{{ t('invoice.rejectHint', { fee: formatCreditValue(record.fee) }) }}</p>
          </template>
        </fieldset>
        <p v-if="error" class="mt-2 text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
      </form>
    </div>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.close') }}</button>
        <button v-if="review" type="submit" form="invoice-review" class="btn" :class="decision === 'issued' ? 'btn-primary' : 'btn-danger'"
          :disabled="busy || !valid">{{ t(busy ? 'common.processing' : decision === 'issued' ? 'invoice.issue' : 'invoice.reject') }}</button>
        <button v-if="!admin && record.status === 'rejected' && record.eligible" class="btn btn-primary"
          @click="emit('reapply', record)">{{ t('invoice.reapply') }}</button>
        <a v-if="record.status === 'issued' && safeInvoiceURL(record.download_url)" class="btn btn-primary"
          :href="record.download_url" target="_blank" rel="noopener noreferrer">{{ t('invoice.download') }}</a>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { invoiceAPI, safeInvoiceURL, type InvoiceRecord } from '@/api/invoice'
import { formatCreditValue } from '@/utils/creditDisplay'
import { extractI18nErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'
import InvoiceSummary from './InvoiceSummary.vue'

const props = defineProps<{ record: InvoiceRecord, admin?: boolean }>()
const emit = defineEmits<{ close: [], processed: [], reapply: [record: InvoiceRecord] }>()
const { t } = useI18n()
const review = computed(() => props.admin && props.record.status === 'pending')
const busy = ref(false)
const error = ref('')
const decision = ref(props.record.eligible ? 'issued' : 'rejected')
const number = ref('')
const link = ref('')
const reason = ref('')
const valid = computed(() => decision.value === 'issued'
  ? props.record.eligible && number.value && safeInvoiceURL(link.value) : reason.value.trim())

async function process() {
  if (busy.value || !valid.value || !review.value) return
  busy.value = true
  error.value = ''
  try {
    await invoiceAPI.decide(props.record.id, decision.value === 'issued'
      ? { status: 'issued', invoice_no: number.value, download_url: link.value }
      : { status: 'rejected', reason: reason.value.trim() })
    emit('processed')
  } catch (e) {
    error.value = extractI18nErrorMessage(e, t, 'invoice.errors', t('common.error'))
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
dt { opacity: .7; }
</style>
