import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'

import type { ApiKey, Group } from '@/types'
import { keysAPI } from '@/api'
import KeysView from '../KeysView.vue'

const route = vi.hoisted(() => ({ query: {} as Record<string, string> }))
vi.mock('vue-router', async () => ({
  ...await vi.importActual<typeof import('vue-router')>('vue-router'),
  useRoute: () => route
}))

const {
  listKeys,
  updateKey,
  getConcurrency,
  getPublicSettings,
  getDashboardApiKeysUsage,
  getAvailableGroups,
  getUserGroupRates,
  showError,
  showSuccess,
  copyToClipboard,
  isCurrentStep,
  nextStep,
} = vi.hoisted(() => ({
  listKeys: vi.fn(),
  updateKey: vi.fn(),
  getConcurrency: vi.fn(),
  getPublicSettings: vi.fn(),
  getDashboardApiKeysUsage: vi.fn(),
  getAvailableGroups: vi.fn(),
  getUserGroupRates: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  copyToClipboard: vi.fn(),
  isCurrentStep: vi.fn(),
  nextStep: vi.fn(),
}))

const messages: Record<string, string> = {
  'common.actions': 'Actions',
  'common.name': 'Name',
  'common.refresh': 'Refresh',
  'common.status': 'Status',
  'keys.apiKey': 'API Key',
  'keys.allGroups': 'All Groups',
  'keys.allStatus': 'All Status',
  'keys.columnSettings': 'Column Settings',
  'keys.createKey': 'Create API Key',
  'keys.created': 'Created',
  'keys.expiresAt': 'Expires',
  'keys.group': 'Group',
  'keys.id': 'ID',
  'keys.currentConcurrency': 'Current Concurrency',
  'keys.concurrencyAndWaiting': 'Concurrency / Waiting',
  'keys.lastUsedAt': 'Last Used',
  'keys.lastUsedIP': 'Last Used IP',
  'keys.rateLimitColumn': 'Rate Limit',
  'keys.searchPlaceholder': 'Search name or key...',
  'keys.status.active': 'Active',
  'keys.status.expired': 'Expired',
  'keys.status.inactive': 'Inactive',
  'keys.status.quota_exhausted': 'Quota exhausted',
  'keys.usage': 'Usage',
}

