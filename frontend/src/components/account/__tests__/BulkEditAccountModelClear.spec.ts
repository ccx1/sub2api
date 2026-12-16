import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import BulkEditAccountModal from '../BulkEditAccountModal.vue'
import ModelWhitelistSelector from '../ModelWhitelistSelector.vue'

const mocks = vi.hoisted(() => ({
  update: vi.fn(),
  auth: { user: { id: 7 }, isAdmin: true, isSimpleMode: true }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn(), showInfo: vi.fn() }) }))
vi.mock('@/stores/auth', async () => { const { reactive } = await import('vue'); return { useAuthStore: () => reactive(mocks.auth) } })
vi.mock('@/api/admin', () => ({ adminAPI: { proxies: { listGroups: vi.fn().mockResolvedValue([]) }, accounts: {
  bulkUpdate: mocks.update,
  getManagementCapabilities: vi.fn().mockResolvedValue({ web_search_enabled: false }),
  checkMixedChannelRisk: vi.fn().mockResolvedValue({ has_risk: false })
} } }))
vi.mock('@/api/admin/accounts', () => ({ getAntigravityDefaultModelMapping: vi.fn() }))
vi.mock('@/api/admin/vm2apiFeature', () => ({ getVM2APIFeatureSettings: vi.fn().mockResolvedValue({ enabled: false }) }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))

enableAutoUnmount(afterEach)
beforeEach(() => { mocks.update.mockReset().mockResolvedValue({ success: 2, failed: 0 }); mocks.auth.user.id = 7; mocks.auth.isAdmin = true })

function open(mode: 'selected' | 'filtered' = 'selected') {
  return mount(BulkEditAccountModal, {
    props: { show: true, accountIds: mode === 'selected' ? [1, 2] : [], selectedPlatforms: ['openai'], selectedTypes: ['apikey'],
      target: mode === 'selected' ? { mode, accountIds: [1, 2] } : { mode, filters: { platform: 'openai' }, previewCount: 42, selectedPlatforms: ['openai'], selectedTypes: ['apikey'] },
      groups: [], proxies: [] },
    global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' }, ConfirmDialog: true,
      ProxySelector: true, GroupSelector: true, Icon: true } }
  })
}

function clearPrompt(wrapper: ReturnType<typeof open>) {
  return wrapper.findAllComponents({ name: 'ConfirmDialog' }).find(dialog => dialog.props('title') === 'batchUpstreamWhitelist.clearTitle')!
}

async function submitEmpty(wrapper: ReturnType<typeof open>) {
  await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
  await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
  await flushPromises()
}

describe('bulk empty model mapping confirmation', () => {
  it.each(['selected', 'filtered'] as const)('requires explicit confirmation for the complete %s target', async mode => {
    const wrapper = open(mode)
    await submitEmpty(wrapper)
    expect(mocks.update).not.toHaveBeenCalled()
    expect(clearPrompt(wrapper).props('show')).toBe(true)
    clearPrompt(wrapper).vm.$emit('confirm')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledTimes(1)
    if (mode === 'selected') expect(mocks.update).toHaveBeenCalledWith([1, 2], { credentials: { model_mapping: {} } })
    else expect(mocks.update).toHaveBeenCalledWith({ filters: { platform: 'openai' }, credentials: { model_mapping: {} } })
  })

  it('cancels without writing and leaves normal nonempty whitelists independent', async () => {
    const wrapper = open()
    await submitEmpty(wrapper)
    clearPrompt(wrapper).vm.$emit('cancel')
    await flushPromises()
    expect(mocks.update).not.toHaveBeenCalled()
    wrapper.findComponent(ModelWhitelistSelector).vm.$emit('update:modelValue', ['fixture-model'])
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith([1, 2], { credentials: { model_mapping: { 'fixture-model': 'fixture-model' } } })
  })

  it.each(['target', 'admin', 'dialog', 'draft'] as const)('does not reuse confirmation after a %s change', async change => {
    const wrapper = open()
    await submitEmpty(wrapper)
    const prompt = clearPrompt(wrapper)
    if (change === 'target') await wrapper.setProps({ accountIds: [9], target: { mode: 'selected', accountIds: [9] } })
    else if (change === 'admin') { mocks.auth.user.id = 8; await flushPromises() }
    else if (change === 'dialog') { await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }) }
    else { wrapper.findComponent(ModelWhitelistSelector).vm.$emit('update:modelValue', ['new-model']); await flushPromises() }
    prompt.vm.$emit('confirm')
    await flushPromises()
    expect(mocks.update).not.toHaveBeenCalled()
  })
})
