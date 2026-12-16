import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { apiClient } from '@/api/client'
import DashboardView from '../DashboardView.vue'

const { refreshUser } = vi.hoisted(() => ({ refreshUser: vi.fn(async () => undefined) }))
vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ user: { username: 'Demo', balance: 9 }, isSimpleMode: false, refreshUser })
}))
vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/utils/creditDisplay', () => ({ formatCreditAmount: String }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<slot />' } }))

const stats = '/usage/dashboard/stats'
const trend = '/usage/dashboard/trend'
const models = '/usage/dashboard/models'
const adapter = apiClient.defaults.adapter
const calls: { path: string; params: Record<string, unknown> }[] = []
let responses: Record<string, unknown>

function hold(path: string) {
  let release!: (data: unknown) => void
  responses[path] = new Promise((resolve) => { release = resolve })
  return release
}

beforeEach(() => {
  refreshUser.mockClear()
  calls.length = 0
  responses = {
    [stats]: { rpm: 3, tpm: 4, today_actual_cost: 1, total_actual_cost: 2 },
    [trend]: { trend: [{ date: 'day', requests: 7 }] },
    [models]: { models: [{ model: 'demo' }] },
    '/usage': { items: [{ id: 9 }] },
    '/user/platform-quotas': { platform_quotas: [] }
  }
  apiClient.defaults.adapter = async (config) => {
    const path = config.url ?? ''
    if (config.method !== 'get' || !(path in responses)) throw new Error(path)
    calls.push({ path, params: config.params })
    const data = await responses[path]
    return { status: 200, statusText: 'OK', config, headers: {}, data: { code: data ? 0 : 1, data } }
  }
})

afterEach(() => { apiClient.defaults.adapter = adapter })

function render() {
  return shallowMount(DashboardView, { global: { stubs: { AppLayout: false } } })
}

it('shows ready sections and actions while the summary is pending, without a second profile request', async () => {
  const release = hold(stats)
  const page = render()
  await flushPromises()
  expect(page.findComponent({ name: 'UserDashboardQuickActions' }).exists()).toBe(true)
  expect(page.getComponent({ name: 'UsageOverview' }).props('data')).toEqual([{ date: 'day', requests: 7 }])
  expect(page.getComponent({ name: 'UserDashboardRecentUsage' }).props('data')).toEqual([{ id: 9 }])
  expect(page.find('[aria-busy="true"]').exists()).toBe(true)
  expect(refreshUser).not.toHaveBeenCalled()
  expect(calls.find((c) => c.path === '/usage')?.params).toMatchObject({ page: 1, page_size: 5 })
  release({ rpm: 7, tpm: 5, today_actual_cost: 2, total_actual_cost: 11 })
  await flushPromises()
  expect(page.text()).toContain('7 RPM')
  page.unmount()
})

it('keeps the trend and recent usage after a summary failure and retries on refresh', async () => {
  responses[stats] = null
  const page = render()
  await flushPromises()
  expect(page.get('[role="alert"]').text()).toContain('dashboardUI.failed')
  expect(page.findComponent({ name: 'UsageOverview' }).exists()).toBe(true)
  expect(page.findComponent({ name: 'UserDashboardRecentUsage' }).exists()).toBe(true)
  responses[stats] = { rpm: 8, tpm: 1, today_actual_cost: 0, total_actual_cost: 0 }
  await page.get('.lead-actions button').trigger('click')
  await flushPromises()
  expect(refreshUser).toHaveBeenCalledOnce()
  expect(page.text()).toContain('8 RPM')
  expect(page.find('[role="alert"]').exists()).toBe(false)
  page.unmount()
})

it('isolates slow model statistics and ignores a late trend from the old date range', async () => {
  const oldTrend = hold(trend)
  const oldModels = hold(models)
  const page = render()
  await flushPromises()
  const overview = page.getComponent({ name: 'UsageOverview' })
  responses[trend] = { trend: [{ date: 'new', requests: 10 }] }
  responses[models] = null
  overview.vm.$emit('range', { startDate: '2026-12-01', endDate: '2026-12-01' })
  await flushPromises()
  expect(overview.props('data')).toEqual([{ date: 'new', requests: 10 }])
  expect(overview.props('error')).toBe(false)
  expect(page.find('[role="alert"]').exists()).toBe(true)
  oldTrend({ trend: [{ date: 'old', requests: 99 }] })
  oldModels({ models: [] })
  await flushPromises()
  expect(overview.props('data')).toEqual([{ date: 'new', requests: 10 }])
  expect(calls.filter((c) => c.path === trend)[1]?.params).toMatchObject({ granularity: 'hour' })
  page.unmount()
})

it('retains the last summary and lets users retry only that section when a refresh fails', async () => {
  const page = render()
  await flushPromises()
  responses[stats] = null
  await page.get('.lead-actions button').trigger('click')
  await flushPromises()
  expect(page.text()).toContain('3 RPM')
  responses[stats] = { rpm: 9, tpm: 1, today_actual_cost: 0, total_actual_cost: 0 }
  calls.length = 0
  await page.get('[role="alert"] button').trigger('click')
  await flushPromises()
  expect(calls.map((c) => c.path)).toEqual([stats])
  expect(page.text()).toContain('9 RPM')
  page.unmount()
})

it('does not wait for a slow account refresh to update usage', async () => {
  let finish!: () => void
  refreshUser.mockImplementationOnce(() => new Promise<undefined>((resolve) => {
    finish = () => resolve(undefined)
  }))
  const page = render()
  await flushPromises()
  responses[stats] = { rpm: 12, tpm: 2, today_actual_cost: 1, total_actual_cost: 2 }
  await page.get('.lead-actions button').trigger('click')
  await flushPromises()
  expect(page.text()).toContain('12 RPM')
  finish()
  await flushPromises()
  page.unmount()
})