vi.mock('@/api', () => ({
  keysAPI: {
    list: listKeys,
    create: vi.fn(),
    update: updateKey,
    getConcurrency,
    delete: vi.fn(),
    toggleStatus: vi.fn(),
  },
  authAPI: {
    getPublicSettings,
  },
  usageAPI: {
    getDashboardApiKeysUsage,
  },
  userGroupsAPI: {
    getAvailable: getAvailableGroups,
    getUserGroupRates,
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
  }),
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep,
    nextStep,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const createApiKey = (): ApiKey => ({
  id: 1,
  user_id: 1,
  key: 'sk-test-key',
  name: 'test-key',
  group_id: null,
  status: 'active',
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 0,
  quota_used: 0,
  expires_at: null,
  created_at: '2026-06-27T00:00:00Z',
  updated_at: '2026-06-27T00:00:00Z',
  current_concurrency: 3,
  concurrency_limit: 0,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
})

const AppLayoutStub = {
  template: '<div><slot /></div>',
}

const TablePageLayoutStub = {
  template: `
    <div>
      <slot name="filters" />
      <slot name="actions" />
      <slot name="table" />
      <slot name="pagination" />
    </div>
  `,
}

const DataTableStub = {
  name: 'DataTable',
  props: { columns: Array, data: Array, selectedKeys: Array, selectable: Boolean, loading: Boolean },
  emits: ['sort', 'update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map((col) => col.key).join(',') }}</div>
      <div data-test="columns-meta">{{ JSON.stringify(columns.map((col) => ({ key: col.key, sortable: !!col.sortable }))) }}</div>
      <button data-test="sort-current-concurrency" @click="$emit('sort', 'current_concurrency', 'asc')">
        Sort Current Concurrency
      </button>
      <div v-for="row in data" :key="row.id">
        <div
          v-if="columns.some((col) => col.key === 'id')"
          data-test="key-id"
        >
          <slot name="cell-id" :value="row.id" :row="row" />
        </div>
        <slot name="cell-name" :value="row.name" :row="row" />
        <div data-test="key-group"><slot name="cell-group" :row="row" /></div>
        <slot name="cell-actions" :row="row" />
        <div data-test="current-concurrency">
          <slot name="cell-current_concurrency" :value="row.current_concurrency" :row="row" />
        </div>
        <div data-test="usage">
          <slot name="cell-usage" :row="row" />
        </div>
        <div
          v-if="columns.some((col) => col.key === 'last_used_ip')"
          data-test="last-used-ip"
        >
          <slot name="cell-last_used_ip" :value="row.last_used_ip" :row="row" />
        </div>
      </div>
      <slot name="empty" />
    </div>
  `,
}

const SelectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue'],
  template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"></select>',
}

const SearchInputStub = {
  name: 'SearchInput',
  props: ['modelValue'],
  emits: ['update:modelValue', 'search'],
  template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
}

const PaginationStub = {
  name: 'Pagination',
  props: ['page', 'total', 'pageSize'],
  emits: ['update:page', 'update:pageSize'],
  template: `
    <div>
      <button data-test="page-size-50" @click="$emit('update:pageSize', 50)">50</button>
      <button data-test="page-2" @click="$emit('update:page', 2)">Page 2</button>
    </div>
  `,
}

const IconStub = {
  props: ['name'],
  template: '<span data-test="icon">{{ name }}</span>',
}

const mountedViews: VueWrapper[] = []
afterEach(() => {
  mountedViews.splice(0).forEach(wrapper => wrapper.unmount())
  vi.restoreAllMocks()
  vi.useRealTimers()
})

const mountView = async () => {
  const wrapper = mount(KeysView, {
    global: {
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: PaginationStub,
        BaseDialog: {
          props: ['show', 'title'],
          emits: ['close'],
          template: '<div v-if="show" role="dialog"><button data-test="close-dialog" @click="$emit(\'close\')">Close</button><slot /><slot name="footer" /></div>',
        },
        ConfirmDialog: true,
        EmptyState: true,
        Select: SelectStub,
        SearchInput: SearchInputStub,
        Icon: IconStub,
        UseKeyModal: true,
        BulkEditKeysModal: true,
        EndpointPopover: true,
        UserKeyRiskNotices: true,
        DateRangePicker: { name: 'DateRangePicker', props: ['startDate', 'endDate', 'showLast24Hours'], emits: ['change'], template: '<div />' },
        GroupBadge: {
          name: 'GroupBadge',
          props: ['name', 'rateMultiplier', 'userRateMultiplier'],
          template: '<span>{{ name }} {{ userRateMultiplier ?? rateMultiplier }}x</span>',
        },
        GroupOptionItem: true,
        Teleport: true,
      },
    },
  })
  mountedViews.push(wrapper)
  await flushPromises()
  await nextTick()
  return wrapper
}

const visibleColumnKeys = (wrapper: VueWrapper) =>
  wrapper.get('[data-test="columns"]').text().split(',').filter(Boolean)

const visibleColumnMeta = (wrapper: VueWrapper): Array<{ key: string; sortable: boolean }> =>
  JSON.parse(wrapper.get('[data-test="columns-meta"]').text())

const getButtonByText = (wrapper: VueWrapper, text: string) => {
  const button = wrapper.findAll('button').find((item) => item.text().includes(text))
  if (!button) {
    throw new Error(`Button not found: ${text}`)
  }
  return button
}

const setKeys = (key: ApiKey) => listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
function deferred<T>() { let resolve!: (value: T) => void; const promise = new Promise<T>(done => { resolve = done }); return { promise, resolve } }

describe('user KeysView column settings', () => {
  beforeEach(() => {
    localStorage.clear()
    route.query = {}

    listKeys.mockReset()
    updateKey.mockReset()
    getConcurrency.mockReset()
    vi.mocked(keysAPI.create).mockReset()
    getPublicSettings.mockReset()
    getDashboardApiKeysUsage.mockReset()
    getAvailableGroups.mockReset()
    getUserGroupRates.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    copyToClipboard.mockReset()
    isCurrentStep.mockReset()
    nextStep.mockReset()

    listKeys.mockResolvedValue({
      items: [createApiKey()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getPublicSettings.mockResolvedValue({})
    getDashboardApiKeysUsage.mockResolvedValue({ stats: {} })
    getAvailableGroups.mockResolvedValue([])
    getUserGroupRates.mockResolvedValue({})
    getConcurrency.mockImplementation(async (ids: number[]) => ({
      queue_policy: { max_waiting: 2, timeout_seconds: 30 },
      items: ids.map(id => ({ id, current_concurrency: 3, current_waiting: 0 })),
    }))
    isCurrentStep.mockReturnValue(false)
  })

  describe('primary and additional group editing', () => {
    const groups = [
      { id: 1, name: 'Primary', platform: 'openai', rate_multiplier: 1 },
      { id: 2, name: 'Claude', platform: 'anthropic', rate_multiplier: 0.3 },
      { id: 3, name: 'DeepSeek', platform: 'deepseek', rate_multiplier: 0.2 },
    ] as Group[]
    const multiKey = () => ({ ...createApiKey(), group_id: 1, group_ids: [1, 2], group: groups[0] })
    const openEdit = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-test="key-group"] button').trigger('click')
      await flushPromises()
      return wrapper
    }

    beforeEach(() => {
      setKeys(multiKey())
      getAvailableGroups.mockResolvedValue(groups)
      getPublicSettings.mockResolvedValue({ api_key_multi_group_enabled: true })
      updateKey.mockResolvedValue(multiKey())
    })

    it('opens the complete editor for multiple bindings and does not rewrite an untouched collection', async () => {
      const wrapper = await openEdit()
      expect(wrapper.find('[data-testid="key-additional-groups"]').exists()).toBe(true)
      expect(wrapper.get<HTMLInputElement>('input[value="2"]').element.checked).toBe(true)
      await wrapper.get('[data-tour="key-form-name"]').setValue('rename only')
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledWith(1, expect.objectContaining({ name: 'rename only', group_id: 1 }))
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('group_ids')
    })

    it('submits a primary-first unique collection after changing an additional selection', async () => {
      const wrapper = await openEdit()
      await wrapper.get<HTMLInputElement>('input[value="3"]').setValue(true)
      await wrapper.getComponent('[data-tour="key-form-group"]').vm.$emit('update:modelValue', 2)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledWith(1, expect.objectContaining({ group_id: 2, group_ids: [2, 3] }))
    })

    it('clears additional groups only through an explicit collection edit', async () => {
      const wrapper = await openEdit()
      await wrapper.get('[data-testid="clear-additional-groups"]').trigger('click')
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledWith(1, expect.objectContaining({ group_id: 1, group_ids: [1] }))
    })

    it.each([{}, { api_key_multi_group_enabled: false }])('preserves saved bindings when site settings are %j', async settings => {
      getPublicSettings.mockResolvedValue(settings)
      const wrapper = await openEdit()
      expect(wrapper.find('[data-testid="key-additional-groups"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="key-single-group-hint"]').exists()).toBe(true)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('group_ids')
    })

    it('keeps additional bindings out of the payload when public settings fail', async () => {
      vi.spyOn(console, 'error').mockImplementation(() => {})
      getPublicSettings.mockRejectedValue(new Error('unavailable'))
      const wrapper = await openEdit()
      expect(wrapper.find('[data-testid="key-additional-groups"]').exists()).toBe(false)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('group_ids')
    })

    it('creates with the selected primary and keeps hidden additional selections across provider changes', async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await flushPromises()
      await wrapper.get('[data-tour="key-form-name"]').setValue('multi key')
      await wrapper.getComponent('[data-tour="key-form-group"]').vm.$emit('update:modelValue', 1)
      await wrapper.get<HTMLInputElement>('[data-testid="key-additional-groups"] input[value="2"]').setValue(true)
      await wrapper.get('input[name="key-provider"][value="domestic"]').setValue()
      await wrapper.getComponent('[data-tour="key-form-group"]').vm.$emit('update:modelValue', 3)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(vi.mocked(keysAPI.create).mock.calls[0][9]).toEqual([3, 2])
    })
  })

  it.each([
    { platform: 'openai', choice: 'codexHttp', app: 'codex', webSocket: false },
    { platform: 'openai', choice: 'codexWebSocket', app: 'codex', webSocket: true },
    { platform: 'antigravity', choice: 'geminiCli', app: 'gemini', webSocket: undefined },
  ])('imports a $platform key to CC Switch after choosing $choice', async ({ platform, choice, app, webSocket }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Test group', platform } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      const importButton = getButtonByText(wrapper, 'keys.importToCcSwitch')
      await importButton.trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).not.toHaveBeenCalled()

      await importButton.trigger('click')
      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      expect(open).toHaveBeenCalledWith(expect.stringMatching(/^ccswitch:\/\/v1\/import\?/), '_self')
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (webSocket === undefined) {
        expect(params.get('endpoint')).toBe(`${window.location.origin}/antigravity`)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain(`\nsupports_websockets = ${webSocket}\n`)
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
        expect(provider).toContain('experimental_bearer_token = "sk-test-key"')
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { initialStatus: 'quota_exhausted', status: 'active', formStatus: 'active' },
    { initialStatus: 'inactive', status: 'inactive', formStatus: 'inactive' },
    { initialStatus: 'active', status: 'active', formStatus: 'inactive' },
  ] as const)('syncs quota reset from $initialStatus to $status with form status $formStatus', async ({ initialStatus, status, formStatus }) => {
    const key: ApiKey = {
      ...createApiKey(), group_id: 1, quota: 10, quota_used: 10,
      status: initialStatus,
    }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, status, quota_used: 0 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    await wrapper.get('[data-tour="key-form-name"]').setValue('Unsaved name')
    const statusSelect = wrapper.findAllComponents({ name: 'Select' })
      .find((select) => select.props('options').length === 2 &&
        select.props('options')[0].value === 'active')!
    statusSelect.vm.$emit('update:modelValue', 'inactive')
    await wrapper.get('button[title="keys.resetQuotaUsed"]').trigger('click')
    const confirmation = wrapper.findAllComponents({ name: 'ConfirmDialog' })
      .find((dialog) => dialog.props('title') === 'keys.resetQuotaTitle')!
    confirmation.vm.$emit('confirm')
    await flushPromises()

    expect(updateKey).toHaveBeenNthCalledWith(1, key.id, { reset_quota: true })
    expect(wrapper.findComponent({ name: 'DataTable' }).props('data')[0])
      .toMatchObject({ status, quota_used: 0 })
    expect(statusSelect.props('modelValue')).toBe(formStatus)
    expect((wrapper.get('[data-tour="key-form-name"]').element as HTMLInputElement).value)
      .toBe('Unsaved name')

    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenNthCalledWith(2, key.id, expect.objectContaining({ name: 'Unsaved name', status: formStatus }))
    wrapper.unmount()
  })

  it('uses the default API key columns with low-frequency columns hidden', async () => {
    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'group',
      'current_concurrency',
      'usage',
      'expires_at',
      'status',
      'created_at',
      'actions',
    ])
    expect(visibleColumnKeys(wrapper)).not.toContain('rate_limit')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_at')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_ip')
    expect(visibleColumnKeys(wrapper)).not.toContain('id')
  })

  it('opens bulk editing with only selected visible keys', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    expect(table.props('selectable')).toBe(true)
    table.vm.$emit('update:selectedKeys', [1, 99])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    const modal = wrapper.findComponent({ name: 'BulkEditKeysModal' })
    expect(modal.props('show')).toBe(true)
    expect(modal.props('selectedKeys').map((key: ApiKey) => key.id)).toEqual([1])
    wrapper.unmount()
  })

  it.each(['filter', 'page size', 'sort'])('clears selection on %s changes', async (change) => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    if (change === 'filter') {
      wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    } else if (change === 'page size') {
      await wrapper.get('[data-test="page-size-50"]').trigger('click')
    } else {
      table.vm.$emit('sort', 'created_at', 'asc')
    }
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    expect(wrapper.find('[data-test="bulk-edit-keys"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('removes successful keys from the selection and refreshes the table', async () => {
    listKeys.mockResolvedValue({
      items: [createApiKey(), { ...createApiKey(), id: 2, name: 'Second' }],
      total: 2, pages: 1
    })
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1, 2])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    wrapper.findComponent({ name: 'BulkEditKeysModal' }).vm.$emit('updated', [1])
    await flushPromises()
    expect(listKeys).toHaveBeenCalledTimes(2)
    expect(table.props('selectedKeys')).toEqual([2])
    wrapper.unmount()
  })

  it('drops keys that are no longer visible after a refresh', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    listKeys.mockResolvedValue({ items: [], total: 0, pages: 0 })
    await wrapper.get('button[title="Refresh"]').trigger('click')
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    wrapper.unmount()
  })

  it('shows a hidden column when toggled and persists the preference', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Rate Limit').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('rate_limit')
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['id', 'last_used_at', 'last_used_ip'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('shows the API key ID column when toggled', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'ID').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('id')
    expect(wrapper.get('[data-test="key-id"]').text()).toBe('#1')
    expect(visibleColumnMeta(wrapper).find((column) => column.key === 'id')?.sortable).toBe(true)
  })

  it('shows the last used IP column when toggled', async () => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), last_used_ip: '203.0.113.10' }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Last Used IP').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('last_used_ip')
    expect(wrapper.get('[data-test="last-used-ip"]').text()).toBe('203.0.113.10')
  })

  it('restores column preferences from localStorage on mount', async () => {
    localStorage.setItem('api-key-hidden-columns', JSON.stringify(['group', 'created_at']))
    localStorage.setItem('api-key-column-settings-version', '1')

    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'current_concurrency',
      'usage',
      'rate_limit',
      'expires_at',
      'status',
      'last_used_at',
      'actions',
    ])
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['group', 'created_at', 'last_used_ip', 'id'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('does not include always-visible columns in the toggleable menu', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await nextTick()

    const columnMenuText = wrapper.text()
    expect(columnMenuText).toContain('API Key')
    expect(columnMenuText).toContain('ID')
    expect(columnMenuText).toContain('Concurrency / Waiting')
    expect(columnMenuText).toContain('Rate Limit')
    expect(columnMenuText).toContain('Last Used IP')
    expect(columnMenuText).not.toContain('Name')
    expect(columnMenuText).not.toContain('Actions')
  })

  it('renders the current concurrency value', async () => {
    const wrapper = await mountView()

    expect(wrapper.get('[data-test="current-concurrency"] .font-mono').text()).toBe('3')
    expect(getConcurrency).toHaveBeenCalledWith([1], expect.objectContaining({ signal: expect.any(AbortSignal) }))
  })

  it('shows key caps, queue counts and the full state from the same snapshot', async () => {
    listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), concurrency_limit: 3 }], total: 1, pages: 1 })
    getConcurrency.mockResolvedValue({
      queue_policy: { max_waiting: 2, timeout_seconds: 30 },
      items: [{ id: 1, current_concurrency: 3, current_waiting: 2 }],
    })
    const wrapper = await mountView()
    const cell = wrapper.get('[data-test="current-concurrency"]')
    expect(cell.text()).toContain('3 / 3')
    expect(cell.text()).toContain('2 / 2')
    expect(cell.text()).toContain('keys.queueFull')
  })

  it('shows unavailable statistics instead of inferring zero after the first refresh fails', async () => {
    getConcurrency.mockRejectedValue(new Error('offline'))
    const wrapper = await mountView()
    const cell = wrapper.get('[data-test="current-concurrency"]')
    expect(cell.get('.font-mono').text()).toBe('-')
    expect(cell.text()).toContain('keys.concurrencyUnavailable')
    expect(cell.text()).not.toContain('keys.queueFull')
  })

  it('keeps the last snapshot labelled stale when a later refresh fails', async () => {
    vi.useFakeTimers()
    const wrapper = await mountView()
    getConcurrency.mockRejectedValueOnce(new Error('offline'))
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(wrapper.get('[data-test="current-concurrency"] .font-mono').text()).toBe('3')
    expect(wrapper.get('[data-test="current-concurrency"]').text()).toContain('keys.concurrencyStale')
    expect(getConcurrency).toHaveBeenCalledTimes(2)
  })

  it('reads all keys when the configured page is larger than the endpoint ID limit', async () => {
    const keys = Array.from({ length: 101 }, (_, index) => ({ ...createApiKey(), id: index + 1 }))
    listKeys.mockResolvedValueOnce({ items: keys, total: keys.length, pages: 1 })
    const wrapper = await mountView()
    expect(getConcurrency.mock.calls.map(call => call[0].length)).toEqual([100, 1])
    expect(wrapper.findAll('[data-test="current-concurrency"] .font-mono').map(cell => cell.text()))
      .toEqual(Array(101).fill('3'))
  })

  it('rejects a partial snapshot when queue policy changes between batches', async () => {
    listKeys.mockResolvedValueOnce({
      items: Array.from({ length: 101 }, (_, index) => ({ ...createApiKey(), id: index + 1 })),
      total: 101, pages: 1,
    })
    getConcurrency.mockImplementation(async (ids: number[]) => ({
      queue_policy: { max_waiting: ids.length === 100 ? 2 : 3, timeout_seconds: 30 },
      items: ids.map(id => ({ id, current_concurrency: 3, current_waiting: 0 })),
    }))
    const wrapper = await mountView()
    expect(wrapper.findAll('[data-test="current-concurrency"] .font-mono').every(cell => cell.text() === '-')).toBe(true)
    expect(wrapper.get('[data-test="current-concurrency"]').text()).toContain('keys.concurrencyUnavailable')
  })

  it('cancels and discards a previous page refresh before requesting the new keys', async () => {
    let complete!: (value: unknown) => void
    getConcurrency.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
    const wrapper = await mountView()
    const firstSignal = getConcurrency.mock.calls[0][1].signal as AbortSignal
    listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), id: 2 }], total: 2, pages: 2 })
    await wrapper.get('[data-test="page-2"]').trigger('click')
    await flushPromises()
    expect(firstSignal.aborted).toBe(true)
    complete({ queue_policy: { max_waiting: 99, timeout_seconds: 30 }, items: [{ id: 1, current_concurrency: 99, current_waiting: 99 }] })
    await flushPromises()
    expect(getConcurrency.mock.calls[1][0]).toEqual([2])
    expect(wrapper.get('[data-test="current-concurrency"] .font-mono').text()).toBe('3')
    expect(wrapper.text()).not.toContain('99')
  })

  it('aborts a pending refresh and does not schedule another request after unmount', async () => {
    vi.useFakeTimers()
    let complete!: (value: unknown) => void
    getConcurrency.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
    const wrapper = await mountView()
    const signal = getConcurrency.mock.calls[0][1].signal as AbortSignal
    wrapper.unmount()
    expect(signal.aborted).toBe(true)
    complete({ queue_policy: { max_waiting: 2, timeout_seconds: 30 }, items: [] })
    await flushPromises()
    await vi.advanceTimersByTimeAsync(10000)
    expect(getConcurrency).toHaveBeenCalledOnce()
  })

  it.each([-1, 1.5, Number.MAX_SAFE_INTEGER + 1])('blocks invalid concurrency cap %s before submitting', async limit => {
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    await wrapper.get('#key-concurrency-limit').setValue(limit)
    await wrapper.get('#key-form').trigger('submit')
    expect(wrapper.get('#key-concurrency-limit').attributes('aria-invalid')).toBe('true')
    expect(showError).toHaveBeenCalledWith('keys.concurrencyLimitInvalid')
    expect(updateKey).not.toHaveBeenCalled()
  })

  it('loads a saved cap on edit and explicitly clears it with an empty input', async () => {
    listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), group_id: 1, concurrency_limit: 5 }], total: 1, pages: 1 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    expect(wrapper.get<HTMLInputElement>('#key-concurrency-limit').element.value).toBe('5')
    await wrapper.get('#key-concurrency-limit').setValue('')
    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenCalledWith(1, expect.objectContaining({ concurrency_limit: 0 }))
  })

  it('marks current concurrency as sortable', async () => {
    const wrapper = await mountView()

    const currentConcurrencyColumn = visibleColumnMeta(wrapper).find(
      (column) => column.key === 'current_concurrency'
    )
    expect(currentConcurrencyColumn?.sortable).toBe(true)
  })

  it.each([
    { key: 'current_concurrency', order: 'asc' },
    { key: 'group', order: 'asc' },
    { key: 'group', order: 'desc' },
  ] as const)('keeps filters and resets pagination and selection when sorting $key $order', async ({ key, order }) => {
    getAvailableGroups.mockResolvedValue([{ id: 42, name: 'OpenAI' }])
    const wrapper = await mountView()

    await wrapper.get('[data-test="page-size-50"]').trigger('click')
    await flushPromises()

    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('update:modelValue', 'target')
    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    await flushPromises()

    const selects = wrapper.findAllComponents({ name: 'Select' })
    await selects[0].vm.$emit('update:modelValue', 42)
    await flushPromises()
    await selects[1].vm.$emit('update:modelValue', 'active')
    await flushPromises()

    await wrapper.get('[data-test="page-2"]').trigger('click')
    await flushPromises()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    expect(table.props('selectedKeys')).toEqual([1])
    expect(visibleColumnMeta(wrapper).find((column) => column.key === key)?.sortable).toBe(true)
    listKeys.mockClear()

    table.vm.$emit('sort', key, order)
    await flushPromises()

    expect(table.props('selectedKeys')).toEqual([])
    expect(listKeys).toHaveBeenLastCalledWith(
      1,
      50,
      {
        search: 'target',
        status: 'active',
        group_id: 42,
        sort_by: key,
        sort_order: order,
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  describe('group pricing refresh', () => {
    const group = {
      id: 42, name: 'Example group', platform: 'openai',
      rate_multiplier: 0.3, subscription_type: 'standard',
    } as Group

    const formOption = (wrapper: VueWrapper) => wrapper
      .getComponent('[data-tour="key-form-group"]').props('options')
      .find((option: { value: number }) => option.value === group.id)

    beforeEach(() => {
      setKeys({ ...createApiKey(), group_id: group.id, group })
      getAvailableGroups.mockResolvedValue([group])
      getUserGroupRates.mockResolvedValue({ 42: 1.3 })
    })

    it.each([0.5, 0, null])('refreshes the row after an override changes to %s', async (rate) => {
      const wrapper = await mountView()
      expect(wrapper.get('[data-test="key-group"]').text()).toContain('1.3x')
      getUserGroupRates.mockResolvedValue(rate === null ? {} : { 42: rate })

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()

      expect(wrapper.get('[data-test="key-group"]').text()).toContain(`${rate ?? 0.3}x`)
      expect(getAvailableGroups).toHaveBeenCalledTimes(2)
    })

    it.each(['create', 'edit'])('refreshes pricing when opening the %s dialog', async (mode) => {
      const wrapper = await mountView()
      getAvailableGroups.mockResolvedValue([{ ...group, rate_multiplier: 0.4 }])
      getUserGroupRates.mockResolvedValue({ 42: 0.5 })

      await getButtonByText(wrapper, mode === 'create' ? 'Create API Key' : 'common.edit').trigger('click')
      await flushPromises()

      expect(formOption(wrapper)).toMatchObject({ rate: 0.4, userRate: 0.5 })
      expect(wrapper.get('[data-test="key-group"]').text()).toContain('0.5x')
      expect(getUserGroupRates).toHaveBeenCalledTimes(2)
    })

    it('refreshes the inline group selector without reloading the page', async () => {
      const wrapper = await mountView()
      getUserGroupRates.mockResolvedValue({ 42: 0.5 })

      await wrapper.get('[data-test="key-group"] button').trigger('click')
      await flushPromises()

      const option = wrapper.findComponent({ name: 'GroupOptionItem' })
      expect(option.props('userRateMultiplier')).toBe(0.5)
      expect(wrapper.get('[data-test="key-group"]').text()).toContain('0.5x')
    })

    it('keeps the previous pricing together and reports a failed refresh', async () => {
      const wrapper = await mountView()
      getAvailableGroups.mockResolvedValue([{ ...group, rate_multiplier: 0.4 }])
      getUserGroupRates.mockRejectedValueOnce(new Error('Unavailable'))

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()

      expect(showError).toHaveBeenCalledWith('keys.failedToLoad')
      expect(wrapper.get('[data-test="key-group"]').text()).toContain('1.3x')
      getUserGroupRates.mockResolvedValue({ 42: 0.5 })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-test="key-group"]').text()).toContain('0.5x')
    })

    it('does not let an older refresh overwrite the dialog pricing', async () => {
      const wrapper = await mountView()
      const olderRates = deferred<Record<number, number>>()
      getUserGroupRates.mockReturnValueOnce(olderRates.promise)
      await wrapper.get('button[title="Refresh"]').trigger('click')

      getUserGroupRates.mockResolvedValue({ 42: 0.5 })
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await flushPromises()
      olderRates.resolve({ 42: 1.3 })
      await flushPromises()

      expect(formOption(wrapper)).toMatchObject({ userRate: 0.5 })
      expect(wrapper.get('[data-test="key-group"]').text()).toContain('0.5x')
    })
  })

  describe('create provider selection', () => {
    const platforms = ['anthropic', 'openai', 'kimi', 'zhipu', 'deepseek', 'minimax', 'gemini', 'grok', 'antigravity', 'composite', 'opencode_go', 'typesafe']
    const availableGroups = platforms.map((platform, index) => ({
      id: index + 1,
      // Deliberately ambiguous names: classification must follow the platform.
      name: `Shared group ${index + 1}`,
      platform,
      rate_multiplier: 1,
      subscription_type: 'standard',
    }))
    const groupSelect = (wrapper: VueWrapper) => wrapper.findComponent('[data-tour="key-form-group"]')
    const optionIds = (wrapper: VueWrapper) => groupSelect(wrapper).props('options').map((option: { value: number }) => option.value)
    const chooseProvider = (wrapper: VueWrapper, value: string) => wrapper.get(`input[name="key-provider"][value="${value}"]`).setValue()
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      return wrapper
    }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue(availableGroups)
    })

    it('classifies all configured platforms and retains the complete table filter', async () => {
      const wrapper = await openCreate()
      expect(wrapper.findAll('input[name="key-provider"]')).toHaveLength(4)
      expect(optionIds(wrapper)).toEqual([1])
      await chooseProvider(wrapper, 'openai')
      expect(optionIds(wrapper)).toEqual([2])
      await chooseProvider(wrapper, 'domestic')
      expect(optionIds(wrapper)).toEqual([3, 4, 5, 6])
      await chooseProvider(wrapper, 'other')
      expect(optionIds(wrapper)).toEqual([7, 8, 9, 10, 11, 12])
      expect(wrapper.findAllComponents({ name: 'Select' })[0].props('options')).toHaveLength(14)
    })

    it('separates owner private groups without changing normal exclusive platform groups', async () => {
      getAvailableGroups.mockResolvedValue([
        { ...availableGroups[1], is_exclusive: true },
        { ...availableGroups[1], id: 90, name: 'internal-private-name', exclusive_owner_user_id: 1 }
      ])
      const wrapper = await openCreate()
      const options = groupSelect(wrapper).props('options')
      expect(options.filter((option: { disabled?: boolean }) => !option.disabled).map((option: { value: number }) => option.value)).toEqual([2, 90])
      expect(options.find((option: { value: number }) => option.value === 2).label).toBe(availableGroups[1].name)
      expect(options.find((option: { value: number }) => option.value === 90).privateGroup).toBe(true)
      expect(options.filter((option: { kind?: string }) => option.kind === 'group')).toHaveLength(2)
    })

    it('ignores retired shared pool links without opening key creation', async () => {
      route.query = { shared_group_id: '2' }
      getAvailableGroups.mockResolvedValue(availableGroups.map(group => ({ ...group, is_shared_pool: group.id === 2 })))
      const wrapper = await mountView()
      expect(wrapper.find('#key-form').exists()).toBe(false)
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(updateKey).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it('clears the previous group on provider change and submits only the newly selected group', async () => {
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('My key')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      await chooseProvider(wrapper, 'domestic')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('keys.groupRequired')

      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      await wrapper.get('#key-concurrency-limit').setValue(4)
      vi.mocked(keysAPI.create).mockResolvedValue({ ...createApiKey(), group_id: 5 })
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0].slice(0, 2)).toEqual(['My key', 5])
      expect(vi.mocked(keysAPI.create).mock.calls[0][8]).toBe(4)
    })

    it('defaults to a provider with available groups and disables empty categories', async () => {
      getAvailableGroups.mockResolvedValue([availableGroups[5]])
      const wrapper = await openCreate()
      expect(wrapper.get<HTMLInputElement>('input[value="domestic"]').element.checked).toBe(true)
      expect(wrapper.get<HTMLInputElement>('input[value="anthropic"]').element.disabled).toBe(true)
      expect(optionIds(wrapper)).toEqual([6])
    })

    it('shows the empty state when no groups are available', async () => {
      getAvailableGroups.mockResolvedValue([])
      const wrapper = await openCreate()
      expect(wrapper.get('[data-tour="key-form-provider"]').text()).toContain('common.noGroupsAvailable')
      expect(optionIds(wrapper)).toEqual([])
      expect(wrapper.findAll<HTMLInputElement>('input[name="key-provider"]').every((input) => input.element.disabled)).toBe(true)
    })

    it('selects an available provider when groups arrive after opening', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const wrapper = await openCreate()
      resolveGroups([availableGroups[1]])
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('input[value="openai"]').element.checked).toBe(true)
      expect(optionIds(wrapper)).toEqual([2])
    })

    it('resets provider and group when reopening create, and preserves edit options', async () => {
      const wrapper = await openCreate()
      await chooseProvider(wrapper, 'domestic')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      expect(optionIds(wrapper)).toEqual([1])
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.find('[data-tour="key-form-provider"]').exists()).toBe(false)
      expect(optionIds(wrapper)).toHaveLength(12)
    })
  })

  describe('usage stats loading', () => {
    it('renders the key list without waiting for slow usage stats', async () => {
      let resolveUsage!: (value: { stats: Record<string, unknown> }) => void
      getDashboardApiKeysUsage.mockReturnValue(new Promise((resolve) => { resolveUsage = resolve }))
      const wrapper = await mountView()

      const table = wrapper.findComponent({ name: 'DataTable' })
      expect(table.props('loading')).toBe(false)
      expect(table.props('data')).toHaveLength(1)
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(true)

      resolveUsage({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0.5, total_actual_cost: 12.25 } },
      })
      await flushPromises()
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      expect(wrapper.get('[data-test="usage"]').text()).toContain('$12.2500')
    })

    it('stops showing usage placeholders when the usage request fails', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
      getDashboardApiKeysUsage.mockRejectedValue(new Error('timeout'))
      const wrapper = await mountView()

      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      expect(wrapper.get('[data-test="usage"]').text()).toContain('—')
      expect(wrapper.get('[data-test="usage"]').text()).not.toContain('$0.0000')
      expect(showError).toHaveBeenCalledWith('keys.failedToLoadUsage')
      const usage = () => wrapper.get('[data-test="usage"]').text()
      expect(usage()).not.toContain('$')
      expect(usage()).toContain('—')

      getDashboardApiKeysUsage.mockResolvedValueOnce({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0, total_actual_cost: 12 } },
      })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).toContain('$0.0000')
      expect(usage()).toContain('$12.0000')

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).not.toContain('$')
      consoleError.mockRestore()
    })
  })
})
