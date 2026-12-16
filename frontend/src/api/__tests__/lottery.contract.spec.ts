import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type AxiosAdapter, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import lotteryAPI from '@/api/lottery'
import adminLotteryAPI from '@/api/admin/lottery'
import userAPI from '@/api/user'
import type { Config, PurchaseCount } from '@/features/lottery/types'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))

const originalAdapter = apiClient.defaults.adapter
let requests: InternalAxiosRequestConfig[]

function respond(data: unknown, status = 200): AxiosAdapter {
  return async config => {
    requests.push(config)
    const response = { data, status, statusText: 'test', headers: {}, config }
    if (status >= 400) throw new AxiosError('request rejected', 'ERR_BAD_REQUEST', config, undefined, response)
    return response
  }
}

describe('lottery HTTP contract through the real client', () => {
  beforeEach(() => { requests = []; localStorage.setItem('auth_token', 'isolated-test-token') })
  afterEach(() => { apiClient.defaults.adapter = originalAdapter; localStorage.removeItem('auth_token') })

  it.each([true, false])('round-trips an explicit grand-prize marker %s in administrator settings', async marker => {
    const config = { version: 8, prizes: [{ id: 'grand', type: 'custom', is_grand_prize: marker }] } as unknown as Config
    apiClient.defaults.adapter = respond({ code: 0, data: config })
    const saved = await adminLotteryAPI.saveConfig(config, 'grand-save')
    expect(saved.prizes[0].is_grand_prize).toBe(marker)
    expect(JSON.parse(requests[0].data).prizes[0].is_grand_prize).toBe(marker)
    expect(requests[0].url).toBe('/admin/lottery/config')
    expect(requests[0].method).toBe('put')
    expect(requests[0].headers.get('Idempotency-Key')).toBe('grand-save')
  })

  it('retains the winning snapshot marker through draw and paginated history responses', async () => {
    const record = { id: 81, prize: { id: 'grand', type: 'custom', is_grand_prize: true }, status: 'pending' }
    apiClient.defaults.adapter = respond({ code: 0, data: { id: 'grand-batch', count: 1, results: [record] } })
    expect((await lotteryAPI.draw(1, 'grand-draw')).results[0].prize.is_grand_prize).toBe(true)
    expect(JSON.parse(requests[0].data)).toEqual({ count: 1 })
    apiClient.defaults.adapter = respond({ code: 0, data: { items: [record], total: 1, page: 1 } })
    expect((await lotteryAPI.getRecords()).items[0].prize.is_grand_prize).toBe(true)
    expect(requests[1].url).toBe('/lottery/records')
  })

  it('uses the same batch key and count on retries and unwraps the server result', async () => {
    apiClient.defaults.adapter = respond({ code: 0, message: 'success', data: { id: 'persisted-batch', count: 10, results: [] } })
    const result = await lotteryAPI.draw(10, 'stable-batch-key')
    await lotteryAPI.draw(10, 'stable-batch-key')
    expect(result.id).toBe('persisted-batch')
    expect(requests).toHaveLength(2)
    for (const request of requests) {
      expect(request.url).toBe('/lottery/draw')
      expect(JSON.parse(request.data)).toEqual({ count: 10 })
      expect(request.headers.get('Idempotency-Key')).toBe('stable-batch-key')
      expect(request.headers.get('Authorization')).toBe('Bearer isolated-test-token')
    }
  })

  it('keeps server pagination and exchange rule versions', async () => {
    const page = { items: [], total: 41, page: 3, page_size: 10, pages: 5 }
    apiClient.defaults.adapter = respond({ code: 0, data: page })
    expect(await lotteryAPI.getRecords({ page: 3, page_size: 10, wins_only: true })).toEqual(page)
    expect(requests[0].params).toMatchObject({ page: 3, page_size: 10, wins_only: true })
    await lotteryAPI.exchange(7, 'exchange-key')
    expect(JSON.parse(requests[1].data)).toEqual({ rule_version: 7 })
    expect(requests[1].headers.get('Idempotency-Key')).toBe('exchange-key')
  })

  it('preserves business refusal reasons for safe pending-key handling', async () => {
    apiClient.defaults.adapter = respond({ code: 409, reason: 'LOTTERY_CONFLICT', message: '规则已经更新' }, 409)
    await expect(lotteryAPI.exchange(3, 'original-rule')).rejects.toMatchObject({ status: 409, reason: 'LOTTERY_CONFLICT' })
    expect(requests).toHaveLength(1)
  })

  it.each([1, 5, 10, 20, 50, 100] as PurchaseCount[])('purchases %i chances with the confirmed configuration and original key', async count => {
    const purchase = { id: 42, count, unit_price: 0.1, cost: count / 10, balance: 5, config_version: 7, replayed: true }
    apiClient.defaults.adapter = respond({ code: 0, data: purchase })
    expect(await lotteryAPI.purchaseChances(count, 7, 'purchase-key')).toEqual(purchase)
    await lotteryAPI.purchaseChances(count, 7, 'purchase-key')
    for (const request of requests) {
      expect(request.method).toBe('post')
      expect(request.url).toBe('/lottery/chances/purchase')
      expect(JSON.parse(request.data)).toEqual({ count, config_version: 7 })
      expect(request.headers.get('Idempotency-Key')).toBe('purchase-key')
    }
  })

  it('preserves insufficient-balance and changed-price refusal through the real purchase adapter', async () => {
    apiClient.defaults.adapter = respond({ code: 409, reason: 'LOTTERY_CONFLICT', message: '账户余额不足' }, 409)
    await expect(lotteryAPI.purchaseChances(5, 7, 'not-enough')).rejects.toMatchObject({ status: 409, reason: 'LOTTERY_CONFLICT', message: '账户余额不足' })
    expect(requests).toHaveLength(1)
  })

  it('identifies an administrator-defined bundle without trusting its client-side price', async () => {
    apiClient.defaults.adapter = respond({ code: 0, data: { id: 51, option_id: 'custom-seven', count: 7, cost: 0.85 } })
    const record = await lotteryAPI.purchaseChances(7, 9, 'seven-key', 'custom-seven')
    expect(record.cost).toBe(0.85)
    expect(JSON.parse(requests[0].data)).toEqual({ count: 7, config_version: 9, option_id: 'custom-seven' })
    expect(requests[0].headers.get('Idempotency-Key')).toBe('seven-key')
  })

  it('reads the existing affiliate invitation code through the authenticated user client', async () => {
    apiClient.defaults.adapter = respond({ code: 0, data: { aff_code: 'SHARED-CODE', user_id: 7 } })
    const detail = await userAPI.getAffiliateDetail()
    expect(detail.aff_code).toBe('SHARED-CODE')
    expect(requests[0].url).toBe('/user/aff')
    expect(requests[0].method).toBe('get')
    expect(requests[0].headers.get('Authorization')).toBe('Bearer isolated-test-token')
  })

  it('keeps the chosen conversion rule when exchanging one fragment type for another', async () => {
    apiClient.defaults.adapter = respond({ code: 0, data: { id: 8, reward_type: 'fragment', target_fragment_count: 1 } })
    const first = await lotteryAPI.exchange(4, 'fragment-chain-key', 'basic-to-premium')
    await lotteryAPI.exchange(4, 'fragment-chain-key', 'basic-to-premium')
    expect(first.reward_type).toBe('fragment')
    for (const request of requests) {
      expect(JSON.parse(request.data)).toEqual({ rule_version: 4, rule_id: 'basic-to-premium' })
      expect(request.headers.get('Idempotency-Key')).toBe('fragment-chain-key')
    }
  })

  it('sends admin grants without a client operator and retries the original reward record', async () => {
    apiClient.defaults.adapter = respond({ code: 0, data: { id: 12 } })
    await adminLotteryAPI.grant({ user_id: 9, count: 150, reason: '活动补偿' }, 'grant-key')
    expect(JSON.parse(requests[0].data)).toEqual({ user_id: 9, count: 150, reason: '活动补偿' })
    await adminLotteryAPI.fulfill(12, 'original-fulfillment')
    expect(requests[1].url).toBe('/admin/lottery/records/12/fulfill')
    expect(requests[1].headers.get('Idempotency-Key')).toBe('original-fulfillment')
  })

  it('queries administrator purchase records with identity filters and keeps money precision', async () => {
    const record = { id: 91, user_id: 7, user_email: 'alice@example.test', option_id: 'five', count: 5,
      cost: 0.00000001, balance_after: 9.99999999, config_version: 4, created_at: '2026-11-27T00:00:00Z' }
    const page = { items: [record], total: 41, page: 3, page_size: 10, pages: 5 }
    apiClient.defaults.adapter = respond({ code: 0, data: page })
    expect(await adminLotteryAPI.getPurchases({ page: 3, page_size: 10, user_id: 7, search: 'Alice@' })).toEqual(page)
    expect(requests[0].method).toBe('get')
    expect(requests[0].url).toBe('/admin/lottery/purchases')
    expect(requests[0].params).toEqual({ page: 3, page_size: 10, user_id: 7, search: 'Alice@', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
    expect(requests[0].headers.get('Authorization')).toBe('Bearer isolated-test-token')
  })

  it('preserves administrator purchase-query errors through the real client', async () => {
    apiClient.defaults.adapter = respond({ code: 503, message: 'Purchase history unavailable' }, 503)
    await expect(adminLotteryAPI.getPurchases()).rejects.toMatchObject({ status: 503, message: 'Purchase history unavailable' })
    expect(requests).toHaveLength(1)
    expect(requests[0].params).toEqual({ timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
  })

  it('round-trips the full administrator guarantee rule through the real API adapter', async () => {
    const guarantee = { enabled: true, mode: 'miss', threshold: 20, prize_ids: ['hidden-zero-odds', 'gift'] }
    const config = { version: 8, guarantee } as Config
    apiClient.defaults.adapter = respond({ code: 0, data: { ...config, version: 9 } })
    expect((await adminLotteryAPI.saveConfig(config, 'guarantee-save')).guarantee).toEqual(guarantee)
    expect(requests[0].url).toBe('/admin/lottery/config')
    expect(requests[0].method).toBe('put')
    expect(JSON.parse(requests[0].data)).toEqual(config)
    expect(requests[0].headers.get('Idempotency-Key')).toBe('guarantee-save')
  })

  it('preserves a guaranteed result and its original chance count through draw and history clients', async () => {
    const record = { id: 21, prize: { id: 'gift', guarantee_mode: 'interval' }, status: 'pending' }
    apiClient.defaults.adapter = respond({ code: 0, data: { id: 'guaranteed-batch', count: 1, results: [record] } })
    const batch = await lotteryAPI.draw(1, 'guaranteed-draw')
    expect(batch.count).toBe(1)
    expect(batch.results[0].prize.guarantee_mode).toBe('interval')
    expect(JSON.parse(requests[0].data)).toEqual({ count: 1 })
    apiClient.defaults.adapter = respond({ code: 0, data: { items: [record], total: 1, page: 1 } })
    expect((await lotteryAPI.getRecords()).items[0].prize.guarantee_mode).toBe('interval')
  })
})
