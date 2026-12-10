import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type AxiosAdapter, type InternalAxiosRequestConfig } from 'axios'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))

import { apiClient } from '@/api/client'
import { adminPaymentAPI, type UIDRatePolicy } from '@/api/admin/payment'

const originalAdapter = apiClient.defaults.adapter
const path = '/admin/payment/chain-rates'
let seen: InternalAxiosRequestConfig[]
let stored: UIDRatePolicy & { crypto: string }

function response(config: InternalAxiosRequestConfig, data: unknown) {
  return { config, status: 200, statusText: 'OK', headers: {}, data }
}

beforeEach(() => {
  seen = []
  stored = { crypto: 'ETH', currency: 'USD', source: 'manual', fixed_rate: '2500.123456789012', adjustment: '0', trade_type: 'SELL' }
  const adapter: AxiosAdapter = async config => {
    seen.push(config)
    if (config.url !== path && config.url !== `${path}/sync`) throw new Error(`Unmodeled destination: ${config.url}`)
    if (config.method === 'get') {
      if (config.params.crypto !== stored.crypto) return response(config, { code: 400, message: 'Unexpected crypto' })
      return response(config, { code: 0, data: { policies: [{ ...stored, base_rate: '', effective_rate: stored.fixed_rate, quoted_at: '', error: '' }] } })
    }
    const body = JSON.parse(config.data as string)
    if (config.method === 'put' && config.url === path) {
      stored = body
      return response(config, { code: 0, data: { saved: true } })
    }
    if (config.method === 'post' && config.url === `${path}/sync`) {
      return response(config, { code: 409, reason: 'UID_RATE_CHANGED', message: 'Rate policy changed' })
    }
    throw new Error(`Unmodeled method: ${config.method}`)
  }
  apiClient.defaults.adapter = adapter
})

afterEach(() => { apiClient.defaults.adapter = originalAdapter })

describe('chain exchange rates through the real API client', () => {
  it('serializes precise strings, writes the selected asset and unwraps the saved quote', async () => {
    const policy = { ...stored, fixed_rate: '2499.987654321012' }
    const saved = await adminPaymentAPI.saveChainRate(policy)
    const loaded = await adminPaymentAPI.getChainRates('ETH')

    expect(saved.data).toEqual({ saved: true })
    expect(loaded.data.policies[0]).toMatchObject({ ...policy, effective_rate: policy.fixed_rate })
    expect(JSON.parse(seen[0].data as string)).toEqual(policy)
    expect(seen[1].params.crypto).toBe('ETH')
    expect(seen.map(item => item.url)).toEqual([path, path])
    expect(seen[0].headers['Accept-Language']).toBe('zh')
  })

  it('propagates a concurrent-policy response and keeps the saved manual quote', async () => {
    await expect(adminPaymentAPI.syncChainRate('ETH', 'USD')).rejects.toMatchObject({ code: 409, reason: 'UID_RATE_CHANGED' })
    expect(JSON.parse(seen[0].data as string)).toEqual({ crypto: 'ETH', currency: 'USD' })
    expect((await adminPaymentAPI.getChainRates('ETH')).data.policies[0].fixed_rate).toBe(stored.fixed_rate)
  })

  it('returns a transport error without sending a fallback request', async () => {
    const adapter: AxiosAdapter = async config => {
      seen.push(config)
      throw new AxiosError('fixture unavailable', 'ERR_NETWORK', config)
    }
    apiClient.defaults.adapter = adapter
    await expect(adminPaymentAPI.getChainRates('ETH')).rejects.toMatchObject({ message: expect.any(String) })
    expect(seen).toHaveLength(1)
    expect(seen[0].url).toBe(path)
  })
})
