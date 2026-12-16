<template>
  <AppLayout>
    <section class="mx-auto max-w-7xl space-y-5">
      <h1 class="text-xl font-semibold">{{ t('invoice.adminTitle') }}</h1>
      <section class="card p-5">
        <div v-if="loading" role="status">{{ t('common.loading') }}</div>
        <div v-else-if="!form" class="flex flex-wrap items-center gap-3" role="alert">
          {{ error }}<button class="btn btn-secondary" @click="load">{{ t('invoice.retry') }}</button>
        </div>
        <form v-else @submit.prevent="save" @invalid.capture="expanded = true">
          <fieldset :disabled="saving" class="min-w-0 space-y-4">
            <div class="flex flex-wrap items-center justify-between gap-4">
              <div class="flex items-center gap-3">
                <Toggle v-model="form.enabled" aria-labelledby="invoice-switch" />
                <h2 id="invoice-switch" class="font-semibold">{{ t('invoice.enabled') }}</h2>
              </div>
              <button type="button" class="btn btn-secondary" :aria-expanded="expanded" @click="expanded = !expanded">
                {{ t('invoice.settings') }} <Icon name="chevronDown" size="sm" :class="{ 'rotate-180': expanded }" />
              </button>
            </div>
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('invoice.switchHint') }}</p>
            <div v-show="expanded" class="space-y-4">
              <div class="grid gap-4 md:grid-cols-3">
                <label><span class="input-label">{{ t('invoice.threshold') }}</span>
                  <input v-model.number="form.threshold" name="threshold" class="input" type="number" required min="0.01" max="10000000000" step="0.01" />
                </label>
                <label><span class="input-label">{{ t('invoice.fixed') }}</span>
                  <input v-model.number="form.fixed_fee" name="fixed_fee" class="input" type="number" required min="0" max="10000000000" step="0.00000001" />
                </label>
                <label><span class="input-label">{{ t('invoice.percent') }}</span>
                  <input v-model.number="form.percent" name="percent" class="input" type="number" required min="0" max="100" step="0.0001" />
                </label>
              </div>
              <p class="rounded-lg bg-primary-500/[.06] p-3 text-sm leading-6">
                {{ t('invoice.rules', { threshold: form.threshold, fixed: formatCreditValue(formatBalance(form.fixed_fee)), percent: form.percent }) }}
                {{ t('invoice.chargeHint') }}
              </p>
              <label class="block">
                <span class="input-label">{{ t('invoice.instructions') }}</span>
                <textarea v-model="form.instructions" class="input" name="instructions" rows="4" maxlength="4000" :placeholder="t('invoice.instructionsHint')" />
              </label>
            </div>
            <div v-if="expanded || dirty" class="flex flex-wrap items-center justify-end gap-3">
              <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
              <button class="btn btn-primary" type="submit" :disabled="!dirty || saving">{{ t(saving ? 'common.processing' : 'common.save') }}</button>
            </div>
          </fieldset>
        </form>
      </section>
      <h2 class="font-semibold">{{ t('invoice.history') }}</h2>
      <InvoiceList ref="list" mode="admin" @record="detail = $event" />
      <InvoiceDetail v-if="detail" :record="detail" admin @close="detail = null" @processed="processed" />
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { invoiceAPI, type InvoiceConfig, type InvoiceRecord } from '@/api/invoice'
import { formatCreditValue } from '@/utils/creditDisplay'
import { formatBalance } from '@/features/lottery/money'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import InvoiceList from '@/components/invoice/InvoiceList.vue'
import InvoiceDetail from '@/components/invoice/InvoiceDetail.vue'

const { t } = useI18n()
const app = useAppStore()
const form = ref<InvoiceConfig>()
const saved = ref<InvoiceConfig>()
const loading = ref(true)
const saving = ref(false)
const expanded = ref(false)
const error = ref('')
const list = ref<InstanceType<typeof InvoiceList>>()
const detail = ref<InvoiceRecord | null>(null)
const dirty = computed(() => JSON.stringify(saved.value) !== JSON.stringify(form.value))

async function load() {
  loading.value = true
  error.value = ''
  try {
    const { data } = await invoiceAPI.config(true)
    saved.value = data
    form.value = { ...data }
    expanded.value = !data.enabled
  } catch (e) {
    error.value = extractI18nErrorMessage(e, t, 'invoice.errors', t('invoice.loadError'))
  } finally {
    loading.value = false
  }
}
async function save() {
  if (!form.value || !dirty.value || saving.value) return
  saving.value = true
  error.value = ''
  try {
    const { data } = await invoiceAPI.save({ ...form.value })
    form.value = { ...data }
    saved.value = data
    if (app.cachedPublicSettings) app.cachedPublicSettings.invoice_enabled = data.enabled
    app.showSuccess(t('invoice.saved'))
    void app.fetchPublicSettings(true)
  } catch (e) {
    error.value = extractI18nErrorMessage(e, t, 'invoice.errors', t('common.error'))
    if (saved.value && form.value) form.value.enabled = saved.value.enabled
    expanded.value = true
  } finally {
    saving.value = false
  }
}
function processed() {
  detail.value = null
  app.showSuccess(t('invoice.processed'))
  void list.value?.reload()
}
onMounted(load)
</script>
