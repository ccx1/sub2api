import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'
import AccountsView from '../AccountsView.vue'
import DeleteAccountDialog from '@/components/admin/account/DeleteAccountDialog.vue'
import AccountBulkActionsBar from '@/components/admin/account/AccountBulkActionsBar.vue'

const mocks = vi.hoisted(() => ({
  list: vi.fn(), delete: vi.fn(), batchDelete: vi.fn(),
  showError: vi.fn(), showSuccess: vi.fn(), showInfo: vi.fn()
}))
vi.mock('@/api/admin', () => ({ adminAPI: {
  accounts: {
    list: mocks.list, delete: mocks.delete, batchDelete: mocks.batchDelete,
    getManagementCapabilities: vi.fn().mockResolvedValue({}),
    getBatchTodayStats: vi.fn().mockResolvedValue({ stats: {} }),
    getUpstreamBillingProbeSettings: vi.fn().mockResolvedValue({ enabled: false }),
    listWithEtag: vi.fn().mockResolvedValue({ notModified: true, data: null }),
    getUpstreamBillingRatesWithEtag: vi.fn().mockResolvedValue({ notModified: true, data: null })
  },
  proxies: { getAll: vi.fn().mockResolvedValue([]), listGroups: vi.fn().mockResolvedValue([]) },
  groups: { getAll: vi.fn().mockResolvedValue([]) }
} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ token: 'test', isAdmin: true }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string, params?: object) => params ? `${key}:${JSON.stringify(params)}` : key })
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  localStorage.clear()
  mocks.list.mockImplementation(async (page: number) => ({
    items: [{ id: page, name: `account-${page}`, platform: 'openai', type: 'oauth', status: 'active', extra: {} }],
    total: 2, page, page_size: 1, pages: 2
  }))
  mocks.delete.mockResolvedValue({ message: 'deleted' })
  mocks.batchDelete.mockResolvedValue({ total: 2, success: 2, failed: 0, success_ids: [1, 2] })
})

const mountView = async () => {
  const wrapper = shallowMount(AccountsView, { global: { stubs: {
    AppLayout: { template: '<div><slot /></div>' },
    TablePageLayout: { template: '<div><slot name="table" /><slot name="pagination" /></div>' },
    DataTable: { props: ['data'], template: '<div><div v-for="row in data" :key="row.id"><div data-test="select"><slot name="cell-select" :row="row" /></div><div data-test="actions"><slot name="cell-actions" :row="row" /></div></div></div>' },
    Pagination: { emits: ['update:page'], template: '<button data-test="next" @click="$emit(\'update:page\', 2)">next</button>' },
    DeleteAccountDialog: false,
    BaseDialog: { props: ['show'], template: '<section v-if="show" data-test="dialog"><slot /><slot name="footer" /></section>' }
  } } })
  await flushPromises()
  return wrapper
}

const openSingleDelete = async (wrapper: Awaited<ReturnType<typeof mountView>>) => {
  await wrapper.get('[data-test="actions"]').findAll('button')[1].trigger('click')
}
const confirm = async (wrapper: Awaited<ReturnType<typeof mountView>>) => {
  await wrapper.get('[data-test="dialog"] .btn-danger').trigger('click')
  await flushPromises()
}

describe('account deletion dialog and page wiring', () => {
  it('defaults to keeping proxies and submits the unchecked choice', async () => {
    const wrapper = await mountView()
    await openSingleDelete(wrapper)
    expect(wrapper.get<HTMLInputElement>('[data-test="dialog"] input').element.checked).toBe(false)
    await confirm(wrapper)
    expect(mocks.delete).toHaveBeenCalledWith(1, false)
    expect(wrapper.find('[data-test="dialog"]').exists()).toBe(false)
  })

  it('resets opt-in after cancel and reopening', async () => {
    const wrapper = await mountView()
    await openSingleDelete(wrapper)
    await wrapper.get('[data-test="dialog"] input').setValue(true)
    await wrapper.get('[data-test="dialog"] .btn-secondary').trigger('click')
    expect(mocks.delete).not.toHaveBeenCalled()
    await openSingleDelete(wrapper)
    expect(wrapper.get<HTMLInputElement>('[data-test="dialog"] input').element.checked).toBe(false)
  })

  it('submits checked choice once and locks cancellation while deleting', async () => {
    const wrapper = await mountView()
    let finish!: (value: object) => void
    mocks.delete.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await openSingleDelete(wrapper)
    await wrapper.get('[data-test="dialog"] input').setValue(true)
    await confirm(wrapper)
    expect(wrapper.get<HTMLButtonElement>('[data-test="dialog"] .btn-danger').element.disabled).toBe(true)
    expect(wrapper.get<HTMLButtonElement>('[data-test="dialog"] .btn-secondary').element.disabled).toBe(true)
    wrapper.findComponent(DeleteAccountDialog).vm.$emit('confirm', true)
    wrapper.findComponent(DeleteAccountDialog).vm.$emit('cancel')
    await flushPromises()
    expect(mocks.delete).toHaveBeenCalledTimes(1)
    expect(mocks.delete).toHaveBeenCalledWith(1, true)
    expect(wrapper.find('[data-test="dialog"]').exists()).toBe(true)
    finish({ message: 'deleted', proxy_cleanup: { deleted_ids: [12], skipped: [{ id: 13, reason: 'in use' }] } })
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalledWith('admin.accounts.deleteProxyResult:{"deleted":1,"skipped":1}')
    expect(wrapper.find('[data-test="dialog"]').exists()).toBe(false)
  })

  it('keeps the dialog open and unlocks retry when account deletion fails', async () => {
    const wrapper = await mountView()
    mocks.delete.mockRejectedValueOnce({ message: 'delete failed' })
    await openSingleDelete(wrapper)
    await confirm(wrapper)
    expect(wrapper.find('[data-test="dialog"]').exists()).toBe(true)
    expect(wrapper.get<HTMLButtonElement>('[data-test="dialog"] .btn-danger').element.disabled).toBe(false)
    expect(mocks.showError).toHaveBeenCalledWith('delete failed')
    await confirm(wrapper)
    expect(mocks.delete).toHaveBeenCalledTimes(2)
  })

  it('keeps cross-page bulk targets and only retains failed account selection', async () => {
    const wrapper = await mountView()
    await wrapper.get('[data-test="select"] input').setValue(true)
    await wrapper.get('[data-test="next"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-test="select"] input').setValue(true)
    wrapper.findComponent(AccountBulkActionsBar).vm.$emit('delete')
    await flushPromises()
    expect(mocks.batchDelete).not.toHaveBeenCalled()
    await wrapper.get('[data-test="dialog"] input').setValue(true)
    mocks.batchDelete.mockResolvedValueOnce({
      total: 2, success: 1, failed: 1, success_ids: [1], failed_ids: [2],
      proxy_cleanup: { deleted_ids: [12], skipped: null }
    })
    await confirm(wrapper)
    expect(mocks.batchDelete).toHaveBeenCalledWith([1, 2], true)
    expect(wrapper.findComponent(AccountBulkActionsBar).props('selectedIds')).toEqual([2])
    expect(mocks.showSuccess).toHaveBeenCalledWith('admin.accounts.deleteProxyResult:{"deleted":1,"skipped":0}')
  })
})
