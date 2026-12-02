import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { CreditDisplaySettings } from '@/types/creditDisplay'
import { useAppStore } from '@/stores/app'
import { formatCreditAmount, normalizeCreditDisplaySettings, setCreditDisplayAudience, setCreditDisplaySettings } from '@/utils/creditDisplay'
import { updateSettings } from '@/api/admin/settings'

const transport = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: transport, default: transport }))
vi.mock('@/api/admin/system', () => ({ checkUpdates: vi.fn() }))

beforeEach(() => { setActivePinia(createPinia()); delete window.__APP_CONFIG__; setCreditDisplaySettings(); setCreditDisplayAudience('user'); vi.clearAllMocks() })
afterEach(() => { delete window.__APP_CONFIG__; setCreditDisplaySettings(); setCreditDisplayAudience('user') })

describe('credit settings through the real API adapters and public store', () => {
  it('saves, reloads and renders the same unit without changing payment settings', async () => {
    let saved: CreditDisplaySettings | undefined
    transport.put.mockImplementation(async (path, payload) => {
      expect(path).toBe('/admin/settings')
      saved = normalizeCreditDisplaySettings(payload.credit_display)
      return { data: { credit_display: saved } }
    })
    transport.get.mockImplementation(async path => {
      expect(path).toBe('/settings/public')
      return { data: { site_name: 'Test', credit_display: saved } }
    })
    const app = useAppStore()
    await app.fetchPublicSettings(true)
    expect(formatCreditAmount(12.25)).toBe('$12.25')
    await updateSettings({ credit_display: { mode: 'custom', name: 'Stars', symbol: '★', position: 'suffix' } })
    expect(transport.put.mock.calls[0]?.[1]).not.toHaveProperty('payment_subscription_usd_to_cny_rate')
    await app.fetchPublicSettings(true)
    expect(formatCreditAmount(12.25)).toBe('12.25 ★')
    expect(app.cachedPublicSettings?.credit_display).toEqual(saved)
    expect(window.__APP_CONFIG__?.credit_display).toEqual(saved)
    expect(saved?.scope).toBe('users')
    setCreditDisplayAudience('admin')
    expect(formatCreditAmount(12.25)).toBe('$12.25')
    await updateSettings({ credit_display: { ...saved!, scope: 'all' } })
    await app.fetchPublicSettings(true)
    expect(formatCreditAmount(12.25)).toBe('12.25 ★')
    expect(window.__APP_CONFIG__?.credit_display?.scope).toBe('all')
    setCreditDisplaySettings()
    const reloaded = useAppStore(createPinia())
    expect(reloaded.initFromInjectedConfig()).toBe(true)
    expect(formatCreditAmount(12.25)).toBe('12.25 ★')
    transport.get.mockRejectedValueOnce(new Error('unavailable'))
    await reloaded.fetchPublicSettings(true)
    expect(formatCreditAmount(12.25)).toBe('12.25 ★')
  })
})
