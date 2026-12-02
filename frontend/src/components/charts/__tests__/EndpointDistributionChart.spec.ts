import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import EndpointDistributionChart from '../EndpointDistributionChart.vue'
import { setCreditDisplayAudience, setCreditDisplaySettings } from '@/utils/creditDisplay'
afterEach(() => { setCreditDisplaySettings(); setCreditDisplayAudience('user') })

const { getUserBreakdown } = vi.hoisted(() => ({ getUserBreakdown: vi.fn().mockResolvedValue({ users: [] }) }))
vi.mock('@/api/admin/dashboard', () => ({ getUserBreakdown }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-chartjs', () => ({ Doughnut: { props: ['data'], template: '<div data-testid="chart-data">{{ JSON.stringify(data) }}</div>' } }))

const endpointStats = [{ endpoint: 'responses', requests: 3, total_tokens: 1000, cost: 9, actual_cost: 4, account_cost: 2 }]

describe('EndpointDistributionChart cost attribution', () => {
  it('uses diamonds for Standard and customer charges while preserving account costs in dollars', () => {
    setCreditDisplaySettings({ mode: 'diamond' })
    const wrapper = mount(EndpointDistributionChart, { props: { endpointStats, metric: 'actual_cost' } })
    const cells = wrapper.findAll('tbody tr')[0].findAll('td')
    expect(cells[3].text()).toBe('💎4.00')
    expect(cells[4].text()).toBe('$2.00')
    expect(cells[5].text()).toBe('💎9.00')
    wrapper.unmount()
  })
  it('shows actual deduction and account cost separately and charts the actual deduction', () => {
    const wrapper = mount(EndpointDistributionChart, { props: { endpointStats, metric: 'actual_cost' } })
    expect(wrapper.findAll('thead th')).toHaveLength(6)
    const cells = wrapper.findAll('tbody tr')[0].findAll('td')
    expect(cells[3].text()).toBe('$4.00')
    expect(cells[4].text()).toBe('$2.00')
    expect(cells[5].text()).toBe('$9.00')
    expect(JSON.parse(wrapper.get('[data-testid="chart-data"]').text()).datasets[0].data).toEqual([4])
    wrapper.unmount()
  })

  it('keeps account cost out of the user view', () => {
    const wrapper = mount(EndpointDistributionChart, { props: { endpointStats, showAccountCost: false, enableBreakdown: false } })
    expect(wrapper.findAll('thead th')).toHaveLength(5)
    expect(wrapper.text()).not.toContain('admin.dashboard.accountCost')
    expect(wrapper.findAll('tbody tr')[0].findAll('td')[3].text()).toBe('$4.00')
    expect(wrapper.text()).not.toContain('$2.00')
    wrapper.unmount()
  })

  it.each([true, false])('propagates account cost visibility %s to breakdown and preserves account filters', async (showAccountCost) => {
    const wrapper = mount(EndpointDistributionChart, { props: { endpointStats, showAccountCost, filters: { account_id: 7 } }, global: { stubs: {
      UserBreakdownSubTable: { props: ['showAccountCost'], template: '<div data-testid="breakdown">{{ showAccountCost }}</div>' }
    } } })
    await wrapper.findAll('tbody tr')[0].trigger('click')
    await flushPromises()
    expect(getUserBreakdown).toHaveBeenLastCalledWith(expect.objectContaining({ account_id: 7, endpoint: 'responses', endpoint_type: 'inbound' }))
    expect(wrapper.get('[data-testid="breakdown"]').text()).toBe(String(showAccountCost))
    expect(wrapper.findAll('tbody tr')[1].get('td').attributes('colspan')).toBe(showAccountCost ? '6' : '5')
    wrapper.unmount()
  })
})
