import { effectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useLottery } from '../useLottery'
import type { DrawBatch, UserState } from '../types'
import type { FragmentExchangePreview } from '../fragmentModels'

const { api, refreshUser } = vi.hoisted(() => ({
  api: { getCurrent: vi.fn(), draw: vi.fn(), getWinners: vi.fn(), exchange: vi.fn() }, refreshUser: vi.fn()
}))
vi.mock('@/api/lottery', () => ({ default: api, createLotteryRequestKey: () => crypto.randomUUID() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 7 }, refreshUser }) }))
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}
const account = (available = 12) => ({ effective_recharge_cny: 1280, earned_chances: 25, granted_chances: 0,
  used_chances: 25 - available, available_chances: available, recharge_progress_cny: 30, next_chance_cny: 20,
  fragments: 18, exchanged_balance: 0, pending_recharge_orders: 0 })
const state = (): UserState => ({ config: { version: 1, enabled: true, title: 'Lottery', starts_at: null, ends_at: null,
  recharge_basis: 'lifetime', threshold_cny: 50, rules: '', prizes: [], fragment_rule: { version: 3, enabled: true, required: 20, balance: 1 } },
  account: account(), server_time: '2026-11-27T00:00:00Z' })
const batch = (): DrawBatch => ({ id: 'batch-server', count: 10, results: [], account: account(2), replayed: false })
function setup() {
  const scope = effectScope(), flow = scope.run(useLottery)!
  return { flow, stop: () => scope.stop() }
}

