import { describe, expect, it, vi } from 'vitest'
const seen: Array<{ path?: string; method?: string; payload?: unknown }> = []
vi.mock('@/api/client', async () => {
  const { default: axios } = await import('axios')
  return { apiClient: axios.create({ adapter: async config => {
    seen.push({ path: config.url, method: config.method, payload: config.data && JSON.parse(config.data) })
    return { config, data: {}, headers: {}, status: 200, statusText: 'OK' }
  } }) }
})
import { bepusdtAPI } from '../bepusdt'
describe('built-in collection HTTP contract', () => {
  it('keeps wallet, network and exchange-rate writes in the administrator scope', async () => {
    seen.length = 0
    const wallet = { id: 0, name: 'Base', address: '0x1111111111111111111111111111111111111111', trade_type: 'usdc.base', status: 1, remark: '' }
    const policy = { crypto: 'USDC', fiat: 'USD', source: 'manual' as const, adjustment: '0', fixed_rate: '1', trade_type: '' }
    await bepusdtAPI.get(); await bepusdtAPI.checkNodes(); await bepusdtAPI.saveSettings({ rpc_endpoint_base: 'https://rpc.example' })
    await bepusdtAPI.saveWallet(wallet); await bepusdtAPI.saveWallet({ ...wallet, id: 7 }); await bepusdtAPI.deleteWallet(7)
    await bepusdtAPI.syncRates(); await bepusdtAPI.saveRate('USD', 'USDC', '1'); await bepusdtAPI.saveRatePolicy(policy)
    expect(seen.map(row => [row.method, row.path])).toEqual([
      ['get', '/admin/payment/bepusdt'], ['post', '/admin/payment/bepusdt/nodes/check'], ['put', '/admin/payment/bepusdt/settings'],
      ['post', '/admin/payment/bepusdt/wallets'], ['put', '/admin/payment/bepusdt/wallets/7'], ['delete', '/admin/payment/bepusdt/wallets/7'],
      ['post', '/admin/payment/bepusdt/rates/sync'], ['post', '/admin/payment/bepusdt/rates'], ['put', '/admin/payment/bepusdt/rate-policy'],
    ])
    expect(seen[2].payload).toEqual({ settings: { rpc_endpoint_base: 'https://rpc.example' } })
    expect(seen[3].payload).toEqual(wallet)
    expect(seen[8].payload).toEqual(policy)
  })
})
