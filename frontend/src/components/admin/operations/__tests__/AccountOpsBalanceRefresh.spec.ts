import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import Refresh from '../AccountOpsBalanceRefresh.vue'
import { refreshAccountOpsBalance, type AccountOpsThresholdAccount } from '@/api/admin/accountOps'

vi.mock('@/api/admin/accountOps', () => ({ refreshAccountOpsBalance: vi.fn() }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, values?: Record<string, unknown>) => `${key}${values ? JSON.stringify(values) : ''}` }) }))
vi.mock('@/utils/apiError', () => ({ extractApiErrorMessage: (_error: unknown, fallback: string) => fallback }))

const account: AccountOpsThresholdAccount = { account_id: 7, account_name: 'CN fixture', platform: 'deepseek', type: 'apikey',
  balance: null, unit: 'CNY', balance_status: 'stale', received_at: null, last_known_balance: 0, probe_enabled: false, usage_windows: [] }
const deferred = <T>() => { let resolve!: (value: T) => void; const promise = new Promise<T>(yes => { resolve = yes }); return { promise, resolve } }
beforeEach(() => vi.resetAllMocks())

describe('explicit saved CN balance refresh', () => {
  it.each(['deepseek', 'kimi'])('waits for an explicit %s action and reloads the saved snapshot after success', async platform => {
    vi.mocked(refreshAccountOpsBalance).mockResolvedValueOnce({ account_id: 7, balance_status: 'ok' })
    const wrapper = mount(Refresh, { props: { account: { ...account, platform } } })
    expect(refreshAccountOpsBalance).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('accountOps.collectionDisabled')
    expect(wrapper.text()).toContain('accountOps.lastKnownBalance')
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(refreshAccountOpsBalance).toHaveBeenCalledTimes(1)
    expect(refreshAccountOpsBalance).toHaveBeenCalledWith(7)
    expect(wrapper.emitted('updated')).toEqual([[]])
    expect(wrapper.text()).toContain('accountOps.lastKnownBalance')
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
    await wrapper.setProps({ account: { ...account, platform, balance: 0, balance_status: 'ok' } })
    expect(wrapper.find('[data-testid="cn-balance-history"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="cn-balance-current"]').text()).toContain('0.00 CNY')
    wrapper.unmount()
  })

  it.each(['failed', 'unsupported', 'stale', 'unknown'] as const)('does not promote an HTTP-200 %s business result to a balance', async balance_status => {
    vi.mocked(refreshAccountOpsBalance).mockResolvedValueOnce({ account_id: 7, balance_status })
    const wrapper = mount(Refresh, { props: { account } })
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain(balance_status === 'unsupported' ? 'accountOps.balanceUnsupportedHint' : 'accountOps.balanceRefreshFailed')
    expect(wrapper.emitted('updated')).toEqual([[]])
    expect(wrapper.get('[data-testid="cn-balance-history"]').text()).toContain('"balance":"0.00"')
    wrapper.unmount()
  })

  it('blocks duplicate clicks and ignores a result for a different saved account', async () => {
    const old = deferred<{ account_id: number; balance_status: 'ok' }>()
    vi.mocked(refreshAccountOpsBalance).mockReturnValueOnce(old.promise)
    const wrapper = mount(Refresh, { props: { account } })
    await wrapper.get('button').trigger('click'); await wrapper.get('button').trigger('click')
    expect(refreshAccountOpsBalance).toHaveBeenCalledTimes(1)
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
    old.resolve({ account_id: 8, balance_status: 'ok' }); await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('accountOps.balanceRefreshFailed')
    expect(wrapper.emitted('updated')).toHaveLength(1)
    wrapper.unmount()
  })

  it('preserves historical USD values on transport failure and requests a saved reload', async () => {
    vi.mocked(refreshAccountOpsBalance).mockRejectedValueOnce(new Error('fixture unavailable'))
    const wrapper = mount(Refresh, { props: { account: { ...account, unit: 'USD', last_known_balance: 3.5 } } })
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid="cn-balance-history"]').text()).toContain('"unit":"USD"')
    expect(wrapper.emitted('updated')).toEqual([[]])
    expect(wrapper.get('[role="status"]').text()).toContain('accountOps.balanceRefreshFailed')
    wrapper.unmount()
  })

  it.each(['identity', 'unmount'])('discards a late response after %s changes', async change => {
    const old = deferred<{ account_id: number; balance_status: 'ok' }>()
    vi.mocked(refreshAccountOpsBalance).mockReturnValueOnce(old.promise)
    const wrapper = mount(Refresh, { props: { account } })
    await wrapper.get('button').trigger('click')
    if (change === 'identity') await wrapper.setProps({ account: { ...account, account_id: 8 } })
    else wrapper.unmount()
    old.resolve({ account_id: 7, balance_status: 'ok' }); await flushPromises()
    expect(wrapper.emitted('updated')).toBeUndefined()
    if (change === 'identity') wrapper.unmount()
  })

  it('hides unsupported platform/type actions and obeys parent loading or save locks', async () => {
    const wrapper = mount(Refresh, { props: { account: { ...account, platform: 'openai' } } })
    expect(wrapper.find('button').exists()).toBe(false)
    await wrapper.setProps({ account: { ...account, type: 'oauth' } })
    expect(wrapper.find('button').exists()).toBe(false)
    await wrapper.setProps({ account, disabled: true })
    await wrapper.get('button').trigger('click')
    expect(refreshAccountOpsBalance).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