describe('lottery server operation state', () => {
  beforeEach(() => {
    vi.clearAllMocks(); sessionStorage.clear()
    api.getCurrent.mockResolvedValue(state()); api.getWinners.mockResolvedValue({ items: [] })
    refreshUser.mockResolvedValue({}); api.draw.mockResolvedValue(batch()); api.exchange.mockResolvedValue({ id: 42, status: 'fulfilled' })
  })
  it('locks simultaneous draw actions and trusts the returned ten-draw account snapshot', async () => {
    const { flow, stop } = setup(); await flow.load(); const request = deferred<DrawBatch>(); api.draw.mockReturnValue(request.promise)
    const first = flow.draw(10); await flow.draw(1)
    expect(api.draw).toHaveBeenCalledTimes(1); expect(flow.busy.value).toBe(true)
    request.resolve(batch()); await first
    expect(flow.state.value?.account.available_chances).toBe(2); expect(flow.result.value?.id).toBe('batch-server')
    expect(flow.busy.value).toBe(true); flow.finishDraw(); expect(flow.busy.value).toBe(false); stop()
  })
  it('retries an unknown result using the same key and original count', async () => {
    const { flow, stop } = setup(); await flow.load(); api.draw.mockRejectedValueOnce(new Error('network lost'))
    await flow.draw(10); const [count, key] = api.draw.mock.calls[0]
    expect(flow.uncertain.value).toBe(true); expect(flow.locked.value).toBe(true)
    expect(sessionStorage.getItem('lottery:7:draw')).toContain(key)
    await flow.draw(1)
    expect(api.draw.mock.calls[1]).toEqual([count, key]); expect(flow.pendingDraw.value).toBeNull()
    expect(sessionStorage.getItem('lottery:7:draw')).toBeNull(); stop()
  })
  it('restores an outstanding draw after reload instead of creating a new operation', async () => {
    sessionStorage.setItem('lottery:7:draw', JSON.stringify({ key: 'existing-operation', count: 10 }))
    const { flow, stop } = setup(); await flow.draw(1)
    expect(api.draw).toHaveBeenCalledWith(10, 'existing-operation'); stop()
  })
  it('does not allow a new draw when remaining chances are insufficient', async () => {
    const { flow, stop } = setup(); api.getCurrent.mockResolvedValue({ ...state(), account: account(0) }); await flow.load(); await flow.draw(1)
    expect(api.draw).not.toHaveBeenCalled(); expect(flow.pendingDraw.value).toBeNull(); stop()
  })
  it('rejects stale refresh data that was requested before a committed draw', async () => {
    const { flow, stop } = setup(); await flow.load(); const refresh = deferred<UserState>(); api.getCurrent.mockReturnValueOnce(refresh.promise)
    const loading = flow.load(); await flow.draw(10); refresh.resolve(state()); await loading
    expect(flow.state.value?.account.available_chances).toBe(2); stop()
  })
  it('locks exchange submissions and keeps a lost-response exchange key and version', async () => {
    const { flow, stop } = setup(); await flow.load(); api.exchange.mockRejectedValueOnce(new Error('timeout'))
    expect(await flow.exchange(3)).toBe(false); const key = api.exchange.mock.calls[0][1]
    expect(flow.pendingExchange.value).toMatchObject({ rule: 3, key }); await flow.draw(1); expect(api.draw).not.toHaveBeenCalled()
    expect(await flow.exchange(4)).toBe(true); expect(api.exchange.mock.calls[1]).toEqual([3, key]); expect(flow.pendingExchange.value).toBeNull()
    expect(refreshUser).toHaveBeenCalled(); stop()
  })
  it('does not retry an accepted exchange when refreshing authentication fails', async () => {
    const { flow, stop } = setup(); await flow.load(); refreshUser.mockRejectedValueOnce(new Error('refresh failed'))
    expect(await flow.exchange(3)).toBe(true); expect(api.exchange).toHaveBeenCalledTimes(1)
    expect(flow.pendingExchange.value).toBeNull(); stop()
  })
  it('keeps pending keys on disposal while ignoring a late server state response', async () => {
    const { flow, stop } = setup(); const request = deferred<UserState>(); api.getCurrent.mockReturnValueOnce(request.promise)
    const loading = flow.load(); stop(); request.resolve(state()); await loading; await flushPromises()
    expect(flow.state.value).toBeNull()
  })
  it('clears a definitively rejected draw key and reloads qualification without uncertainty', async () => {
    const { flow, stop } = setup(); await flow.load(); api.draw.mockRejectedValueOnce({ reason: 'LOTTERY_CONFLICT', message: 'Not enough chances' })
    await flow.draw(10); await flushPromises()
    expect(flow.pendingDraw.value).toBeNull(); expect(flow.uncertain.value).toBe(false)
    expect(flow.error.value).toBe('Not enough chances'); expect(api.getCurrent).toHaveBeenCalledTimes(2)
    expect(sessionStorage.getItem('lottery:7:draw')).toBeNull(); stop()
  })
  it('allows a fresh exchange preview after a definitive rule-version rejection', async () => {
    const { flow, stop } = setup(); await flow.load(); api.exchange.mockRejectedValueOnce({ reason: 'LOTTERY_CONFLICT', message: 'Rule changed' })
    await flow.exchange(3); const oldKey = api.exchange.mock.calls[0][1]; await flushPromises()
    expect(flow.pendingExchange.value).toBeNull(); expect(flow.uncertain.value).toBe(false)
    await flow.exchange(4); expect(api.exchange.mock.calls[1][0]).toBe(4); expect(api.exchange.mock.calls[1][1]).not.toBe(oldKey); stop()
  })
  it('retains an ambiguous concurrent-update key for retries', async () => {
    const { flow, stop } = setup(); await flow.load(); api.draw.mockRejectedValueOnce({ reason: 'LOTTERY_CONCURRENT_UPDATE', message: 'Retry original' })
    await flow.draw(1); expect(flow.pendingDraw.value).not.toBeNull(); expect(flow.uncertain.value).toBe(true); stop()
  })
  it.each(['COUPON_ISSUE_LIMIT', 'COUPON_UNAVAILABLE', 'COUPON_INVALID', 'LOTTERY_INVALID_COUPON'])('unlocks a rolled-back coupon draw after %s', async reason => {
    const { flow, stop } = setup(); await flow.load()
    api.draw.mockRejectedValueOnce({ reason, message: 'Coupon unavailable' })
    await flow.draw(10); await flushPromises()
    expect(flow.pendingDraw.value).toBeNull(); expect(flow.uncertain.value).toBe(false)
    expect(flow.locked.value).toBe(false); expect(flow.state.value?.account.available_chances).toBe(12)
    expect(sessionStorage.getItem('lottery:7:draw')).toBeNull(); stop()
  })
  it('persists the original exchange preview when a response is unknown', async () => {
    const { flow, stop } = setup(); await flow.load(); api.exchange.mockRejectedValueOnce(new Error('unknown'))
    await flow.exchange(3); const pending = JSON.parse(sessionStorage.getItem('lottery:7:exchange')!)
    expect(pending.preview).toEqual({ version: 3, enabled: true, required: 20, balance: 1 })
    stop(); const resumed = setup(); expect(resumed.flow.pendingExchange.value?.preview?.required).toBe(20); resumed.stop()
  })
  it('freezes typed rule identity version and preview across network failures and reload', async () => {
    const preview: FragmentExchangePreview = { id: 'silver-to-gold', version: 8, enabled: true, required: 20, balance: 0,
      source_fragment_id: 'silver', source_fragment_name: '银片', reward_type: 'fragment', target_fragment_id: 'gold', target_fragment_name: '金片', target_fragment_count: 2 }
    const first = setup(); await first.flow.load(); api.exchange.mockRejectedValueOnce(new Error('reply lost'))
    await first.flow.exchange(8, preview.id, preview); const key = api.exchange.mock.calls[0][1]
    expect(JSON.parse(sessionStorage.getItem('lottery:7:exchange')!)).toMatchObject({ key, rule: 8, rule_id: 'silver-to-gold', preview })
    preview.source_fragment_name = '后来名称'; first.stop()
    const second = setup(); await second.flow.load(); expect(second.flow.pendingExchange.value?.preview?.source_fragment_name).toBe('银片')
    await second.flow.exchange(20, 'different-rule', { ...preview, version: 20 })
    expect(api.exchange.mock.calls[1]).toEqual([8, key, 'silver-to-gold']); expect(second.flow.pendingExchange.value).toBeNull(); second.stop()
  })
  it('refreshes both typed wallets after fragment conversion and keeps server chances unchanged', async () => {
    const { flow, stop } = setup(); await flow.load(); const before = flow.state.value!.account.available_chances
    const updated = state(); updated.account.fragment_wallets = [
      { fragment_id: 'silver', fragment_name: '银片', balance: 0, enabled: true }, { fragment_id: 'gold', fragment_name: '金片', balance: 3, enabled: true }]
    api.getCurrent.mockResolvedValue(updated)
    api.exchange.mockResolvedValue({ id: 42, status: 'fulfilled', reward_type: 'fragment', balance: 0, target_fragment_count: 2 })
    expect(await flow.exchange(8, 'silver-to-gold')).toBe(true)
    expect(flow.state.value?.account.fragment_wallets).toEqual(updated.account.fragment_wallets)
    expect(flow.state.value?.account.available_chances).toBe(before); expect(flow.lastExchange.value?.reward_type).toBe('fragment')
    expect(api.draw).not.toHaveBeenCalled(); stop()
  })
  it('retains the typed rule identifier on definite errors only until the rejected operation is cleared', async () => {
    const { flow, stop } = setup(); await flow.load(); api.exchange.mockRejectedValueOnce({ reason: 'LOTTERY_CONFLICT', message: 'Rule changed' })
    await flow.exchange(3, 'old-rule'); const key = api.exchange.mock.calls[0][1]
    expect(flow.pendingExchange.value).toBeNull(); await flow.exchange(4, 'new-rule')
    expect(api.exchange.mock.calls[1][0]).toBe(4); expect(api.exchange.mock.calls[1][2]).toBe('new-rule'); expect(api.exchange.mock.calls[1][1]).not.toBe(key); stop()
  })
})
