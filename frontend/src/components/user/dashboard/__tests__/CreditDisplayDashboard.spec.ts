import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import type { UserDashboardStats as UserStats } from '@/api/usage'
import type { ModelStat, UsageLog } from '@/types'
import zh from '@/i18n/locales/zh/dashboard'
import en from '@/i18n/locales/en/dashboard'
import zhCommon from '@/i18n/locales/zh/common'
import enCommon from '@/i18n/locales/en/common'
import { creditDisplayMessages, setCreditDisplayAudience, setCreditDisplayLocale, setCreditDisplaySettings } from '@/utils/creditDisplay'
import UserDashboardStats from '../UserDashboardStats.vue'
import UserDashboardCharts from '../UserDashboardCharts.vue'
import UserDashboardRecentUsage from '../UserDashboardRecentUsage.vue'

vi.mock('vue-chartjs', () => ({
  Doughnut: { name: 'Doughnut', props: ['data', 'options'], template: '<div />' },
  Line: { name: 'Line', props: ['data', 'options'], template: '<div />' },
}))

afterEach(() => { setCreditDisplaySettings(); setCreditDisplayAudience('user'); setCreditDisplayLocale('en') })

const globalOptions = () => {
  setCreditDisplayLocale('zh')
  return {
  plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh: { ...zhCommon, ...zh, creditDisplay: creditDisplayMessages }, en: { ...enCommon, ...en, creditDisplay: creditDisplayMessages } } })],
  stubs: { Icon: true, DateRangePicker: true, Select: true, Doughnut: true, TokenUsageTrend: true, RouterLink: true },
  }
}

describe('user dashboard credit and standard price displays', () => {
  it('updates balances, actual spending, standard prices and quotas together after switching units', async () => {
    setCreditDisplayAudience('user')
    setCreditDisplaySettings({ mode: 'diamond' })
    const stats = {
      today_actual_cost: 2.5, total_actual_cost: 5, today_cost: 10, total_cost: 20,
      by_platform: [{ platform: 'openai', today_actual_cost: 2.5, total_actual_cost: 5, total_requests: 1, total_tokens: 100 }],
    } as UserStats
    const wrapper = mount(UserDashboardStats, {
      props: { stats, balance: 100, isSimple: false,
        platformQuotas: [{ platform: 'openai', daily_usage_usd: 2.5, daily_limit_usd: 10,
          weekly_limit_usd: null, monthly_limit_usd: null, weekly_usage_usd: 0, monthly_usage_usd: 0 }] },
      global: globalOptions(),
    })
    expect(wrapper.text()).toContain('💎100.00')
    expect(wrapper.findAll('p').some(item => item.text() === '💎')).toBe(true)
    expect(wrapper.text()).toContain('💎2.5000')
    expect(wrapper.text()).toContain('💎2.50 / 💎10.00')
    expect(wrapper.text()).toContain('标准价（钻石） 💎10.0000')
    expect(wrapper.text()).toContain('标准价（钻石） 💎20.0000')
    setCreditDisplaySettings({ mode: 'custom', name: '星光', symbol: '★', position: 'suffix' })
    await nextTick()
    expect(wrapper.text()).toContain('100.00 ★')
    expect(wrapper.findAll('p').some(item => item.text() === '星光')).toBe(true)
    expect(wrapper.text()).toContain('2.5000 ★')
    expect(wrapper.text()).toContain('2.50 ★ / 10.00 ★')
    expect(wrapper.text()).toContain('标准价（星光） 10.0000 ★')
    expect(wrapper.text()).not.toContain('💎')
    wrapper.unmount()
  })

  it('updates recent usage actual and standard prices using the same credit preset', async () => {
    setCreditDisplayAudience('user')
    setCreditDisplaySettings({ mode: 'diamond' })
    const wrapper = mount(UserDashboardRecentUsage, {
      props: { loading: false, data: [{ id: 1, created_at: '2026-12-01T00:00:00Z', model: 'demo',
        actual_cost: 0.25, total_cost: 2, input_tokens: 100, output_tokens: 10 } as UsageLog] },
      global: globalOptions(),
    })
    expect(wrapper.text()).toContain('💎0.2500')
    expect(wrapper.text()).toContain('标准价（钻石） 💎2.0000')
    setCreditDisplaySettings({ mode: 'custom', name: '星光', symbol: '★', position: 'suffix' })
    await nextTick()
    expect(wrapper.text()).toContain('0.2500 ★')
    expect(wrapper.text()).toContain('标准价（星光） 2.0000 ★')
    wrapper.unmount()
  })

  it('uses the same chosen unit for actual and standard model distribution columns', async () => {
    setCreditDisplayAudience('user')
    setCreditDisplaySettings({ mode: 'diamond' })
    const wrapper = mount(UserDashboardCharts, {
      props: { loading: false, startDate: '2026-12-01', endDate: '2026-12-01', granularity: 'day', trend: [],
        models: [{ model: 'demo', requests: 1, total_tokens: 100, actual_cost: 0.25, cost: 2 } as ModelStat] },
      global: globalOptions(),
    })
    expect(wrapper.findAll('th').map(cell => cell.text())).toContain('标准价（钻石）')
    expect(wrapper.text()).toContain('💎0.2500')
    expect(wrapper.text()).toContain('💎2.0000')
    setCreditDisplaySettings({ mode: 'custom', name: 'Stars', symbol: '★', position: 'suffix' })
    await nextTick()
    expect(wrapper.text()).toContain('0.2500 ★')
    expect(wrapper.text()).toContain('2.0000 ★')
    wrapper.unmount()
  })
})
