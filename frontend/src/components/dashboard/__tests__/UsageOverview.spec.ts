import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import type { TrendDataPoint } from '@/types'
import UsageOverview from '../UsageOverview.vue'

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key:string) => key })
}))
vi.mock('vue-chartjs', () => ({
  Bar: { name: 'Bar', props: ['data'], template: '<div />' },
  Line: { name: 'Line', template: '<div />' }
}))
vi.mock('@/components/common/DateRangePicker.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/components/icons/Icon.vue', () => ({ default: { template: '<span />' } }))
it('uses the selected interval for sparse daily and rolling hourly data', async () => {
  const data = [
    { date: '2026-12-01', requests: 5, total_tokens: 35, actual_cost: 5 },
    { date: '2026-12-06', requests: 9, total_tokens: 35, actual_cost: 10 }
  ] as TrendDataPoint[]
  const view = mount(UsageOverview, {
    props: { data, loading: false, start: '2026-12-01', end: '2026-12-07', granularity: 'day' }
  })
  expect(view.findAll('.summary b').map((v) => v.text())).toEqual(['70', '10', '35'])
  await view.get('.choices button').trigger('click')
  expect(view.findAll('.summary b').map((v) => v.text())).toEqual(['14', '2', '9'])
  await view.setProps({
    admin: true,
    start: '2026-12-04T09:12:00Z',
    end: '2026-12-05T09:12:00Z',
    granularity: 'hour',
    data: [{ ...data[0], date: '2026-12-04 12:00', requests: 48 }]
  })
  expect(view.findAll('.summary b').map((v) => v.text())).toEqual(['48', '2', '48'])
  await view.setProps({ error: true })
  expect(view.find('.summary').exists()).toBe(false)
  expect(view.get('[role="alert"]').text()).toBe('dashboardUI.failed')
  view.unmount()
})
