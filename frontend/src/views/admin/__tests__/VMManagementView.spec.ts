import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'
import VMManagementView from '../VMManagementView.vue'
import { vm2apiAPI, type VM2APIConnection } from '@/api/admin/vm2api'

vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: {
    props: ['show', 'title', 'showCloseButton'],
    emits: ['close'],
    template: '<section v-if="show" role="dialog"><h2>{{ title }}</h2><slot /><slot name="footer" /></section>'
  }
}))
vi.mock('@/components/icons/Icon.vue', () => ({ default: { template: '<span />' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: {
  connections: vi.fn(), saveConnection: vi.fn(), deleteConnection: vi.fn(), testConnection: vi.fn()
} }))

const sample = (): VM2APIConnection => ({
  id: 'conn-1', name: 'Primary Docker', base_url: 'https://vm.example.test',
  tenant_user_id: 'tenant-a', runtime_type: 'docker', proxy_id: 'proxy-a',
  management_key_set: true, enabled: true
})
const deferred = <T>() => {
  let resolve!: (result: T) => void
  const promise = new Promise<T>(yes => { resolve = yes })
  return { promise, resolve }
}
const wrappers: VueWrapper[] = []
const create = () => {
  const wrapper = mount(VMManagementView)
  wrappers.push(wrapper)
  return wrapper
}
async function fillCreate(wrapper: VueWrapper) {
  await wrapper.get('[data-testid="vm-add"]').trigger('click')
  await wrapper.get('[data-testid="vm-name"]').setValue('New KVM')
  await wrapper.get('[data-testid="vm-address"]').setValue('https://kvm.example.test')
  await wrapper.get('[data-testid="vm-tenant"]').setValue('tenant-new')
  await wrapper.get('[data-testid="vm-runtime"]').setValue('kvm')
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(vm2apiAPI.connections).mockResolvedValue([sample()])
  vi.mocked(vm2apiAPI.saveConnection).mockImplementation(async connection => ({ ...connection, id: connection.id || 'new-id', management_key: undefined, management_key_set: true }))
  vi.mocked(vm2apiAPI.deleteConnection).mockResolvedValue({ deleted: true })
  vi.mocked(vm2apiAPI.testConnection).mockResolvedValue({ ok: true })
})
afterEach(() => { wrappers.splice(0).forEach(wrapper => wrapper.unmount()) })

