import { computed, onScopeDispose, ref } from 'vue'
import lotteryAPI, { createLotteryRequestKey } from '@/api/lottery'
import { useAuthStore } from '@/stores/auth'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import type { ChancePurchase, DrawBatch, ExchangeRecord, UserState, Winner } from './types'
import type { FragmentExchangePreview } from './fragmentModels'
import { balanceMinor, canAffordBalance, multiplyBalance, purchaseOptions } from './money'

type PendingExchange = { key: string; rule: number; rule_id?: string; preview?: FragmentExchangePreview }
export type PurchasePreview = { config_version: number; option_id?: string; cost: number; unit_price?: number }
type PendingPurchase = PurchasePreview & { key: string; count: number }
type OperationKind = 'draw' | 'exchange' | 'purchase'
type Pending = { key: string; count: 1 | 10 } | PendingExchange | PendingPurchase
const rejectedCodes = new Set(['LOTTERY_INVALID', 'LOTTERY_CONFLICT', 'LOTTERY_DISABLED',
  'LOTTERY_NOT_STARTED', 'LOTTERY_ENDED', 'LOTTERY_NOT_FOUND', 'LOTTERY_USER_NOT_FOUND',
  'COUPON_ISSUE_LIMIT', 'COUPON_UNAVAILABLE', 'COUPON_INVALID', 'LOTTERY_INVALID_COUPON'])

function storedOperation<T extends Pending>(key: string, kind: OperationKind): T | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(key) || 'null')
    if (!value || typeof value.key !== 'string') return null
    if (kind === 'purchase') {
      const cost = value.cost ?? multiplyBalance(value.unit_price, value.count)
      return Number.isSafeInteger(value.count) && value.count > 0 && value.count <= 10000 &&
        Number.isSafeInteger(value.config_version) && value.config_version > 0 && cost !== null && (balanceMinor(cost) ?? 0n) > 0n &&
        (value.option_id === undefined || typeof value.option_id === 'string') ? { ...value, cost } : null
    }
    if (kind === 'draw' ? value.count === 1 || value.count === 10 : Number.isSafeInteger(value.rule) && value.rule > 0) return value
  } catch { /* 无存储权限时仍保留当前页面的幂等键。 */ }
  return null
}

