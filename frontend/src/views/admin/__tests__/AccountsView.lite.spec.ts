import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'

import AccountsView from '../AccountsView.vue'
import UpstreamBillingRateCell from '@/components/account/UpstreamBillingRateCell.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
import CodexTicketAlerts from '@/components/account/CodexTicketAlerts.vue'
import AccountUsageCell from '@/components/account/AccountUsageCell.vue'
import ImportDataModal from '@/components/admin/account/ImportDataModal.vue'
import { BulkEditAccountModal } from '@/components/account'

const {
  listAccounts,
  listWithEtag,
  getById,
  getBatchTodayStats,
  getBatchUsage,
  getUpstreamBillingProbeSettings,
  getUpstreamBillingRatesWithEtag,
  probeUpstreamBilling,
  getAllProxies,
  listProxyGroups,
  getAllGroups,
  refreshCredentials,
  setCodexTicketEnabled,
  bulkUpdate,
  previewUpstreamGroup,
  updateAccount,
  showError,
  showWarning
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  listWithEtag: vi.fn(),
  getById: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getBatchUsage: vi.fn(),
  getUpstreamBillingProbeSettings: vi.fn(),
  getUpstreamBillingRatesWithEtag: vi.fn(),
  probeUpstreamBilling: vi.fn(),
  getAllProxies: vi.fn(),
  listProxyGroups: vi.fn(),
  getAllGroups: vi.fn(),
  refreshCredentials: vi.fn(),
  setCodexTicketEnabled: vi.fn(),
  bulkUpdate: vi.fn(),
  previewUpstreamGroup: vi.fn(),
  updateAccount: vi.fn(),
  showError: vi.fn(),
  showWarning: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      getById,
      listWithEtag,
      getBatchTodayStats,
      getBatchUsage,
      getUpstreamBillingProbeSettings,
      getUpstreamBillingRatesWithEtag,
      probeUpstreamBilling,
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn(),
      refreshCredentials,
      setCodexTicketEnabled,
      bulkUpdate,
      previewUpstreamGroup,
      update: updateAccount
    },
    proxies: { getAll: getAllProxies, listGroups: listProxyGroups },
    groups: { getAll: getAllGroups }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showWarning, showSuccess: vi.fn(), showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const DataTableStub = defineComponent({
  props: { data: { type: Array, default: () => [] }, loading: Boolean },
  template: `
    <div>
      <template v-if="!loading"><div v-for="row in data" :key="row.id" :data-account-name="row.name">
        <slot name="cell-select" :row="row" />
        <slot name="cell-name" :row="row" :value="row.name" />
        <slot name="cell-groups" :row="row" />
        <slot name="cell-proxy" :row="row" />
        <slot name="cell-codex_ticket" :row="row" />
        <slot name="cell-usage" :row="row" />
        <slot name="cell-capacity" :row="row" />
        <slot name="cell-upstream_billing_rate" :row="row" />
        <slot name="cell-actions" :row="row" />
      </div></template>
    </div>
  `
})

const AccountGroupsCellStub = defineComponent({
  props: { groups: { type: Array, default: () => [] } },
  template: '<span data-test="account-groups">{{ groups.map(group => group.name).join(",") }}</span>'
})

const EditAccountModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null }, proxies: Array },
  template: '<div data-test="edit-account">{{ show ? account?.name : "" }}</div>'
})

const AccountTestModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="test-account">{{ show ? account?.name : "" }}</div>'
})

const AccountStatsModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="stats-account">{{ show ? account?.name : "" }}</div>'
})

const AccountTableActionsStub = defineComponent({
  emits: ['refresh', 'create'],
  template: '<div><button data-test="manual-refresh" @click="$emit(\'refresh\')">Refresh</button><button data-test="open-create" @click="$emit(\'create\')">Create</button><slot name="after" /></div>'
})

function mountView(stubActionMenu = true, realUsageCell = false) {
  return mount(AccountsView, {
    attachTo: document.body,
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
        DataTable: DataTableStub,
        AccountTableActions: AccountTableActionsStub,
        AccountTableFilters: true,
        AccountBulkActionsBar: true,
        Pagination: true,
        ConfirmDialog: true,
        AccountActionMenu: stubActionMenu,
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: AccountTestModalStub,
        AccountStatsModal: AccountStatsModalStub,
        ScheduledTestsPanel: true,
        SyncFromCrsModal: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true,
        CreateAccountModal: true,
        EditAccountModal: EditAccountModalStub,
        BulkEditAccountModal: true,
        PlatformTypeBadge: true,
        AccountCapacityCell: false,
        AccountStatusIndicator: true,
        AccountTodayStatsCell: true,
        AccountGroupsCell: AccountGroupsCellStub,
        AccountUsageCell: !realUsageCell,
        UpstreamBillingRateCell: true,
        HelpTooltip: true,
        Icon: true,
        Teleport: stubActionMenu
      }
    }
  })
}