describe('VM management', () => {
  it('lists legacy VM and CPS types while hiding VM-only values on CPS rows', async () => {
    vi.mocked(vm2apiAPI.connections).mockResolvedValue([sample(), { ...sample(), id: 'cps', name: 'CPS', provider: 'cps' }])
    const wrapper = create(); await flushPromises()
    expect(wrapper.get('[data-testid="vm-row-conn-1"] [data-testid="hosting-provider-label"]').text()).toBe('vm2api.providers.vm2api')
    const cps = wrapper.get('[data-testid="vm-row-cps"]')
    expect(cps.get('[data-testid="hosting-provider-label"]').text()).toBe('vm2api.providers.cps')
    expect(cps.text()).not.toContain('tenant-a')
    expect(cps.text()).not.toContain('Docker')
  })
  it('creates CPS using its deployment administrator key without VM fields', async () => {
    const wrapper = create(); await flushPromises()
    await fillCreate(wrapper)
    await wrapper.get('[data-testid="vm-proxy"]').setValue('old-proxy')
    await wrapper.get('[data-testid="hosting-provider"]').setValue('cps')
    for (const field of ['vm-tenant', 'vm-runtime', 'vm-proxy']) expect(wrapper.find(`[data-testid="${field}"]`).exists()).toBe(false)
    expect(wrapper.text()).toContain('vm2api.cpsAdminKeyHint')
    await wrapper.get('#vm-connection-form').trigger('submit'); await flushPromises()
    expect(vm2apiAPI.saveConnection).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="vm-key"]').setValue('synthetic-admin-key')
    await wrapper.get('#vm-connection-form').trigger('submit'); await flushPromises()
    expect(vm2apiAPI.saveConnection).toHaveBeenCalledWith(expect.objectContaining({ provider: 'cps', management_key: 'synthetic-admin-key', tenant_user_id: '', runtime_type: 'docker', proxy_id: '' }))
    expect(wrapper.text()).not.toContain('synthetic-admin-key')
  })
  it('locks an existing CPS type, preserves an empty secret and keeps all connection actions', async () => {
    const cps: VM2APIConnection = { ...sample(), id: 'cps', provider: 'cps', tenant_user_id: '', runtime_type: 'docker', proxy_id: '' }
    vi.mocked(vm2apiAPI.connections).mockResolvedValue([cps])
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-edit-cps"]').trigger('click')
    expect(wrapper.get('[data-testid="hosting-provider"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-testid="vm-tenant"]').exists()).toBe(false)
    await wrapper.get('#vm-connection-form').trigger('submit'); await flushPromises()
    expect(vm2apiAPI.saveConnection).toHaveBeenLastCalledWith(cps)
    await wrapper.get('[data-testid="vm-toggle-cps"]').trigger('click'); await flushPromises()
    expect(vm2apiAPI.saveConnection).toHaveBeenLastCalledWith({ ...cps, enabled: false })
    await wrapper.get('[data-testid="vm-test-cps"]').trigger('click'); await flushPromises()
    expect(vm2apiAPI.testConnection).toHaveBeenCalledWith('cps')
    await wrapper.get('[data-testid="vm-delete-cps"]').trigger('click')
    await wrapper.get('[data-testid="vm-delete-confirm"]').trigger('click'); await flushPromises()
    expect(vm2apiAPI.deleteConnection).toHaveBeenCalledWith('cps')
  })
  it('loads and lists the connection name, service URL, tenant, runtime and status', async () => {
    const request = deferred<VM2APIConnection[]>()
    vi.mocked(vm2apiAPI.connections).mockReturnValueOnce(request.promise)
    const wrapper = create(); await nextTick()
    expect(wrapper.get('[role="status"]').text()).toBe('common.loading')
    expect(wrapper.get('[data-testid="vm-add"]').attributes('disabled')).toBeDefined()
    request.resolve([sample()]); await flushPromises()
    const row = wrapper.get('[data-testid="vm-row-conn-1"]')
    for (const value of ['Primary Docker', 'https://vm.example.test', 'tenant-a', 'Docker', 'common.enabled']) {
      expect(row.text()).toContain(value)
    }
  })

  it('shows load errors and retries into an empty state without losing the add action', async () => {
    vi.mocked(vm2apiAPI.connections).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([])
    const wrapper = create(); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('offline')
    expect(wrapper.get('[data-testid="vm-add"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="vm-retry"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid="vm-empty"]').text()).toContain('vm2api.noConnections')
    expect(wrapper.get('[data-testid="vm-add"]').attributes('disabled')).toBeUndefined()
  })

  it('requires a new management key, then creates a connection from the top add button', async () => {
    const wrapper = create(); await flushPromises()
    await fillCreate(wrapper)
    const key = wrapper.get('[data-testid="vm-key"]')
    expect(key.attributes('type')).toBe('password')
    expect(key.attributes('required')).toBeDefined()
    await wrapper.get('#vm-connection-form').trigger('submit'); await flushPromises()
    expect(vm2apiAPI.saveConnection).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toBe('vm2api.keyRequired')
    await key.setValue('test-only-secret')
    await wrapper.get('#vm-connection-form').trigger('submit'); await flushPromises()
    expect(vm2apiAPI.saveConnection).toHaveBeenCalledWith(expect.objectContaining({
      id: '', name: 'New KVM', runtime_type: 'kvm', tenant_user_id: 'tenant-new', management_key: 'test-only-secret'
    }))
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="vm-row-new-id"]').text()).toContain('New KVM')
    expect(wrapper.text()).not.toContain('test-only-secret')
  })

  it('validates missing names, invalid service schemes and missing tenants before saving', async () => {
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-add"]').trigger('click')
    await wrapper.get('#vm-connection-form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toBe('vm2api.nameRequired')
    await wrapper.get('[data-testid="vm-name"]').setValue('VM')
    await wrapper.get('[data-testid="vm-address"]').setValue('ftp://vm.example.test')
    await wrapper.get('#vm-connection-form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toBe('vm2api.addressInvalid')
    await wrapper.get('[data-testid="vm-address"]').setValue('https://vm.example.test')
    await wrapper.get('#vm-connection-form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toBe('vm2api.tenantRequired')
    expect(vm2apiAPI.saveConnection).not.toHaveBeenCalled()
  })

  it('edits an existing connection and omits an empty key to preserve its stored secret', async () => {
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-edit-conn-1"]').trigger('click')
    expect(wrapper.get('[data-testid="vm-key"]').attributes('required')).toBeUndefined()
    expect(wrapper.get('[data-testid="vm-key"]').attributes('placeholder')).toBe('vm2api.keyPreserve')
    expect((wrapper.get('[data-testid="vm-key"]').element as HTMLInputElement).value).toBe('')
    await wrapper.get('[data-testid="vm-name"]').setValue('Renamed')
    await wrapper.get('#vm-connection-form').trigger('submit'); await flushPromises()
    expect(vm2apiAPI.saveConnection).toHaveBeenCalledWith({ ...sample(), name: 'Renamed' })
    expect(vi.mocked(vm2apiAPI.saveConnection).mock.lastCall?.[0]).not.toHaveProperty('management_key')
    expect(wrapper.get('[data-testid="vm-row-conn-1"]').text()).toContain('Renamed')
  })

  it('locks save and dialog cancellation during submission and prevents duplicate requests', async () => {
    const request = deferred<VM2APIConnection>()
    vi.mocked(vm2apiAPI.saveConnection).mockReturnValueOnce(request.promise)
    const wrapper = create(); await flushPromises()
    await fillCreate(wrapper)
    await wrapper.get('[data-testid="vm-key"]').setValue('test-only-secret')
    await wrapper.get('#vm-connection-form').trigger('submit')
    await wrapper.get('#vm-connection-form').trigger('submit')
    expect(vm2apiAPI.saveConnection).toHaveBeenCalledOnce()
    expect(wrapper.get('[data-testid="vm-save"]').attributes('disabled')).toBeDefined()
    const cancel = wrapper.findAll('[role="dialog"] button').find(button => button.text() === 'common.cancel')!
    expect(cancel.attributes('disabled')).toBeDefined()
    request.resolve({ ...sample(), id: 'new-id' }); await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('keeps edits in the dialog on save failure and leaves the stored row unchanged', async () => {
    vi.mocked(vm2apiAPI.saveConnection).mockRejectedValueOnce(new Error('connection already bound'))
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-edit-conn-1"]').trigger('click')
    await wrapper.get('[data-testid="vm-name"]').setValue('Unsaved')
    await wrapper.get('#vm-connection-form').trigger('submit'); await flushPromises()
    expect(wrapper.get('[role="dialog"] [role="alert"]').text()).toBe('connection already bound')
    expect((wrapper.get('[data-testid="vm-name"]').element as HTMLInputElement).value).toBe('Unsaved')
    expect(wrapper.get('[data-testid="vm-row-conn-1"]').text()).toContain('Primary Docker')
    expect(wrapper.get('[data-testid="vm-save"]').attributes('disabled')).toBeUndefined()
  })

  it('only updates enabled status after successful saving and retains state on failure', async () => {
    vi.mocked(vm2apiAPI.saveConnection).mockRejectedValueOnce(new Error('save offline'))
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-toggle-conn-1"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('save offline')
    expect(wrapper.get('[data-testid="vm-row-conn-1"]').text()).toContain('common.enabled')
    await wrapper.get('[data-testid="vm-toggle-conn-1"]').trigger('click'); await flushPromises()
    expect(vm2apiAPI.saveConnection).toHaveBeenLastCalledWith({ ...sample(), enabled: false })
    expect(wrapper.get('[data-testid="vm-row-conn-1"]').text()).toContain('common.disabled')
  })

  it('shows connection test failures and allows retry with success feedback', async () => {
    vi.mocked(vm2apiAPI.testConnection).mockRejectedValueOnce(new Error('invalid technical tenant'))
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-test-conn-1"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('invalid technical tenant')
    await wrapper.get('[data-testid="vm-test-conn-1"]').trigger('click'); await flushPromises()
    expect(vm2apiAPI.testConnection).toHaveBeenLastCalledWith('conn-1')
    expect(wrapper.get('[role="status"]').text()).toContain('vm2api.testPassed')
  })

  it('does not delete until confirmed and supports cancelling the confirmation', async () => {
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-delete-conn-1"]').trigger('click')
    expect(wrapper.get('[role="dialog"]').text()).toContain('vm2api.deleteHint')
    expect(vm2apiAPI.deleteConnection).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="vm-delete-cancel"]').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="vm-row-conn-1"]').exists()).toBe(true)
    expect(vm2apiAPI.deleteConnection).not.toHaveBeenCalled()
  })

  it('deletes once on confirmation and locks cancel and repeated clicks during the request', async () => {
    const request = deferred<{ deleted: boolean }>()
    vi.mocked(vm2apiAPI.deleteConnection).mockReturnValueOnce(request.promise)
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-delete-conn-1"]').trigger('click')
    await wrapper.get('[data-testid="vm-delete-confirm"]').trigger('click')
    await wrapper.get('[data-testid="vm-delete-confirm"]').trigger('click')
    expect(vm2apiAPI.deleteConnection).toHaveBeenCalledOnce()
    expect(vm2apiAPI.deleteConnection).toHaveBeenCalledWith('conn-1')
    expect(wrapper.get('[data-testid="vm-delete-cancel"]').attributes('disabled')).toBeDefined()
    request.resolve({ deleted: true }); await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="vm-row-conn-1"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="vm-empty"]').exists()).toBe(true)
    expect(wrapper.get('[role="status"]').text()).toBe('vm2api.deleted')
  })

  it('keeps the connection and displays a blocked-delete failure in the confirmation dialog', async () => {
    vi.mocked(vm2apiAPI.deleteConnection).mockRejectedValueOnce(new Error('connection referenced by import defaults'))
    const wrapper = create(); await flushPromises()
    await wrapper.get('[data-testid="vm-delete-conn-1"]').trigger('click')
    await wrapper.get('[data-testid="vm-delete-confirm"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="dialog"] [role="alert"]').text()).toBe('connection referenced by import defaults')
    expect(wrapper.find('[data-testid="vm-row-conn-1"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="vm-delete-confirm"]').attributes('disabled')).toBeUndefined()
  })
})
