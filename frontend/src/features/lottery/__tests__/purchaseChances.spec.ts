import { effectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useLottery } from '../useLottery'
import type { ChancePurchase, PurchaseCount, UserState } from '../types'

const { api, auth } = vi.hoisted(() => ({
  api: { getCurrent: vi.fn(), draw: vi.fn(), getWinners: vi.fn(), exchange: vi.fn(), purchaseChances: vi.fn() },
  auth: { user: { id: 7, balance: 100 }, refreshUser: vi.fn() }
}))
vi.mock('@/api/lottery', () => ({ default: api, createLotteryRequestKey: () => crypto.randomUUID() }))
vi.mock('@/stores/auth', async () => {
  const { reactive } = await import('vue')
  return { useAuthStore: () => reactive(auth) }
})
const state = (): UserState => ({
  config: { version: 5, enabled: true, title: 'Lucky', starts_at: null, ends_at: null, recharge_basis: 'lifetime',
    threshold_cny: 50, rules: '', prizes: [], fragment_rule: { version: 1, enabled: false, required: 20, balance: 1 },
    balance_purchase: { enabled: true, unit_price: .2 } },
  account: { effective_recharge_cny: 0, earned_chances: 0, granted_chances: 0, used_chances: 0, available_chances: 0,
    recharge_progress_cny: 0, next_chance_cny: 50, fragments: 0, exchanged_balance: 0, pending_recharge_orders: 0 },
  server_time: '2026-11-27T00:00:00Z'
})
const purchase = (count: PurchaseCount = 5): ChancePurchase => ({ id: 20, option_id: `legacy-${count}`, count, cost: count * .2, unit_price: .2, balance: 100 - count * .2,
  config_version: 5, created_at: '2026-11-27T00:00:00Z', account: { ...state().account, granted_chances: count, available_chances: count }, replayed: false })
function setup() { const scope = effectScope(); return { flow: scope.run(useLottery)!, stop: () => scope.stop() } }

