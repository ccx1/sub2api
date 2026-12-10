<template>
  <details class="card" @toggle="onToggle">
    <summary class="cursor-pointer px-6 py-4 font-medium">
      {{ t('uidPayment.rateTitle') }}
      <NewFeatureBadge :notice-id="NEW_FEATURE_NOTICES.binanceUIDPayment" :user-id="userId" class="ml-2" />
    </summary>
    <div class="space-y-4 border-t border-[color:var(--border)] p-6">
      <div class="grid gap-4 sm:grid-cols-2">
        <label>
          <span class="input-label">{{ t('uidPayment.rateScope') }}</span>
          <select v-model="mode" data-testid="rate-mode" class="input" :disabled="mutating">
            <option value="uid">{{ t('uidPayment.uidScope') }}</option>
            <option value="chain">{{ t('uidPayment.chainScope') }}</option>
          </select>
        </label>
        <label v-if="mode === 'chain'">
          <span class="input-label">{{ t('uidPayment.crypto') }}</span>
          <select v-model="crypto" data-testid="rate-crypto" class="input" :disabled="mutating">
            <option v-for="code in cryptos" :key="code">{{ code }}</option>
          </select>
        </label>
      </div>
      <p class="text-sm text-gray-500 dark:text-gray-400">{{ mode === 'chain' ? t('uidPayment.chainRateHint', { crypto }) : t('uidPayment.rateHint') }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <p v-if="notice" role="status" class="text-sm text-emerald-600">{{ notice }}</p>
      <template v-if="loaded">
        <div class="grid min-w-0 gap-4 sm:grid-cols-2">
          <label><span class="input-label">{{ t('uidPayment.currency') }}</span><select v-model="currency" data-testid="uid-rate-currency" class="input" :disabled="busy"><option v-for="code in currencies" :key="code">{{ code }}</option></select></label>
          <label><span class="input-label">{{ t('uidPayment.source') }}</span><select v-model="current.source" data-testid="uid-rate-source" class="input" :disabled="busy"><option value="manual">{{ t('uidPayment.manual') }}</option><option value="coingecko">{{ t('uidPayment.coingecko') }}</option><option v-if="allowC2C" value="binance_c2c">{{ t('uidPayment.binanceC2C') }}</option></select></label>
          <label v-if="current.source === 'manual'"><span class="input-label">{{ t('uidPayment.fixedRate') }}</span><input v-model="current.fixed_rate" data-testid="uid-rate-fixed" inputmode="decimal" class="input" :disabled="busy" /></label>
          <label v-else><span class="input-label">{{ t('uidPayment.adjustment') }}</span><input v-model="current.adjustment" data-testid="uid-rate-adjustment" inputmode="decimal" class="input" :disabled="busy" /></label>
          <label v-if="current.source === 'binance_c2c'"><span class="input-label">{{ t('uidPayment.tradeType') }}</span><select v-model="current.trade_type" data-testid="uid-rate-direction" class="input" :disabled="busy"><option value="BUY">{{ t('uidPayment.buy') }}</option><option value="SELL">{{ t('uidPayment.sell') }}</option></select></label>
        </div>
        <dl class="grid gap-2 text-sm sm:grid-cols-3">
          <div><dt class="text-gray-500">{{ t('uidPayment.baseRate') }}</dt><dd class="break-all">{{ current.base_rate || '—' }}</dd></div>
          <div><dt class="text-gray-500">{{ t('uidPayment.effectiveRate') }}</dt><dd class="break-all">{{ current.effective_rate || t('uidPayment.unconfigured') }}</dd></div>
          <div><dt class="text-gray-500">{{ t('uidPayment.quotedAt') }}</dt><dd>{{ current.quoted_at ? new Date(current.quoted_at).toLocaleString() : '—' }}</dd></div>
        </dl>
        <p v-if="current.error" role="alert" class="text-sm text-amber-600">{{ current.error }}</p>
        <div class="flex flex-wrap gap-3">
          <button type="button" data-testid="uid-rate-save" class="btn btn-primary" :disabled="busy" @click="save">{{ t('uidPayment.save') }}</button>
          <button type="button" data-testid="uid-rate-sync" class="btn btn-secondary" :disabled="busy || current.source === 'manual' || !sourceAllowed || dirty" @click="synchronize">{{ t('uidPayment.sync') }}</button>
        </div>
      </template>
      <button v-else type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ busy ? t('common.loading') : t('common.refresh') }}</button>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed, onUnmounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminPaymentAPI, type UIDRatePolicy, type UIDRatePolicyView } from '@/api/admin/payment'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