const listRow = {
  id: 42,
  name: 'compact row',
  platform: 'openai',
  type: 'oauth',
  status: 'active',
  schedulable: true,
  concurrency: 2,
  priority: 1,
  group_ids: [7],
  extra: {},
  credentials: {}
}

const fullAccount = {
  ...listRow,
  groups: [{ id: 7, name: 'codex', platform: 'openai' }],
  account_groups: [{ account_id: 42, group_id: 7 }],
  credentials: { api_key: 'redacted' },
  extra: { detail_only: true }
}

const ticketProxy = {
  id: 7,
  name: 'Ticket Tokyo',
  protocol: 'http',
  host: 'ticket.example',
  port: 8080,
  status: 'active',
  account_count: 3
}

function useFixedTicketProxyAccount() {
  listAccounts.mockResolvedValue({
    items: [{ ...listRow, extra: { codex_ticket_proxy_mode: 'fixed', codex_ticket_proxy_id: ticketProxy.id } }],
    total: 1,
    page: 1,
    page_size: 20,
    pages: 1
  })
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: Error) => void
  const promise = new Promise<T>((complete, fail) => { resolve = complete; reject = fail })
  return { promise, resolve, reject }
}

describe('admin AccountsView lite account list', () => {
  it('hides retired mode switches even for accounts carrying legacy settings', async () => {
    listAccounts.mockResolvedValue({ items: [{ ...listRow, extra: { openai_cps_enabled: true } }], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.find('[data-testid="account-cps-mode"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="account-cps-ticket"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it('keeps the last usage on failures or missing rows and distinguishes a confirmed zero', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    listAccounts.mockResolvedValue({ items: [{ ...listRow, type: 'apikey' }], total: 1, page: 1, page_size: 20, pages: 1 })
    const stats = { requests: 7, tokens: 1200, cost: 2, standard_cost: 2, user_cost: 1, updated_at: '2026-11-30T00:00:00Z' }
    getBatchTodayStats.mockResolvedValueOnce({ stats: { '42': stats } }).mockRejectedValueOnce(new Error('fixture timeout')).mockResolvedValueOnce({ stats: {} })
    const wrapper = mountView(true, true); await flushPromises()
    const cell = () => wrapper.findComponent(AccountUsageCell)
    expect(cell().text()).toContain('1.2K')
    cell().vm.$emit('retry-stats'); await flushPromises()
    expect(cell().text()).toContain('1.2K')
    expect(cell().text()).toContain('admin.accounts.statsRead.stale')
    cell().vm.$emit('retry-stats'); await flushPromises()
    expect(cell().text()).toContain('1.2K')
    expect(cell().text()).toContain('admin.accounts.statsRead.missing')
    getBatchTodayStats.mockResolvedValue({ stats: { '42': { ...stats, requests: 0, tokens: 0, cost: 0, user_cost: 0 } } })
    cell().vm.$emit('retry-stats'); await flushPromises()
    expect(cell().text()).not.toContain('1.2K')
    expect(cell().find('[role="alert"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('refreshes saved statistics and declarations independently with automatic list refresh off', async () => {
    vi.useFakeTimers()
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    const wrapper = mountView(); await flushPromises()
    const before = getBatchTodayStats.mock.calls.length
    await vi.advanceTimersByTimeAsync(30_000); await flushPromises()
    expect(getBatchTodayStats.mock.calls.length).toBeGreaterThan(before)
    expect(getUpstreamBillingRatesWithEtag).toHaveBeenCalled()
    expect(listWithEtag).not.toHaveBeenCalled()
    hidden.mockReturnValue(true)
    const paused = getBatchTodayStats.mock.calls.length
    await vi.advanceTimersByTimeAsync(30_000); await flushPromises()
    expect(getBatchTodayStats).toHaveBeenCalledTimes(paused)
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange')); await flushPromises()
    expect(getBatchTodayStats.mock.calls.length).toBeGreaterThan(paused)
    wrapper.unmount()
  })

  it('cancels a previous statistics read when the visible account membership changes', async () => {
    const first = deferred<{ stats: Record<string, unknown> }>()
    getBatchTodayStats.mockReturnValueOnce(first.promise).mockResolvedValue({ stats: {} })
    const wrapper = mountView(); await flushPromises()
    const signal = getBatchTodayStats.mock.calls[0][1].signal as AbortSignal
    listAccounts.mockResolvedValue({ items: [{ ...listRow, id: 43 }], total: 1, page: 1, page_size: 20, pages: 1 })
    await wrapper.get('[data-test="manual-refresh"]').trigger('click'); await flushPromises()
    expect(signal.aborted).toBe(true)
    first.resolve({ stats: { '42': { requests: 999 } } }); await flushPromises()
    expect(wrapper.findComponent(AccountUsageCell).props('todayStats')).toBeNull()
    wrapper.unmount()
  })
  it('does not let a late proxy failure overwrite a newer successful catalog state', async () => {
    useFixedTicketProxyAccount()
    const older = deferred<typeof ticketProxy[]>()
    getAllProxies.mockReturnValueOnce(older.promise).mockResolvedValueOnce([])
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountView(); await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid="account-ticket-proxy"]').text()).toContain('admin.accounts.codexTicketProxy.listUnavailable')
    older.reject(new Error('late error')); await flushPromises()
    expect(wrapper.get('[data-testid="account-ticket-proxy"]').text()).toContain('admin.accounts.codexTicketProxy.listUnavailable')
    expect(wrapper.get('[data-testid="account-ticket-proxy"]').text()).not.toContain('admin.proxies.failedToLoad')
    wrapper.unmount()
  })
  it('refreshes proxy counts on opening and partial creation while retaining the last success on failure', async () => {
    const first = [{ ...ticketProxy, account_count: 3 }]
    const next = [{ ...ticketProxy, account_count: 4 }]
    getAllProxies.mockResolvedValueOnce(first).mockResolvedValueOnce(next).mockRejectedValueOnce(new Error('offline'))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountView(); await flushPromises()
    const dialog = () => wrapper.findComponent({ name: 'CreateAccountModal' })
    expect(dialog().props('proxies')).toEqual(first)
    await wrapper.get('[data-test="open-create"]').trigger('click'); await flushPromises()
    expect(dialog().props('proxies')).toEqual(next)
    dialog().vm.$emit('created'); await flushPromises()
    expect(dialog().props('proxies')).toEqual(next)
    expect(getAllProxies).toHaveBeenCalledTimes(3)
    wrapper.unmount()
  })
  it.each([true, false])('applies successful proxy response ordering when a newer request succeeds=%s', async newerSucceeds => {
    const older = deferred<typeof ticketProxy[]>()
    const newer = deferred<typeof ticketProxy[]>()
    getAllProxies.mockReturnValueOnce(older.promise).mockImplementationOnce(() => newerSucceeds ? newer.promise : Promise.reject(new Error('offline')))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountView(); await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click'); await flushPromises()
    if (newerSucceeds) { newer.resolve([{ ...ticketProxy, account_count: 7 }]); await flushPromises() }
    older.resolve([{ ...ticketProxy, account_count: 4 }]); await flushPromises()
    expect(wrapper.findComponent({ name: 'CreateAccountModal' }).props('proxies')[0].account_count).toBe(newerSucceeds ? 7 : 4)
    wrapper.unmount()
  })
  beforeEach(() => {
    localStorage.clear()
    listAccounts.mockReset().mockResolvedValue({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    listWithEtag.mockReset().mockResolvedValue({ notModified: true, etag: 'compact-etag', data: null })
    getById.mockReset().mockResolvedValue(fullAccount)
    getBatchTodayStats.mockReset().mockResolvedValue({ stats: {} })
    getBatchUsage.mockReset().mockResolvedValue({ usage: { '42': { five_hour: { utilization: 21 }, seven_day: { utilization: 31 } } }, errors: {} })
    getUpstreamBillingProbeSettings.mockReset().mockResolvedValue({ enabled: true })
    getAllProxies.mockReset().mockResolvedValue([])
    listProxyGroups.mockReset().mockResolvedValue([{ id: 7, name: 'Tokyo pool', proxy_count: 2, active_proxy_count: 1 }])
    getAllGroups.mockReset().mockResolvedValue([{ id: 7, name: 'codex', platform: 'openai' }])
    getUpstreamBillingRatesWithEtag.mockReset().mockResolvedValue({ notModified: true, data: null })
    probeUpstreamBilling.mockReset()
    refreshCredentials.mockReset()
    setCodexTicketEnabled.mockReset()
    bulkUpdate.mockReset().mockResolvedValue({ success: 1, failed: 0, results: [{ account_id: 42, success: true }] })
    showError.mockReset()
    showWarning.mockReset()
  })





  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it.each([null, undefined, 0])('keeps explicit concurrency %s distinct from an omitted runtime field', async count => {
    listAccounts.mockResolvedValue({ items: [{ ...listRow, current_concurrency: 1 }], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    const usage = wrapper.findComponent(AccountUsageCell)
    usage.vm.$emit('account-updated', { ...listRow, current_concurrency: count })
    await flushPromises()
    const expected = count === undefined ? 1 : count
    expect(usage.props('account').current_concurrency).toBe(expected)
    expect(wrapper.get('[data-testid="account-concurrency"]').text().replace(/\s/g, '')).toBe(`${expected ?? '—'}/2`)
    wrapper.unmount()
  })

  it('refreshes zero to unknown and recovers without an account timestamp change', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const initial = { ...listRow, updated_at: '2026-11-27T00:00:00Z', current_concurrency: 0 }
    const page = { items: [initial], total: 1, page: 1, page_size: 20, pages: 1 }
    listAccounts.mockResolvedValue(page)
    listWithEtag.mockResolvedValueOnce({ notModified: false, etag: 'unknown', data: { ...page, items: [{ ...initial, current_concurrency: null }] } })
    listWithEtag.mockResolvedValueOnce({ notModified: false, etag: 'zero', data: page })
    const wrapper = mountView()
    try {
      await flushPromises()
      const badge = () => wrapper.get('[data-testid="account-concurrency"]').text().replace(/\s/g, '')
      expect(badge()).toBe('0/2')
      await vi.advanceTimersByTimeAsync(6000)
      await flushPromises()
      expect(badge()).toBe('—/2')
      await vi.advanceTimersByTimeAsync(6000)
      await flushPromises()
      expect(badge()).toBe('0/2')
    } finally { wrapper.unmount() }
  })

  it('opens the full editor for one imported account outside the current page', async () => {
    const imported = { ...fullAccount, id: 71, name: 'new account' }
    getById.mockResolvedValue(imported)
    const wrapper = mountView()
    await flushPromises()
    wrapper.getComponent(ImportDataModal).vm.$emit('imported-and-edit', [71])
    await flushPromises()

    expect(getById).toHaveBeenCalledWith(71)
    expect(wrapper.getComponent(EditAccountModalStub).props()).toMatchObject({ show: true, account: imported })
    expect(wrapper.getComponent(BulkEditAccountModal).props('show')).toBe(false)
    expect(listAccounts).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('opens bulk editing for only the imported IDs and their actual platforms', async () => {
    getById.mockImplementation((id: number) => Promise.resolve({
      ...fullAccount, id, platform: id === 71 ? 'openai' : 'anthropic', type: id === 71 ? 'oauth' : 'apikey'
    }))
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-account-name="compact row"] input[type="checkbox"]').setValue(true)
    wrapper.getComponent(ImportDataModal).vm.$emit('imported-and-edit', [71, 72])
    await flushPromises()

    const bulkEditor = wrapper.getComponent(BulkEditAccountModal)
    expect(bulkEditor.props('show')).toBe(true)
    expect(bulkEditor.props('accountIds')).toEqual([71, 72])
    expect(bulkEditor.props('target')).toEqual({
      mode: 'selected', accountIds: [71, 72],
      selectedPlatforms: ['openai', 'anthropic'], selectedTypes: ['oauth', 'apikey'], selectedPlanTypes: [],
      selectedExcelBPSEligible: false, selectedExternalHostingEligible: false, selectedPrismEligible: false, selectedOpenAIRPMEligible: false, selectedUpstreamGroupSyncEligible: false
    })
    expect(wrapper.getComponent(EditAccountModalStub).props('show')).toBe(false)
    wrapper.unmount()
  })

  it('does not open either editor when import reports no account IDs', async () => {
    const wrapper = mountView()
    await flushPromises()
    wrapper.getComponent(ImportDataModal).vm.$emit('imported-and-edit', [])
    await flushPromises()

    expect(getById).not.toHaveBeenCalled()
    expect(wrapper.getComponent(EditAccountModalStub).props('show')).toBe(false)
    expect(wrapper.getComponent(BulkEditAccountModal).props('show')).toBe(false)
    wrapper.unmount()
  })

  it('keeps imported data after a detail read fails and does not open an incomplete editor', async () => {
    getById.mockRejectedValue(new Error('detail unavailable'))
    const wrapper = mountView()
    await flushPromises()
    wrapper.getComponent(ImportDataModal).vm.$emit('imported-and-edit', [71, 72])
    await flushPromises()

    expect(showError).toHaveBeenCalled()
    expect(listAccounts).toHaveBeenCalledTimes(2)
    expect(wrapper.getComponent(EditAccountModalStub).props('show')).toBe(false)
    expect(wrapper.getComponent(BulkEditAccountModal).props('show')).toBe(false)
    wrapper.unmount()
  })

  it.each(['revalidation_required', 'expired'] as const)('refreshes a %s ticket without an account timestamp change', async credential_state => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    localStorage.setItem('codex-ticket-desktop-alerts', 'true')
    const ticket = { model: 'gpt-6-astra', ready: true, blocked: false, remaining_seconds: 60, credential_state: 'available' }
    const initial = { ...listRow, updated_at: '2026-09-22T00:00:00Z', codex_turn_tickets: [ticket] }
    const next = { ...initial, codex_turn_tickets: [{ ...ticket, credential_state, ready: credential_state !== 'expired' }] }
    const page = { items: [initial], total: 1, page: 1, page_size: 20, pages: 1 }
    listAccounts.mockResolvedValue(page)
    listWithEtag.mockResolvedValueOnce({ notModified: false, etag: 'updated-ticket-state', data: { ...page, items: [next] } })
    const wrapper = mountView()
    try {
      await flushPromises()
      expect(showWarning).not.toHaveBeenCalled()
      await vi.advanceTimersByTimeAsync(6000)
      await flushPromises()
      expect(listWithEtag).toHaveBeenCalledOnce()
      expect(wrapper.findComponent(CodexTicketAlerts).props('accounts')[0].codex_turn_tickets?.[0].credential_state).toBe(credential_state)
      expect(showWarning).toHaveBeenCalledTimes(credential_state === 'expired' ? 1 : 0)
    } finally { wrapper.unmount() }
  })

  it('locks the ticket switch while all-model Excel BPS is on and re-enables it after BPS is off', async () => {
    const ticketRow = { ...listRow, codex_ticket_global_enabled: true, codex_ticket_enabled: false }
    listAccounts.mockResolvedValue({
      items: [
        { ...ticketRow, id: 42, name: 'bps all', extra: { openai_excel_bps: true } },
        { ...ticketRow, id: 43, name: 'bps off', extra: {} }
      ],
      total: 2, page: 1, page_size: 20, pages: 1
    })
    setCodexTicketEnabled.mockImplementation(async (id: number, enabled: boolean) => ({ ...ticketRow, id, name: 'bps off', extra: {}, codex_ticket_enabled: enabled }))
    const wrapper = mountView()
    await flushPromises()

    const blocked = wrapper.get('[data-account-name="bps all"] button[title="admin.accounts.codexTicketBlockedByExcelBPS"]')
    expect(blocked.attributes('disabled')).toBeDefined()
    await blocked.trigger('click')
    expect(setCodexTicketEnabled).not.toHaveBeenCalled()

    const toggle = wrapper.get('[data-account-name="bps off"] button[title="admin.accounts.codexTicketDisabled"]')
    expect(toggle.attributes('disabled')).toBeUndefined()
    await toggle.trigger('click')
    await flushPromises()
    expect(setCodexTicketEnabled).toHaveBeenCalledWith(43, true)
    expect(wrapper.find('[data-account-name="bps off"] button[title="admin.accounts.codexTicketEnabled"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it.each([false, true])('preserves ticket state %s when quota reset omits ticket runtime fields', async enabled => {
    const row = { ...listRow, extra: { codex_ticket_enabled: enabled },
      codex_ticket_global_enabled: true, codex_ticket_enabled: enabled, codex_turn_tickets: [] }
    listAccounts.mockResolvedValue({ items: [row], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()

    const usage = wrapper.findComponent(AccountUsageCell)
    usage.vm.$emit('account-updated', { ...listRow, extra: row.extra, rate_limit_reset_at: null })
    await flushPromises()

    expect(usage.props('account')).toMatchObject({
      codex_ticket_global_enabled: true,
      codex_ticket_enabled: enabled,
      codex_turn_tickets: [],
      rate_limit_reset_at: null
    })
    const title = enabled ? 'admin.accounts.codexTicketEnabled' : 'admin.accounts.codexTicketDisabled'
    expect(wrapper.find(`button[title="${title}"]`).exists()).toBe(true)
    expect(setCodexTicketEnabled).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each([false, true])('applies an explicit ticket state %s returned by a row update', async enabled => {
    const row = { ...listRow, codex_ticket_global_enabled: true, codex_ticket_enabled: !enabled,
      codex_turn_tickets: [{ model: 'gpt-6-astra', ready: false, blocked: true, remaining_seconds: 0 }] }
    listAccounts.mockResolvedValue({ items: [row], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()

    const usage = wrapper.findComponent(AccountUsageCell)
    usage.vm.$emit('account-updated', { ...listRow, codex_ticket_enabled: enabled, codex_turn_tickets: [] })
    await flushPromises()

    expect(usage.props('account').codex_ticket_enabled).toBe(enabled)
    expect(usage.props('account').codex_turn_tickets).toEqual([])
    expect(setCodexTicketEnabled).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('preserves the saved cost after probing with an unchanged snapshot', async () => {
    const snapshot = { status: 'ok', data: { effective_rate_multiplier: 0.14 } }
    const row = { ...listRow, type: 'apikey', extra: { cost_multiplier: 0.1, upstream_billing_probe: snapshot } }
    listAccounts.mockResolvedValue({ items: [row], total: 1, page: 1, page_size: 20, pages: 1 })
    probeUpstreamBilling.mockResolvedValue({ account_id: row.id, snapshot })
    getUpstreamBillingRatesWithEtag.mockResolvedValue({ notModified: false, data: {
      items: [{ account_id: row.id, snapshot, cost_multiplier: 0.14 }], total: 1, page: 1, page_size: 20
    } })
    const wrapper = mountView()
    await flushPromises()
    wrapper.findComponent(UpstreamBillingRateCell).vm.$emit('probe')
    await flushPromises()
    expect(probeUpstreamBilling).toHaveBeenCalledWith(row.id)
    expect(getUpstreamBillingRatesWithEtag).toHaveBeenCalled()
    expect(wrapper.findComponent(UpstreamBillingRateCell).props('account').extra?.cost_multiplier).toBe(0.1)
    wrapper.unmount()
  })

  it('syncs the selected row without clearing notes missing from the upstream', async () => {
    const account = { ...listRow, type: 'apikey', notes: 'local notes' }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    previewUpstreamGroup.mockResolvedValueOnce({}).mockResolvedValueOnce({ name: 'New group' })
    updateAccount.mockReset().mockResolvedValue({ ...account, name: 'New group' })
    const wrapper = mountView()
    await flushPromises()
    const sync = wrapper.get('button[aria-label="admin.accounts.upstreamBilling.saveGroup"]')
    await sync.trigger('click')
    await flushPromises()
    expect(updateAccount).not.toHaveBeenCalled()
    await sync.trigger('click')
    await flushPromises()
    expect(previewUpstreamGroup).toHaveBeenLastCalledWith({ account_id: account.id })
    expect(updateAccount).toHaveBeenCalledWith(account.id, { name: 'New group' })
    expect(wrapper.find('[data-account-name="New group"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it.each([
    ['anthropic', 'oauth'], ['anthropic', 'setup-token'], ['gemini', 'oauth']
  ])('updates %s %s usage on auto-refresh without force or unrelated probes', async (platform, type) => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    vi.spyOn(window, 'matchMedia').mockImplementation(() => ({
      matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()
    }) as unknown as MediaQueryList)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const account = { ...listRow, platform, type }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView(true, true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(1)
    expect(getBatchUsage).toHaveBeenCalledWith([42], false)

    const next = { ...account, extra: { session_window_utilization: 0.44, passive_usage_7d_utilization: 0.54 }, last_used_at: platform === 'gemini' ? '2026-11-16T10:00:00Z' : null }
    getBatchUsage.mockResolvedValue({ usage: { '42': { five_hour: { utilization: 44 }, seven_day: { utilization: 54 } } }, errors: {} })
    listWithEtag.mockResolvedValue({ notModified: false, etag: 'new', data: { items: [next], total: 1, pages: 1 } })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    expect(getBatchUsage).toHaveBeenLastCalledWith([42], false)
    const cell = wrapper.findComponent({ name: 'AccountUsageCell' })
    expect(cell.props('account').last_used_at).toBe(next.last_used_at)
    expect(cell.props('batchedUsage').seven_day.utilization).toBe(54)
    cell.props('requestBatchedUsage')(cell.props('account'))
    await vi.advanceTimersByTimeAsync(1)
    expect(getBatchUsage).toHaveBeenCalledTimes(2)

    listWithEtag.mockResolvedValue({ notModified: false, etag: 'unrelated', data: { items: [{ ...next, updated_at: 'new', current_concurrency: 2, extra: { ...next.extra, unrelated: true } }], total: 1, pages: 1 } })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('keeps lite=1 on the initial list request', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(listAccounts).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
    wrapper.unmount()
  })

  it('keeps existing rows mounted and busy while a manual list refresh is pending', async () => {
    const wrapper = mountView()
    await flushPromises()
    const row = wrapper.get('[data-account-name="compact row"]').element
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(false)
    expect(wrapper.get('[data-account-name="compact row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').attributes()).toHaveProperty('inert')
    finish({ items: [{ ...listRow, name: 'updated row' }], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    expect(wrapper.get('[data-account-name="updated row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('still shows initial loading when no rows are available', async () => {
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(true)
    finish({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    wrapper.unmount()
  })

  it('maps group_ids through the group catalog for the table cell', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-test="account-groups"]').text()).toBe('codex')
    wrapper.unmount()
  })

  it('shows the random proxy group name and preserves unavailable group scope', async () => {
    listAccounts.mockResolvedValue({ items: [
      { ...listRow, extra: { proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7 } },
      { ...listRow, id: 43, extra: { proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 99 } }
    ], total: 2, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    const cells = wrapper.findAll('[data-testid="account-random-proxy"]')
    expect(cells[0].text()).toContain('accountProxyGroups.listScope')
    expect(cells[0].text()).toContain('Tokyo pool')
    expect(cells[1].text()).toContain('accountProxyGroups.unavailableId')
    expect(cells[1].text()).not.toContain('admin.accounts.randomProxyPoolAll')
    wrapper.unmount()
  })

  it('retries proxy groups after a directory failure on manual refresh', async () => {
    listAccounts.mockResolvedValue({ items: [{ ...listRow, extra: {
      proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7
    } }], total: 1, page: 1, page_size: 20, pages: 1 })
    listProxyGroups.mockRejectedValueOnce(new Error('offline'))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[data-testid="account-random-proxy"]').text()).toContain('accountProxyGroups.listLoadFailed')
    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="account-random-proxy"]').text()).toContain('Tokyo pool')
    wrapper.unmount()
  })

  it('resolves a fixed proxy group from its ID when the account snapshot omits the name', async () => {
    listAccounts.mockResolvedValue({ items: [{ ...listRow, proxy: { ...ticketProxy, group_id: 7 } }], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[data-account-name="compact row"]').text()).toContain('Tokyo pool')
    wrapper.unmount()
  })

  it('waits for the proxy catalog and displays fixed proxies without waiting for groups', async () => {
    useFixedTicketProxyAccount()
    const proxiesRequest = deferred<typeof ticketProxy[]>()
    const groupsRequest = deferred<unknown[]>()
    getAllProxies.mockReturnValue(proxiesRequest.promise)
    getAllGroups.mockReturnValue(groupsRequest.promise)
    const wrapper = mountView()
    await flushPromises()

    const cell = wrapper.get('[data-testid="account-ticket-proxy"]')
    expect(cell.text()).toContain('common.loading')
    expect(cell.text()).not.toContain('admin.accounts.codexTicketProxy.listUnavailable')

    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(1)

    proxiesRequest.resolve([ticketProxy])
    await flushPromises()
    expect(cell.text()).toContain(ticketProxy.name)
    expect(cell.text()).toContain('http://ticket.example:8080')
    expect(cell.text()).not.toContain('common.loading')
    expect(wrapper.get('[data-test="account-groups"]').text()).toBe('')

    groupsRequest.resolve([])
    await flushPromises()
    wrapper.unmount()
  })

  it('marks a fixed proxy unavailable only after a successful catalog response omits it', async () => {
    useFixedTicketProxyAccount()
    const wrapper = mountView()
    await flushPromises()

    const cell = wrapper.get('[data-testid="account-ticket-proxy"]')
    expect(cell.text()).toContain('admin.accounts.codexTicketProxy.listUnavailable')
    expect(cell.text()).toContain('ID: 7')
    expect(cell.text()).not.toContain('common.loading')
    wrapper.unmount()
  })

  it('displays explicit account outbound inheritance without requiring an independent proxy', async () => {
    listAccounts.mockResolvedValue({ items: [{ ...listRow, extra: {
      proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7,
      codex_ticket_proxy_mode: 'account', codex_ticket_proxy_id: 0
    } }], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    const cell = wrapper.get('[data-testid="account-ticket-proxy"]')
    expect(cell.text()).toContain('admin.accounts.codexTicketProxy.account')
    expect(cell.text()).not.toContain('admin.accounts.codexTicketProxy.inherit')
    expect(cell.text()).not.toContain('admin.accounts.codexTicketProxy.listUnavailable')
    wrapper.unmount()
  })

  it('shows proxy loading errors and retries them on manual refresh', async () => {
    useFixedTicketProxyAccount()
    vi.spyOn(console, 'error').mockImplementation(() => {})
    getAllProxies.mockRejectedValueOnce(new Error('catalog failed')).mockResolvedValue([ticketProxy])
    const wrapper = mountView()
    await flushPromises()

    const cell = wrapper.get('[data-testid="account-ticket-proxy"]')
    expect(cell.text()).toContain('admin.proxies.failedToLoad')
    expect(cell.text()).not.toContain('admin.accounts.codexTicketProxy.listUnavailable')

    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)
    expect(cell.text()).toContain(ticketProxy.name)
    expect(cell.text()).not.toContain('admin.proxies.failedToLoad')

    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('keeps the action menu open during internal scrolling but closes it on table scrolling', async () => {
    const wrapper = mountView(false)
    await flushPromises()

    const trigger = wrapper.findAll('button').find(button => button.text() === 'common.more')!
    await trigger.trigger('click')
    const menu = new DOMWrapper(document.body.querySelector('.action-menu-content')!)
    menu.element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    menu.get('button').element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    wrapper.getComponent(DataTableStub).element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(false)
    wrapper.unmount()
  })

  it('keeps lite=1 on automatic ETag refreshes', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const wrapper = mountView()
    await flushPromises()

    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()

    expect(listWithEtag).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ etag: null })
    )
    expect(getAllProxies).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('loads the full account by id before opening edit, test, and stats actions', async () => {
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.findAll('button').find(button => button.text().includes('common.edit'))
    expect(editButton).toBeTruthy()
    await editButton!.trigger('click')
    await flushPromises()
    expect(getById).toHaveBeenCalledWith(42)
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('compact row')

    const menu = wrapper.findComponent(AccountActionMenu)
    menu.vm.$emit('test', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-test="test-account"]').text()).toBe('compact row')

    menu.vm.$emit('stats', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(3)
    expect(wrapper.get('[data-test="stats-account"]').text()).toBe('compact row')
    wrapper.unmount()
  })

  it('shows the warning and patches the account after a partial Antigravity refresh', async () => {
    refreshCredentials.mockResolvedValue({
      account: { ...fullAccount, name: 'refreshed account' },
      message: 'Token refreshed, but project_id is temporarily unavailable',
      warning: 'missing_project_id_temporary'
    })
    const wrapper = mountView(false)
    await flushPromises()

    wrapper.findComponent(AccountActionMenu).vm.$emit('refresh-token', listRow)
    await flushPromises()

    expect(refreshCredentials).toHaveBeenCalledWith(42)
    expect(wrapper.get('[data-account-name]').attributes('data-account-name')).toBe('refreshed account')
    expect(showWarning).toHaveBeenCalledWith('Token refreshed, but project_id is temporarily unavailable')
    wrapper.unmount()
  })

  it('warns on rapid token refreshes without blocking or warning for another account', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-11-21T10:00:00Z'))
    refreshCredentials.mockResolvedValue({ account: fullAccount })
    const wrapper = mountView(false)
    await flushPromises()
    const menu = wrapper.findComponent(AccountActionMenu)
    menu.vm.$emit('refresh-token', listRow)
    await flushPromises()
    expect(showWarning).not.toHaveBeenCalled()
    menu.vm.$emit('refresh-token', listRow)
    await flushPromises()
    expect(showWarning).toHaveBeenCalledOnce()
    expect(showWarning).toHaveBeenCalledWith('admin.accounts.refreshTokenFrequentWarning')
    expect(refreshCredentials).toHaveBeenCalledTimes(2)
    menu.vm.$emit('refresh-token', { ...listRow, id: 43 })
    await flushPromises()
    await vi.advanceTimersByTimeAsync(61_000)
    menu.vm.$emit('refresh-token', listRow)
    await flushPromises()
    expect(showWarning).toHaveBeenCalledOnce()
    expect(refreshCredentials).toHaveBeenCalledTimes(4)
    wrapper.unmount()
  })

  it('shows an error and keeps the modal closed when detail loading fails', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    getById.mockRejectedValueOnce(new Error('detail failed'))
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.findAll('button').find(button => button.text().includes('common.edit'))
    await editButton!.trigger('click')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('detail failed')
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('')
    consoleError.mockRestore()
    wrapper.unmount()
  })
})
