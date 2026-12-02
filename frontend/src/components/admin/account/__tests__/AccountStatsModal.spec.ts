import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AccountStatsModal from '../AccountStatsModal.vue'
import type { Account, AccountUsageStatsResponse } from '@/types'
import { setCreditDisplaySettings } from '@/utils/creditDisplay'

afterEach(() => setCreditDisplaySettings())

const { getStats } = vi.hoisted(() => ({
  getStats: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      getStats
    }
  }
}))

vi.mock('vue-chartjs', () => ({
  Line: {
    name: 'Line',
    props: ['data', 'options'],
    template: '<div class="chart-data">{{ JSON.stringify(data) }}</div>'
  }
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

function makeStats(withUpstreamErrors: boolean): AccountUsageStatsResponse {
  const errors = (value: number) => (withUpstreamErrors ? { upstream_errors: value } : {})
  return {
    history: [
      { date: '2026-11-10', label: '11/10', requests: 5, tokens: 100, cost: 1, actual_cost: 1, user_cost: 1, ...errors(0) },
      { date: '2026-11-11', label: '11/11', requests: 0, tokens: 0, cost: 0, actual_cost: 0, user_cost: 0, ...errors(4) },
      { date: '2026-11-12', label: '11/12', requests: 3, tokens: 50, cost: 1, actual_cost: 1, user_cost: 1, ...errors(2) }
    ],
    summary: {
      days: 30,
      actual_days_used: 2,
      total_cost: 2,
      total_user_cost: 2,
      total_standard_cost: 2,
      total_requests: 8,
      total_tokens: 150,
      avg_daily_cost: 1,
      avg_daily_user_cost: 1,
      avg_daily_requests: 4,
      avg_daily_tokens: 75,
      avg_duration_ms: 100,
      ...(withUpstreamErrors ? { total_upstream_errors: 6, today_upstream_errors: 2 } : {}),
      today: { date: '2026-11-12', cost: 1, user_cost: 1, requests: 3, tokens: 50 },
      highest_cost_day: null,
      highest_request_day: null
    },
    models: [],
    endpoints: [],
    upstream_endpoints: []
  } as AccountUsageStatsResponse
}

const mountModal = async () => {
  const wrapper = mount(AccountStatsModal, {
    props: { show: false, account: { id: 1, name: 'acc', status: 'active' } as Account },
    global: {
      stubs: {
        BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
        ModelDistributionChart: true,
        EndpointDistributionChart: true,
        LoadingSpinner: true,
        Icon: true
      }
    }
  })
  await wrapper.setProps({ show: true })
  await flushPromises()
  return wrapper
}

describe('AccountStatsModal upstream errors', () => {
  it('formats user charges as credits while keeping the account USD series and tooltip', async () => {
    setCreditDisplaySettings({ mode: 'diamond' })
    getStats.mockResolvedValueOnce(makeStats(false))
    const wrapper = await mountModal()
    expect(wrapper.text()).toContain('💎2.00')
    expect(wrapper.text()).toContain('$2.00')
    const chart = wrapper.findComponent({ name: 'Line' })
    const datasets = chart.props('data').datasets
    expect(datasets[0].label).toContain('USD')
    expect(datasets[1].label).not.toContain('USD')
    const callback = chart.props('options').plugins.tooltip.callbacks.label
    expect(callback({ dataset: datasets[0], raw: 1 })).toContain('$1.00')
    expect(callback({ dataset: datasets[1], raw: 1 })).toContain('💎1.00')
    wrapper.unmount()
  })

  it('shows retryable errors and preserves successful data during a failed refresh', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    getStats.mockRejectedValueOnce(new Error('fixture HTTP 500'))
    const wrapper = await mountModal()
    expect(getStats).toHaveBeenCalledWith(1, 30, expect.objectContaining({ signal: expect.any(AbortSignal) }))
    expect(wrapper.text()).not.toContain('admin.accounts.stats.noData')
    expect(wrapper.get('[role="alert"]').text()).toContain('admin.accounts.statsRead.failed')
    getStats.mockResolvedValueOnce(makeStats(false))
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.find('.chart-data').exists()).toBe(true)
    wrapper.unmount()
    log.mockRestore()
  })
  it('cancels an old account request and ignores its late result', async () => {
    let resolve!: (value: AccountUsageStatsResponse) => void
    getStats.mockImplementationOnce(() => new Promise<AccountUsageStatsResponse>(done => { resolve = done }))
    const wrapper = await mountModal()
    const firstSignal = getStats.mock.calls[0][2].signal as AbortSignal
    getStats.mockResolvedValueOnce(makeStats(false))
    await wrapper.setProps({ account: { id: 2, name: 'replacement' } as Account })
    await flushPromises()
    expect(firstSignal.aborted).toBe(true)
    resolve(makeStats(true)); await flushPromises()
    expect(wrapper.find('[data-testid="total-upstream-errors"]').exists()).toBe(false)
    wrapper.unmount()
  })
  beforeEach(() => {
    getStats.mockReset()
  })

  it('adds an upstream error trend line and summary rows when reported', async () => {
    getStats.mockResolvedValue(makeStats(true))
    const wrapper = await mountModal()

    const chartData = JSON.parse(wrapper.get('.chart-data').text()) as {
      datasets: Array<{ label: string; data: number[]; yAxisID: string }>
    }
    const errorDataset = chartData.datasets.find((d) => d.label === 'admin.accounts.stats.upstreamErrors')
    expect(errorDataset).toBeDefined()
    expect(errorDataset!.data).toEqual([0, 4, 2])
    expect(errorDataset!.yAxisID).toBe('y1')

    expect(wrapper.get('[data-testid="today-upstream-errors"]').text()).toContain('2')
    expect(wrapper.get('[data-testid="total-upstream-errors"]').text()).toContain('6')
  })

  it('hides upstream errors when the backend omits them', async () => {
    getStats.mockResolvedValue(makeStats(false))
    const wrapper = await mountModal()

    const chartData = JSON.parse(wrapper.get('.chart-data').text()) as {
      datasets: Array<{ label: string }>
    }
    expect(chartData.datasets.map((d) => d.label)).not.toContain('admin.accounts.stats.upstreamErrors')
    expect(wrapper.find('[data-testid="today-upstream-errors"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="total-upstream-errors"]').exists()).toBe(false)
  })
})