export function useLottery() {
  const auth = useAuthStore()
  const prefix = `lottery:${auth.user?.id}:`
  const state = ref<UserState | null>(null), winners = ref<Winner[]>([])
  const loading = ref(false), busy = ref(false), error = ref(''), uncertain = ref(false)
  const result = ref<DrawBatch | null>(null), lastCount = ref<1 | 10>(1)
  const lastExchange = ref<ExchangeRecord | null>(null)
  const lastPurchase = ref<ChancePurchase | null>(null)
  const pendingDraw = ref(storedOperation<{ key: string; count: 1 | 10 }>(prefix + 'draw', 'draw'))
  const pendingExchange = ref(storedOperation<PendingExchange>(prefix + 'exchange', 'exchange'))
  const pendingPurchase = ref(storedOperation<PendingPurchase>(prefix + 'purchase', 'purchase'))
  const locked = computed(() => busy.value || Boolean(pendingDraw.value || pendingExchange.value || pendingPurchase.value))
  const balance = computed(() => auth.user?.balance ?? 0)
  let alive = true, revision = 0
  onScopeDispose(() => { alive = false; revision++ })

  function persist(kind: OperationKind, operation: Pending | null) {
    try {
      if (operation) sessionStorage.setItem(prefix + kind, JSON.stringify(operation))
      else sessionStorage.removeItem(prefix + kind)
    } catch { /* 页面内的 operation ref 仍防止重复提交。 */ }
  }

  function rejectOperation(kind: OperationKind, cause: unknown) {
    const definitive = rejectedCodes.has(extractApiErrorCode(cause) || '')
    if (definitive) {
      persist(kind, null)
      if (kind === 'draw') pendingDraw.value = null
      else if (kind === 'exchange') pendingExchange.value = null
      else pendingPurchase.value = null
      if (alive) void load()
    }
    if (alive) { error.value = extractApiErrorMessage(cause); uncertain.value = !definitive }
  }

  async function refreshWinners() {
    const data = await lotteryAPI.getWinners(30)
    if (alive) winners.value = data.items
  }

  async function refreshBalance() {
    try { await auth.refreshUser(); return true }
    catch { return false }
  }

  async function load() {
    const ownRevision = ++revision
    loading.value = true
    try {
      const value = await lotteryAPI.getCurrent()
      if (alive && revision === ownRevision) state.value = value
    } catch (cause) {
      if (alive && revision === ownRevision) error.value = extractApiErrorMessage(cause)
    } finally {
      if (alive && revision === ownRevision) loading.value = false
    }
  }

  async function draw(count: 1 | 10) {
    if (busy.value || pendingExchange.value || pendingPurchase.value) return
    const operation = pendingDraw.value || { key: createLotteryRequestKey(), count }
    if (!pendingDraw.value && (!state.value || state.value.account.available_chances < count)) return
    pendingDraw.value = operation; persist('draw', operation)
    busy.value = true; revision++; loading.value = false; error.value = ''; uncertain.value = false
    try {
      const batch = await lotteryAPI.draw(operation.count, operation.key)
      persist('draw', null); pendingDraw.value = null
      if (!alive) return
      state.value = state.value ? { ...state.value, account: batch.account } : null
      lastCount.value = operation.count; result.value = batch
      // 演出结束前保持 busy，调用方再展示服务端已固定的结果。
    } catch (cause) {
      rejectOperation('draw', cause)
      if (alive) busy.value = false
    }
  }

  function finishDraw() {
    busy.value = false
    void refreshWinners().catch(() => {})
    void auth.refreshUser().catch(() => {})
  }

  async function exchange(rule: number, ruleID?: string, preview?: FragmentExchangePreview) {
    if (busy.value || pendingDraw.value || pendingPurchase.value) return false
    const operation = pendingExchange.value || { key: createLotteryRequestKey(), rule, ...(ruleID ? { rule_id: ruleID } : {}),
      preview: preview ? { ...preview } : state.value ? { ...state.value.config.fragment_rule } : undefined }
    pendingExchange.value = operation; persist('exchange', operation)
    busy.value = true; revision++; loading.value = false; error.value = ''; uncertain.value = false
    try {
      const record = operation.rule_id
        ? await lotteryAPI.exchange(operation.rule, operation.key, operation.rule_id)
        : await lotteryAPI.exchange(operation.rule, operation.key)
      persist('exchange', null); pendingExchange.value = null
      if (alive) { lastExchange.value = record; await Promise.all([load(), auth.refreshUser().catch(() => {})]) }
      return true
    } catch (cause) {
      rejectOperation('exchange', cause)
      return false
    } finally { if (alive) busy.value = false }
  }

  async function purchaseChances(count: number, preview?: PurchasePreview) {
    if (busy.value || pendingDraw.value || pendingExchange.value) return false
    const config = state.value?.config, rule = config?.balance_purchase
    const matching = purchaseOptions(rule).filter(option => option.count === count)
    const option = matching.length === 1 ? matching[0] : null
    const quote = preview || (config && option ? { config_version: config.version, option_id: option.id, cost: option.cost } : null)
    if (!pendingPurchase.value && (!config?.enabled || !rule?.enabled || !quote || !Number.isSafeInteger(count) || count < 1 || count > 10000 ||
      !canAffordBalance(balance.value, quote.cost))) return false
    const operation = pendingPurchase.value || { key: createLotteryRequestKey(), count, ...quote! }
    pendingPurchase.value = operation; persist('purchase', operation)
    busy.value = true; revision++; loading.value = false; error.value = ''; uncertain.value = false
    try {
      const record = operation.option_id
        ? await lotteryAPI.purchaseChances(operation.count, operation.config_version, operation.key, operation.option_id)
        : await lotteryAPI.purchaseChances(operation.count, operation.config_version, operation.key)
      persist('purchase', null); pendingPurchase.value = null
      if (!alive) return true
      lastPurchase.value = record
      if (state.value) state.value = { ...state.value, account: record.account }
      if (auth.user) auth.user.balance = record.balance
      await Promise.all([load(), auth.refreshUser().catch(() => {})])
      return true
    } catch (cause) {
      rejectOperation('purchase', cause)
      return false
    } finally { if (alive) busy.value = false }
  }

  return { state, winners, loading, busy, locked, error, uncertain, result, lastCount,
    pendingDraw, pendingExchange, pendingPurchase, lastExchange, lastPurchase, balance, load, draw, finishDraw, exchange, purchaseChances, refreshWinners, refreshBalance }
}
