import { afterEach, describe, expect, it, vi } from 'vitest'
vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
import { apiClient } from '@/api/client'
import { update } from '@/api/admin/accounts'
import { adminPaymentAPI } from '@/api/admin/payment'
import { defaultCostGuardConfig } from '@/utils/upstreamCostGuard'
const originalAdapter = apiClient.defaults.adapter
afterEach(() => { apiClient.defaults.adapter = originalAdapter })
describe('account guard and payment HTTP contracts', () => {
  it('preserves ordinary account fields while omitting independently versioned guard and server-owned state', async () => {
    const input = { name: 'Renamed', extra: { local_flag: true, upstream_cost_guard: defaultCostGuardConfig(), upstream_cost_guard_state: { held: true }, oauth_initial_proxy_required: true } }
    apiClient.defaults.adapter = async config => {
      expect(config.method).toBe('put'); expect(config.url).toBe('/admin/accounts/42')
      expect(JSON.parse(config.data)).toEqual({ name: 'Renamed', extra: { local_flag: true } })
      return { config, status: 200, statusText: 'OK', headers: {}, data: { code: 0, data: { id: 42, name: 'Renamed' } } }
    }
    expect(await update(42, input)).toMatchObject({ id: 42, name: 'Renamed' })
    expect(input.extra.upstream_cost_guard_state.held).toBe(true)
  })
  it.each([false, true])('sends payment review confirmation only after explicit confirmation: %s', async confirmed => {
    apiClient.defaults.adapter = async config => {
      expect(config.url).toBe('/admin/payment/orders/42/retry')
      expect(config.data ? JSON.parse(config.data) : undefined).toEqual(confirmed ? { confirmed_review: true } : undefined)
      return { config, status: 200, statusText: 'OK', headers: {}, data: { code: 0, data: { success: true } } }
    }
    await adminPaymentAPI.retryRecharge(42, confirmed)
  })
})
