import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia } from 'pinia'
import { reactive } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import AccountOpsView from '../AccountOpsView.vue'
import * as api from '@/api/admin/accountOps'
const state = vi.hoisted(() => ({ auth: null as any }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => state.auth }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/admin/operations/SmartOpsNav.vue', () => ({ default: { template: '<nav />' } }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/accountOps', () => ({
  getAccountOpsSettings: vi.fn(), getAccountOpsEvents: vi.fn(),
  getAccountOpsThresholdAccounts: vi.fn(), getAccountOpsThresholdGroups: vi.fn(),
  saveAccountOpsNotificationSettings: vi.fn(), saveAccountOpsGroups: vi.fn(),
  saveAccountOpsRuleGroups: vi.fn(), saveAccountOpsRulesBatch: vi.fn(),
  deleteAccountOpsWebhook: vi.fn(), saveAccountOpsWebhook: vi.fn(), testAccountOpsWebhook: vi.fn(),
  refreshAccountOpsBalance: vi.fn(),
}))
const config = { enabled: true, recipient: 'ops@example.com', balance_low: true, weekly_quota: true, cooldown_minutes: 60, webhooks: [], groups: [], balance_thresholds: [], quota_thresholds: [] }
const settings = () => ({ config: { ...config }, smtp_configured: true, dropped_signals: 0, storage_failures: 0, encryption_key_configured: true })
const deferred = <T>() => { let resolve!: (value: T) => void; const promise = new Promise<T>(yes => { resolve = yes }); return { promise, resolve } }
const create = () => mount(AccountOpsView, { global: { plugins: [createPinia()], stubs: { teleport: true } } })
beforeEach(() => {
  vi.resetAllMocks()
  state.auth = reactive({ user: { id: 1, role: 'admin' } })
  vi.mocked(api.getAccountOpsSettings).mockResolvedValue(settings())
  vi.mocked(api.getAccountOpsEvents).mockResolvedValue({ items: [], has_more: false })
  vi.mocked(api.getAccountOpsThresholdAccounts).mockResolvedValue([])
  vi.mocked(api.getAccountOpsThresholdGroups).mockResolvedValue([])
  vi.mocked(api.saveAccountOpsNotificationSettings).mockImplementation(async c => ({ ...config, ...c }))
})
describe('account alert settings lifecycle', () => {
  it('reloads only persisted threshold snapshots after an explicit CN refresh', async () => {
    const account = { account_id: 7, account_name: 'CN', platform: 'deepseek', type: 'apikey' as const, balance: null,
      unit: 'CNY', balance_status: 'stale' as const, received_at: null, usage_windows: [] }
    vi.mocked(api.getAccountOpsThresholdAccounts).mockResolvedValueOnce([account])
    vi.mocked(api.getAccountOpsThresholdGroups).mockResolvedValue([{ id: 'cn', name: 'CN', mode: 'manual', provider: 'cn', site: '', default_name: 'CN', account_ids: [7] }])
    const wrapper = create(); await flushPromises()
    expect(api.refreshAccountOpsBalance).not.toHaveBeenCalled()
    vi.mocked(api.refreshAccountOpsBalance).mockResolvedValueOnce({ account_id: 7, balance_status: 'ok' })
    vi.mocked(api.getAccountOpsThresholdAccounts).mockResolvedValueOnce([{ ...account, balance: 0, balance_status: 'ok' }])
    await wrapper.get('[data-testid="cn-balance-refresh-7"]').trigger('click'); await flushPromises()
    expect(api.refreshAccountOpsBalance).toHaveBeenCalledTimes(1)
    expect(api.refreshAccountOpsBalance).toHaveBeenCalledWith(7)
    expect(api.getAccountOpsThresholdAccounts).toHaveBeenCalledTimes(2)
    expect(api.saveAccountOpsNotificationSettings).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('accountOps.balanceRefreshFailed')
    wrapper.unmount()
  })
  it('retains the saved CN snapshot and reports a failed reload after collection', async () => {
    const account = { account_id: 7, account_name: 'CN', platform: 'deepseek', type: 'apikey' as const, balance: 0,
      unit: 'CNY', balance_status: 'ok' as const, received_at: null, usage_windows: [] }
    vi.mocked(api.getAccountOpsThresholdAccounts).mockResolvedValueOnce([account])
    vi.mocked(api.getAccountOpsThresholdGroups).mockResolvedValue([{ id: 'cn', name: 'CN', mode: 'manual', provider: 'cn', site: '', default_name: 'CN', account_ids: [7] }])
    const wrapper = create(); await flushPromises()
    vi.mocked(api.refreshAccountOpsBalance).mockResolvedValueOnce({ account_id: 7, balance_status: 'failed' })
    vi.mocked(api.getAccountOpsThresholdAccounts).mockRejectedValueOnce(new Error('saved reload unavailable'))
    await wrapper.get('[data-testid="cn-balance-refresh-7"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid="cn-balance-current"]').text()).toContain('0.00 CNY')
    expect(wrapper.text()).toContain('accountOps.balanceRefreshFailed')
    expect(api.getAccountOpsThresholdAccounts).toHaveBeenCalledTimes(2)
    expect(api.saveAccountOpsNotificationSettings).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('saves the recipient without changing the master switch or categories', async () => {
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="edit-email-channel"]').trigger('click')
    await wrapper.get('#account-ops-email').setValue('new@example.com')
    await wrapper.get('#account-ops-email-form').trigger('submit'); await flushPromises()
    expect(api.saveAccountOpsNotificationSettings).toHaveBeenCalledWith({ recipient: 'new@example.com', email_name: '' })
    expect(wrapper.text()).toContain('new@example.com')
    wrapper.unmount()
  })
  it('retains an unsaved email draft while a background refresh completes', async () => {
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="edit-email-channel"]').trigger('click')
    await wrapper.get('#account-ops-email').setValue('draft@example.com')
    await (wrapper.vm as any).load()
    expect((wrapper.get('#account-ops-email').element as HTMLInputElement).value).toBe('draft@example.com')
    wrapper.unmount()
  })
  it('ignores a stale settings response after a scoped save', async () => {
    const wrapper = create(); await flushPromises()
    const old = deferred<any>(); vi.mocked(api.getAccountOpsSettings).mockReturnValueOnce(old.promise)
    const refresh = (wrapper.vm as any).load()
    await wrapper.get('[data-testid="edit-email-channel"]').trigger('click')
    await wrapper.get('#account-ops-email').setValue('new@example.com')
    await wrapper.get('#account-ops-email-form').trigger('submit'); await flushPromises()
    old.resolve(settings()); await refresh
    expect(wrapper.text()).toContain('new@example.com')
    wrapper.unmount()
  })
  it('does not restore a previous user snapshot after logout', async () => {
    const old = deferred<any>(); vi.mocked(api.getAccountOpsSettings).mockReturnValueOnce(old.promise)
    const wrapper = create(); state.auth.user = null
    old.resolve({ ...settings(), config: { ...config, recipient: 'private@example.com' } }); await flushPromises()
    expect(wrapper.find('#account-ops-email').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('private@example.com')
    wrapper.unmount()
  })
})
