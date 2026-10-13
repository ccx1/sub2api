import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import AccountImportSettingsModal from '../AccountImportSettingsModal.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'
import RandomProxySettings from '@/components/account/RandomProxySettings.vue'
import AccountExecutionSettings from '@/components/account/AccountExecutionSettings.vue'
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: { connections: vi.fn().mockResolvedValue([{ id: 'conn', name: 'VM', enabled: true }]) } }))
import { defaultAccountImportSettings } from '@/api/admin/accountImportSettings'

const { getSettings, saveSettings, getProxies, getGroups, listGroups, showSuccess } = vi.hoisted(() => ({
  getSettings: vi.fn(), saveSettings: vi.fn(), getProxies: vi.fn(), getGroups: vi.fn(), listGroups: vi.fn(), showSuccess: vi.fn()
}))
vi.mock('@/api/admin/accountImportSettings', async importOriginal => ({
  ...await importOriginal<typeof import('@/api/admin/accountImportSettings')>(),
  getAccountImportSettings: getSettings, saveAccountImportSettings: saveSettings
}))
vi.mock('@/api/admin', () => ({ adminAPI: { proxies: { getAll: getProxies, listGroups }, groups: { getAllIncludingInactive: getGroups } } }))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/account/ModelWhitelistSelector.vue', () => ({ default: { name: 'ModelWhitelistSelector', props: ['modelValue'], emits: ['update:modelValue'], template: '<div />' } }))
const BaseDialogStub = defineComponent({
  name: 'BaseDialog', props: ['show'], template: '<section v-if="show"><slot /><slot name="footer" /></section>'
})
const proxies = [
  { id: 7, name: 'Japan', protocol: 'http', host: 'jp.example', port: 8080, status: 'active', country_code: 'JP' },
  { id: 8, name: 'Expired', protocol: 'http', host: 'old.example', port: 8080, status: 'inactive', country_code: 'JP' }
]
const mountModal = () => mount(AccountImportSettingsModal, { props: { show: true }, global: { stubs: { BaseDialog: BaseDialogStub } } })
const enable = (wrapper: ReturnType<typeof mountModal>) => wrapper.get('[data-testid="import-settings-enabled"]').trigger('click')
const submit = (wrapper: ReturnType<typeof mountModal>) => wrapper.get('form').trigger('submit')