defineProps<{ userId?: number | null }>()
const { t } = useI18n()
const currencies = ['CNY', 'USD', 'EUR', 'GBP', 'JPY']
const cryptos = ['USDT', 'USDC', 'TRX', 'ETH', 'BNB', 'TON']
const mode = ref<'uid' | 'chain'>('uid'), crypto = ref('USDT'), mutating = ref(false)
const currency = ref('CNY'), loaded = ref(false), busy = ref(false), error = ref(''), notice = ref('')
const policies = reactive<Record<string, UIDRatePolicyView>>({})
const saved = reactive<Record<string, string>>({})
let disposed = false, activated = false, reloadPending = false, generation = 0
const empty = (code: string): UIDRatePolicyView => ({ currency: code, source: 'manual', fixed_rate: '', adjustment: '0', trade_type: 'SELL', base_rate: '', effective_rate: '', quoted_at: '', error: '' })
for (const code of currencies) policies[code] = empty(code)
const current = computed(() => policies[currency.value])
const selectionKey = computed(() => mode.value === 'chain' ? `chain:${crypto.value}` : 'uid')
const allowC2C = computed(() => mode.value === 'uid' || crypto.value === 'USDT')
const sourceAllowed = computed(() => allowC2C.value || current.value.source !== 'binance_c2c')
interface Selection { key: string; generation: number; mode: 'uid' | 'chain'; crypto: string }
function selection(): Selection { return { key: selectionKey.value, generation, mode: mode.value, crypto: crypto.value } }
function isCurrent(target: Selection) { return !disposed && target.generation === generation && target.key === selectionKey.value }
function payload(code = currency.value): UIDRatePolicy {
  const row = policies[code]
  return {
    ...(mode.value === 'chain' ? { crypto: crypto.value } : {}), currency: code, source: row.source,
    fixed_rate: row.source === 'manual' ? row.fixed_rate.trim() : '',
    adjustment: row.source === 'manual' ? '0' : row.adjustment.trim() || '0', trade_type: row.trade_type,
  }
}
const dirty = computed(() => JSON.stringify(payload()) !== saved[currency.value])
function accept(rows: UIDRatePolicyView[], target: Selection) {
  if (!isCurrent(target)) return
  const expectedCrypto = target.mode === 'chain' ? target.crypto : 'USDT'
  for (const code of currencies) {
    const row = rows.find(item => item.currency === code && (!item.crypto || item.crypto === expectedCrypto))
    policies[code] = { ...empty(code), ...row, currency: code }
    saved[code] = JSON.stringify(payload(code))
  }
  loaded.value = true
}
async function run(action: (target: Selection) => Promise<void>, write = false) {
  if (busy.value || disposed) return
  const target = selection()
  busy.value = true; mutating.value = write; error.value = ''; notice.value = ''
  try { await action(target) }
  catch { if (isCurrent(target)) error.value = t('uidPayment.rateError') }
  finally {
    if (!disposed) {
      busy.value = false; mutating.value = false
      if (reloadPending) { reloadPending = false; void load() }
    }
  }
}
function read(target: Selection) {
  return target.mode === 'chain' ? adminPaymentAPI.getChainRates(target.crypto) : adminPaymentAPI.getUIDRates()
}
function load() {
  activated = true
  return run(async target => { const { data } = await read(target); accept(data.policies || [], target) })
}
function validDecimal(value: string, signed = false) { return (signed ? /^[+-]?\d{1,12}(?:\.\d{1,12})?$/ : /^\d{1,12}(?:\.\d{1,12})?$/).test(value) }
function save() {
  if (busy.value || !loaded.value) return
  const row = payload()
  if (!sourceAllowed.value || (row.source === 'manual' && (!validDecimal(row.fixed_rate) || Number(row.fixed_rate) <= 0)) || !validDecimal(row.adjustment, true)) { error.value = t('uidPayment.invalidRate'); return }
  return run(async target => {
    if (target.mode === 'chain') await adminPaymentAPI.saveChainRate({ ...row, crypto: target.crypto })
    else await adminPaymentAPI.saveUIDRate(row)
    if (!isCurrent(target)) return
    const { data } = await read(target)
    if (isCurrent(target)) { accept(data.policies || [], target); notice.value = t('uidPayment.saved') }
  }, true)
}
function synchronize() {
  if (!loaded.value || dirty.value || current.value.source === 'manual' || !sourceAllowed.value) return
  const code = currency.value
  return run(async target => {
    const { data } = await (target.mode === 'chain' ? adminPaymentAPI.syncChainRate(target.crypto, code) : adminPaymentAPI.syncUIDRate(code))
    accept(data.policies || [], target)
  }, true)
}
watch(selectionKey, () => {
  generation++; loaded.value = false; error.value = ''; notice.value = ''
  for (const code of currencies) { policies[code] = empty(code); delete saved[code] }
  if (!activated) return
  if (busy.value) reloadPending = true
  else void load()
}, { flush: 'sync' })
function onToggle(event: Event) { if ((event.target as HTMLDetailsElement).open && !loaded.value) void load() }
onUnmounted(() => { disposed = true })
</script>
