import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountTodayStatsCell from '../AccountTodayStatsCell.vue'
import type { WindowStats } from '@/types'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/utils/format', () => ({ formatNumber: (value: number) => String(value), formatCurrency: (value: number) => '$' + value }))
const stats = { requests: 7, tokens: 1200, cost: 2.5, user_cost: 3.5 } as WindowStats

describe('account today and lifetime statistics', () => {
  it.each(['ready', 'stale'] as const)('keeps confirmed lifetime zero and time for %s', status => {
    const wrapper = mount(AccountTodayStatsCell, { props: { stats: { ...stats, lifetime_tokens: 0, lifetime_cost: 0, lifetime_status: status, lifetime_updated_at: '2026-11-30T00:00:00Z' } } })
    expect(wrapper.text()).toContain('admin.accounts.stats.lifetimeTokens:0')
    expect(wrapper.text()).toContain('admin.accounts.stats.lifetimeCost:$0')
    if (status === 'stale') expect(wrapper.get('p[title]').attributes('title')).toBe('2026-11-30T00:00:00Z')
    wrapper.unmount()
  })
  it('retains the last values and exposes a retry on read failure', async () => {
    const wrapper = mount(AccountTodayStatsCell, { props: { stats, error: 'read failed' } })
    expect(wrapper.text()).toContain('admin.accounts.stats.todayTokens:1.2K')
    expect(wrapper.get('[role="alert"]').text()).toContain('admin.accounts.statsRead.stale')
    await wrapper.get('[role="alert"] button').trigger('click')
    expect(wrapper.emitted('retry')).toHaveLength(1)
    wrapper.unmount()
  })
  it.each([12, 0, null, undefined])('shows optional upstream error count %s without losing totals', upstream_errors => {
    const wrapper = mount(AccountTodayStatsCell, { props: { stats: { ...stats, upstream_errors } } })
    const row = wrapper.find('[data-testid="today-upstream-errors"]')
    expect(row.exists()).toBe(upstream_errors != null)
    if (upstream_errors != null) {
      expect(row.text()).toContain(String(upstream_errors))
      expect(row.find('.text-red-600').exists()).toBe(upstream_errors > 0)
    }
    expect(wrapper.text()).toContain('usage.userBilled:$3.5')
    wrapper.unmount()
  })
  it('keeps daily requests and user billing alongside the lifetime totals', () => {
    const wrapper = mount(AccountTodayStatsCell, { props: { stats: { ...stats, lifetime_tokens: 1_000_000, lifetime_cost: 50 } } })
    const text = wrapper.text()
    expect(text).toContain('admin.accounts.stats.requests:7')
    expect(text).toContain('admin.accounts.stats.todayTokens:1.2K')
    expect(text).toContain('admin.accounts.stats.lifetimeTokens:1.00M')
    expect(text).toContain('admin.accounts.stats.todayCost:$2.5')
    expect(text).toContain('admin.accounts.stats.lifetimeCost:$50')
    expect(text).toContain('usage.userBilled:$3.5')
  })
  it('does not present missing lifetime totals from an older response as zero', () => {
    const wrapper = mount(AccountTodayStatsCell, { props: { stats } })
    expect(wrapper.text()).toContain('admin.accounts.stats.lifetimeTokens:—')
    expect(wrapper.text()).toContain('admin.accounts.stats.lifetimeCost:—')
  })
})
