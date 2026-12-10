import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, put, post } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))

vi.mock('@/api/client', () => ({ apiClient: { get, put, post } }))

import { adminPaymentAPI } from '@/api/admin/payment'

describe('UID payment rate admin API', () => {
  beforeEach(() => {
    get.mockReset().mockResolvedValue({ data: { policies: [] } })
    put.mockReset().mockResolvedValue({ data: { saved: true } })
    post.mockReset().mockResolvedValue({ data: { policies: [] } })
  })

  it('uses the dedicated UID rate contract for read, save and sync', async () => {
    const policy = { currency: 'JPY', source: 'binance_c2c' as const, fixed_rate: '', adjustment: '1.25', trade_type: 'BUY' as const }

    await adminPaymentAPI.getUIDRates()
    await adminPaymentAPI.saveUIDRate(policy)
    await adminPaymentAPI.syncUIDRate('JPY')

    expect(get).toHaveBeenCalledWith('/admin/payment/uid-rates')
    expect(put).toHaveBeenCalledWith('/admin/payment/uid-rates', policy)
    expect(post).toHaveBeenCalledWith('/admin/payment/uid-rates/sync', { currency: 'JPY' })
  })

  it('keeps chain asset queries and write bodies separate from UID rates', async () => {
    const policy = { crypto: 'ETH', currency: 'USD', source: 'manual' as const, fixed_rate: '2500.123456789012', adjustment: '0', trade_type: 'SELL' as const }

    await adminPaymentAPI.getChainRates('ETH')
    await adminPaymentAPI.saveChainRate(policy)
    await adminPaymentAPI.syncChainRate('ETH', 'USD')

    expect(get).toHaveBeenCalledWith('/admin/payment/chain-rates', { params: { crypto: 'ETH' } })
    expect(put).toHaveBeenCalledWith('/admin/payment/chain-rates', policy)
    expect(post).toHaveBeenCalledWith('/admin/payment/chain-rates/sync', { crypto: 'ETH', currency: 'USD' })
  })

  it('propagates unavailable chain rates without using a UID fallback', async () => {
    const failure = { response: { status: 503, data: { code: 'CHAIN_RATE_UNAVAILABLE' } } }
    get.mockRejectedValueOnce(failure)
    await expect(adminPaymentAPI.getChainRates('TON')).rejects.toEqual(failure)
    expect(get).toHaveBeenCalledOnce()
    expect(put).not.toHaveBeenCalled()
    expect(post).not.toHaveBeenCalled()
  })
})