describe('AccountImportSettingsModal', () => {
  it('saves VM defaults with local strategy defaults disabled', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'vm2api', connectionId: 'conn' })
    await flushPromises(); await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'conn', codex_ticket_enabled: false, excel_bps_enabled: false, protection_enabled: false, proxy_mode: 'preserve', proxy_id: null })
    expect(saveSettings.mock.lastCall?.[0].extra).not.toHaveProperty('openai_cps_enabled')
    expect(saveSettings.mock.lastCall?.[0].extra).not.toHaveProperty('codex_ticket_enabled')
    wrapper.unmount()
  })
  it('saves, restores and clears Prism defaults as one configuration family', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await enable(wrapper)
    await wrapper.get('[data-testid="import-settings-prism-toggle"]').setValue(true)
    await wrapper.get('[data-testid="import-settings-prism-model-gpt-6-luna"]').setValue(false)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra.openai_prism_browser).toBe(true)
    expect(saveSettings.mock.lastCall?.[0].extra.openai_prism_browser_models).not.toContain('gpt-6-luna')
    getSettings.mockResolvedValue(saveSettings.mock.lastCall?.[0])
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="import-settings-prism-model-gpt-6-luna"]').element.checked).toBe(false)
    await wrapper.get('[data-testid="import-settings-prism-toggle"]').setValue(false)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra).toMatchObject({ openai_prism_browser: false, openai_prism_browser_models: [] })
    wrapper.unmount()
  })
  beforeEach(() => {
    vi.clearAllMocks()
    getSettings.mockReset().mockResolvedValue(defaultAccountImportSettings())
    getProxies.mockReset().mockResolvedValue(proxies)
    getGroups.mockReset().mockResolvedValue([{ id: 3, name: 'Japan pool', platform: 'openai', proxy_count: 1, active_proxy_count: 1 }])
    listGroups.mockReset().mockResolvedValue([{ id: 3, name: 'Japan pool', proxy_count: 1, active_proxy_count: 1 }])
    saveSettings.mockReset().mockImplementation(async settings => settings)
  })

  it('loads disabled defaults and preserves unspecified region and ticket proxy fields', async () => {
    const wrapper = mountModal()
    expect(wrapper.get('[role="status"]').text()).toBe('common.loading')
    expect(wrapper.get('[data-testid="import-settings-save"]').attributes('disabled')).toBeDefined()
    await flushPromises()
    expect(wrapper.text()).toContain('admin.accountImportSettings.disabledHint')
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledWith(defaultAccountImportSettings())
    expect(wrapper.emitted('saved')).toEqual([[]])
    expect(wrapper.emitted('close')).toEqual([[]])
    wrapper.unmount()
  })

  it('saves independent switches, a fixed account proxy, manual region and fixed ticket proxy', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await enable(wrapper)
    await wrapper.get('[aria-labelledby="import-default-protection"]').trigger('click')
    await wrapper.get('[aria-labelledby="import-default-ticket"]').trigger('click')
    await wrapper.get('[aria-labelledby="import-default-excel-bps"]').trigger('click')
    await wrapper.get('[data-testid="import-settings-proxy-mode"]').setValue('fixed')
    expect(wrapper.get('[data-testid="import-settings-save"]').attributes('disabled')).toBeDefined()
    wrapper.getComponent(ProxySelector).vm.$emit('update:modelValue', 7)
    await wrapper.get('[data-testid="import-settings-region-configured"]').setValue(true)
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('manual')
    await wrapper.get('[data-testid="proxy-region-country"]').setValue('JP')
    await wrapper.get('[data-testid="import-settings-ticket-configured"]').setValue(true)
    await wrapper.get('[data-testid="codex-ticket-proxy-fixed"]').setValue(true)
    wrapper.findAllComponents(ProxySelector)[1]!.vm.$emit('update:modelValue', 7)
    await flushPromises()
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledWith({
      enabled: true, protection_enabled: false, codex_ticket_enabled: false, excel_bps_enabled: true,
      execution_mode: 'local', vm2api_connection_id: '',
      excel_bps_options: { models: null, auto_disable_on_403: false, cache_creation_as_input: false, ignore_images: false, ignore_encrypted_content: false, omit_unsupported_tools: false, auto_move_on_403: false, target_group_id: null }, proxy_mode: 'fixed', proxy_id: 7,
      extra: { proxy_region_mode: 'manual', proxy_region_country: 'JP', codex_ticket_proxy_mode: 'fixed', codex_ticket_proxy_id: 7, codex_ticket_proxy_strategy: 'affinity' }
    })
    wrapper.unmount()
  })

  it('saves Excel / BPS sub-options only while the protocol is enabled', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await enable(wrapper)
    expect(wrapper.find('[data-testid="import-settings-excel-bps-all-models"]').exists()).toBe(false)
    await wrapper.get('[aria-labelledby="import-default-excel-bps"]').trigger('click')
    expect((wrapper.get('[data-testid="import-settings-excel-bps-all-models"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('[data-testid="import-settings-excel-bps-all-models"]').setValue(false)
    expect(wrapper.find('[data-testid="import-settings-excel-bps-model-selection"]').exists()).toBe(true)
    await wrapper.get('[data-testid="import-settings-excel-bps-auto-disable-on-403"]').setValue(true)
    await wrapper.get('[data-testid="import-settings-excel-bps-cache-creation-as-input"]').setValue(true)
    await wrapper.get('[data-testid="import-settings-excel-bps-ignore-encrypted-content"]').setValue(true)
    await wrapper.get('[data-testid="import-settings-excel-bps-omit-unsupported-tools"]').setValue(true)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ excel_bps_enabled: true, excel_bps_options: {
      models: ['gpt-6-astra'], auto_disable_on_403: true, cache_creation_as_input: true, ignore_encrypted_content: true, omit_unsupported_tools: true
    } })

    await wrapper.get('[aria-labelledby="import-default-excel-bps"]').trigger('click')
    expect(wrapper.find('[data-testid="import-settings-excel-bps-all-models"]').exists()).toBe(false)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ excel_bps_enabled: false, excel_bps_options: {
      models: null, auto_disable_on_403: false, cache_creation_as_input: false, ignore_encrypted_content: false, omit_unsupported_tools: false
    } })
    wrapper.unmount()
  })

  it.each([
    { key: 'ignore_encrypted_content', testId: 'ignore-encrypted-content' },
    { key: 'omit_unsupported_tools', testId: 'omit-unsupported-tools' }
  ].flatMap(option => [undefined, false, true].map(saved => ({ ...option, saved }))))('loads $key=$saved and persists an independent toggle', async ({ key, testId, saved }) => {
    getSettings.mockResolvedValue({
      ...defaultAccountImportSettings(), enabled: true, excel_bps_enabled: true,
      excel_bps_options: { models: null, auto_disable_on_403: false, cache_creation_as_input: false,
        ...(saved === undefined ? {} : { [key]: saved }) }
    })
    const wrapper = mountModal()
    await flushPromises()
    const checkbox = wrapper.get('[data-testid="import-settings-excel-bps-' + testId + '"]')
    expect((checkbox.element as HTMLInputElement).checked).toBe(saved === true)
    await checkbox.setValue(saved !== true)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].excel_bps_options[key]).toBe(saved !== true)
    const otherKey = key === 'ignore_encrypted_content' ? 'omit_unsupported_tools' : 'ignore_encrypted_content'
    expect(saveSettings.mock.lastCall?.[0].excel_bps_options[otherKey]).toBe(false)
    getSettings.mockResolvedValue(saveSettings.mock.lastCall?.[0])
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect((wrapper.get('[data-testid="import-settings-excel-bps-' + testId + '"]').element as HTMLInputElement).checked).toBe(saved !== true)
    wrapper.unmount()
  })

  it('saves a default country for billing region fallback', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await enable(wrapper)
    await wrapper.get('[data-testid="import-settings-region-configured"]').setValue(true)
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('billing')
    await wrapper.get('[data-testid="import-settings-region-fallback-country"]').setValue('JP')
    await flushPromises()
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledWith({ ...defaultAccountImportSettings(), enabled: true, extra: {
      proxy_region_mode: 'billing', proxy_region_country: '', proxy_region_fallback_country: 'JP'
    } })
    wrapper.unmount()
  })

  it('writes a complete random default while retaining omitted region semantics', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await enable(wrapper)
    await wrapper.get('[data-testid="import-settings-proxy-mode"]').setValue('random')
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledWith({ ...defaultAccountImportSettings(), enabled: true, proxy_mode: 'random', extra: {
      random_proxy_pool_scope: 'all', random_proxy_pool_ids: [], random_proxy_group_id: null,
      random_proxy_empty_pool_policy: 'reject', random_proxy_max_reuse_minutes: 0, random_proxy_region_fallback: 'pool'
    } })
    wrapper.unmount()
  })

  it('retains the legacy reuse value, validates invalid input and saves emitted updates', async () => {
    getSettings.mockResolvedValue({ ...defaultAccountImportSettings(), enabled: true, proxy_mode: 'random', extra: { random_proxy_max_reuse_minutes: 15 } })
    const wrapper = mountModal()
    await flushPromises()
    const random = wrapper.getComponent(RandomProxySettings)
    expect(random.props('maxReuseMinutes')).toBe(15)
    random.vm.$emit('update:maxReuseMinutes', -1)
    await flushPromises()
    await submit(wrapper)
    expect(saveSettings).not.toHaveBeenCalled()
    random.vm.$emit('update:maxReuseMinutes', 30)
    await flushPromises()
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.calls[0]?.[0].extra.random_proxy_max_reuse_minutes).toBe(30)
    wrapper.unmount()
  })

  it.each(['settings', 'proxies'])('prevents saving after %s load failure and allows retry', async failing => {
    const request = failing === 'settings' ? getSettings : getProxies
    request.mockRejectedValueOnce(new Error('unavailable'))
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain(failing === 'settings' ? 'loadFailed' : 'proxiesLoadFailed')
    expect(wrapper.get('[data-testid="import-settings-save"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('form').exists()).toBe(false)
    await wrapper.get('[data-testid="import-settings-retry"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('form').exists()).toBe(true)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('blocks unavailable fixed proxies and empty explicitly selected pools', async () => {
    getSettings.mockResolvedValue({ ...defaultAccountImportSettings(), enabled: true, proxy_mode: 'fixed', proxy_id: 8 })
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.get('[data-testid="import-settings-save"]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('admin.accountImportSettings.fixedProxyRequired')
    await wrapper.get('[data-testid="import-settings-proxy-mode"]').setValue('random')
    await wrapper.get('[data-testid="random-proxy-scope"]').setValue('selected')
    await submit(wrapper)
    expect(saveSettings).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('admin.accounts.randomProxyPoolRequired')
    wrapper.unmount()
  })

  it('blocks group saving during loading and after failure, then recovers through group retry', async () => {
    getSettings.mockResolvedValue({ ...defaultAccountImportSettings(), enabled: true, proxy_mode: 'random', extra: { random_proxy_pool_scope: 'group', random_proxy_group_id: 3 } })
    let rejectGroups!: (reason: Error) => void
    getGroups.mockReturnValueOnce(new Promise((_, reject) => { rejectGroups = reject }))
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.get('[data-testid="import-settings-save"]').attributes('disabled')).toBeDefined()
    rejectGroups(new Error('failed'))
    await flushPromises()
    expect(wrapper.get('[data-testid="import-settings-save"]').attributes('disabled')).toBeDefined()
    getGroups.mockResolvedValue([{ id: 3, name: 'Japan pool', platform: 'openai', proxy_count: 1, active_proxy_count: 1 }])
    await wrapper.get('[data-testid="import-settings-retry"]').trigger('click')
    await flushPromises()
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.calls[0]?.[0].extra).toMatchObject({ random_proxy_pool_scope: 'group', random_proxy_group_id: 3 })
    wrapper.unmount()
  })

  it('removes only region and ticket defaults when restoring their unspecified choices', async () => {
    getSettings.mockResolvedValue({ ...defaultAccountImportSettings(), enabled: true, extra: {
      proxy_region_mode: 'manual', proxy_region_country: 'JP', proxy_region_fallback_country: 'PH', codex_ticket_proxy_mode: 'account', codex_ticket_proxy_id: 0, codex_ticket_proxy_strategy: 'affinity'
    } })
    const wrapper = mountModal()
    await flushPromises()
    await wrapper.get('[data-testid="import-settings-region-configured"]').setValue(false)
    await wrapper.get('[data-testid="import-settings-ticket-configured"]').setValue(false)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledWith({ ...defaultAccountImportSettings(), enabled: true })
    wrapper.unmount()
  })

  it('locks duplicate saves and close while pending, retains changes after failure and retries', async () => {
    let rejectSave!: (reason: Error) => void
    saveSettings.mockReturnValueOnce(new Promise((_, reject) => { rejectSave = reject }))
    const wrapper = mountModal()
    await flushPromises()
    await enable(wrapper)
    await submit(wrapper)
    await submit(wrapper)
    wrapper.getComponent(BaseDialogStub).vm.$emit('close')
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(saveSettings).toHaveBeenCalledOnce()
    expect(wrapper.get('[data-testid="import-settings-fields"]').attributes('disabled')).toBeDefined()
    rejectSave(new Error('Save unavailable'))
    await flushPromises()
    expect(wrapper.text()).toContain('Save unavailable')
    expect(wrapper.get('[data-testid="import-settings-enabled"]').attributes('aria-checked')).toBe('true')
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledTimes(2)
    expect(wrapper.emitted('saved')).toEqual([[]])
    wrapper.unmount()
  })
})