describe('balance chance purchase state', () => {
  beforeEach(() => {
    vi.resetAllMocks(); sessionStorage.clear(); auth.user.balance = 100
    api.getCurrent.mockResolvedValue(state()); auth.refreshUser.mockResolvedValue({}); api.getWinners.mockResolvedValue({ items: [] })
    api.purchaseChances.mockImplementation(async (count: PurchaseCount) => {
      const result = purchase(count); api.getCurrent.mockResolvedValue({ ...state(), account: result.account }); return result
    })
  })
  it.each<PurchaseCount>([1, 5, 10, 20, 50, 100])('exchanges %s chances with the config version and original key', async count => {
    const { flow, stop } = setup(); await flow.load()
    expect(await flow.purchaseChances(count)).toBe(true)
    expect(api.purchaseChances).toHaveBeenCalledWith(count, 5, expect.any(String), `legacy-${count}`)
    expect(flow.state.value?.account.available_chances).toBe(count)
    expect(flow.balance.value).toBe(100 - count * .2)
    expect(flow.pendingPurchase.value).toBeNull(); expect(flow.locked.value).toBe(false)
    expect(auth.refreshUser).toHaveBeenCalledOnce(); stop()
  })
  it.each(['missing', 'disabled', 'campaign', 'insufficient'])('rejects a new purchase for %s rules without a request', async scenario => {
    const current = state()
    if (scenario === 'missing') delete current.config.balance_purchase
    if (scenario === 'disabled') current.config.balance_purchase!.enabled = false
    if (scenario === 'campaign') current.config.enabled = false
    if (scenario === 'insufficient') auth.user.balance = .19
    api.getCurrent.mockResolvedValue(current)
    const { flow, stop } = setup(); await flow.load()
    expect(await flow.purchaseChances(1)).toBe(false)
    expect(api.purchaseChances).not.toHaveBeenCalled(); expect(flow.pendingPurchase.value).toBeNull(); stop()
  })
  it('prevents simultaneous purchase, draw and fragment exchange while a request is in flight', async () => {
    let resolve!: (result: ChancePurchase) => void
    api.purchaseChances.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const { flow, stop } = setup(); await flow.load(); const pending = flow.purchaseChances(5)
    await flow.purchaseChances(10); await flow.draw(1); await flow.exchange(1)
    expect(flow.busy.value).toBe(true); expect(api.purchaseChances).toHaveBeenCalledOnce()
    expect(api.draw).not.toHaveBeenCalled(); expect(api.exchange).not.toHaveBeenCalled()
    resolve(purchase()); await pending; stop()
  })
  it('restores an uncertain purchase and reuses its count, price and config version after reload', async () => {
    const first = setup(); await first.flow.load(); api.purchaseChances.mockRejectedValueOnce(new Error('reply lost'))
    expect(await first.flow.purchaseChances(20)).toBe(false)
    const saved = JSON.parse(sessionStorage.getItem('lottery:7:purchase')!)
    expect(saved).toMatchObject({ count: 20, config_version: 5, option_id: 'legacy-20', cost: 4 })
    expect(first.flow.uncertain.value).toBe(true); first.stop()
    const current = state(); current.config.enabled = false; current.config.version = 9; current.config.balance_purchase = { enabled: false, unit_price: 99 }
    api.getCurrent.mockResolvedValue(current); auth.user.balance = 0
    const second = setup(); await second.flow.load()
    await second.flow.draw(1); await second.flow.exchange(1)
    expect(api.draw).not.toHaveBeenCalled(); expect(api.exchange).not.toHaveBeenCalled()
    expect(await second.flow.purchaseChances(1, { config_version: 9, cost: 99 })).toBe(true)
    expect(api.purchaseChances.mock.calls[1]).toEqual([20, 5, saved.key, 'legacy-20'])
    expect(second.flow.pendingPurchase.value).toBeNull(); expect(sessionStorage.getItem('lottery:7:purchase')).toBeNull(); second.stop()
  })
  it('clears a definitive version rejection and uses a fresh key after reconfirming', async () => {
    const { flow, stop } = setup(); await flow.load()
    api.purchaseChances.mockRejectedValueOnce({ reason: 'LOTTERY_CONFLICT', message: 'Price changed' })
    expect(await flow.purchaseChances(5)).toBe(false); await flushPromises()
    expect(flow.pendingPurchase.value).toBeNull(); expect(flow.uncertain.value).toBe(false)
    expect(await flow.purchaseChances(5)).toBe(true)
    expect(api.purchaseChances.mock.calls[1][2]).not.toBe(api.purchaseChances.mock.calls[0][2]); stop()
  })
  it('uses a selected custom option total instead of calculating unit price times count', async () => {
    const current = state(); current.config.balance_purchase = { enabled: true, unit_price: 999, options: [
      { id: 'custom-35', count: 35, cost: 1.23456789 }, { id: 'alternate-35', count: 35, cost: 2 }] }
    api.getCurrent.mockResolvedValue(current)
    const { flow, stop } = setup(); await flow.load()
    expect(await flow.purchaseChances(35)).toBe(false)
    expect(api.purchaseChances).not.toHaveBeenCalled()
    expect(await flow.purchaseChances(35, { config_version: 5, option_id: 'custom-35', cost: 1.23456789 })).toBe(true)
    expect(api.purchaseChances).toHaveBeenCalledWith(35, 5, expect.any(String), 'custom-35'); stop()
  })
  it('restores pre-options pending requests without changing their legacy payload or exact cost', async () => {
    sessionStorage.setItem('lottery:7:purchase', JSON.stringify({ key: 'old-purchase', count: 100, config_version: 2, unit_price: 999999.12345678 }))
    const { flow, stop } = setup()
    expect(flow.pendingPurchase.value?.cost).toBe(99999912.345678)
    expect(await flow.purchaseChances(1)).toBe(true)
    expect(api.purchaseChances).toHaveBeenCalledWith(100, 2, 'old-purchase'); stop()
  })
  it('preserves explicitly empty options and never offers implicit legacy purchases', async () => {
    const current = state(); current.config.balance_purchase!.options = []; api.getCurrent.mockResolvedValue(current)
    const { flow, stop } = setup(); await flow.load()
    expect(await flow.purchaseChances(1)).toBe(false); expect(api.purchaseChances).not.toHaveBeenCalled(); stop()
  })
  it('does not turn a committed purchase into a retry when either refresh fails', async () => {
    const { flow, stop } = setup(); await flow.load()
    api.purchaseChances.mockResolvedValueOnce(purchase())
    api.getCurrent.mockRejectedValueOnce(new Error('state refresh failed')); auth.refreshUser.mockRejectedValueOnce(new Error('auth refresh failed'))
    expect(await flow.purchaseChances(5)).toBe(true)
    expect(api.purchaseChances).toHaveBeenCalledOnce(); expect(flow.pendingPurchase.value).toBeNull()
    expect(flow.state.value?.account.available_chances).toBe(5); expect(flow.balance.value).toBe(99)
    expect(flow.uncertain.value).toBe(false); stop()
  })
  it('refreshes balance without creating or locking a purchase when refresh fails', async () => {
    const { flow, stop } = setup()
    expect(await flow.refreshBalance()).toBe(true)
    auth.refreshUser.mockRejectedValueOnce(new Error('balance refresh unavailable'))
    expect(await flow.refreshBalance()).toBe(false)
    expect(auth.refreshUser).toHaveBeenCalledTimes(2)
    expect(flow.pendingPurchase.value).toBeNull(); expect(flow.busy.value).toBe(false)
    expect(flow.locked.value).toBe(false); expect(flow.uncertain.value).toBe(false); stop()
  })
})
