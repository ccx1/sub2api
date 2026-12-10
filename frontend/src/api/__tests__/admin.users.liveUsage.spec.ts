import { afterEach, describe, expect, it, vi } from 'vitest'
vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
import { apiClient } from '@/api/client'
import { getLiveUsage, list } from '@/api/admin/users'
const originalAdapter = apiClient.defaults.adapter
afterEach(() => { apiClient.defaults.adapter = originalAdapter })
describe('user list and independent live-usage HTTP contracts', () => {
  it('excludes blocking live reads from the list and keeps cancellation', async () => {
    const controller = new AbortController()
    apiClient.defaults.adapter = async config => {
      expect(config.url).toBe('/admin/users'); expect(config.params).toMatchObject({ skip_live_usage: true, include_subscriptions: true, page: 2, page_size: 20 })
      expect(config.signal).toBe(controller.signal)
      return { config, status: 200, statusText: 'OK', headers: {}, data: { code: 0, data: { items: [], total: 0, pages: 0 } } }
    }
    expect(await list(2, 20, { skip_live_usage: true, include_subscriptions: true }, { signal: controller.signal })).toMatchObject({ items: [] })
  })
  it('preserves unknown values and sampled timestamps rather than inventing zero', async () => {
    const snapshots = { 42: { concurrency: { value: null, sampled_at: null, stale: true }, rpm: { value: 0, sampled_at: '2026-12-09T00:00:00Z', stale: false }, refreshing: false } }
    apiClient.defaults.adapter = async config => {
      expect(config.url).toBe('/admin/users/live-usage'); expect(config.params.user_ids).toBe('42,43'); expect(config.timeout).toBe(5000)
      return { config, status: 200, statusText: 'OK', headers: {}, data: { code: 0, data: { snapshots } } }
    }
    expect(await getLiveUsage([42, 43])).toEqual({ snapshots })
  })
})
