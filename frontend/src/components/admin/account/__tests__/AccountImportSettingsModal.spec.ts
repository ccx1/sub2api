import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import AccountImportSettingsModal from '../AccountImportSettingsModal.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'
import RandomProxySettings from '@/components/account/RandomProxySettings.vue'
import AccountExecutionSettings from '@/components/account/AccountExecutionSettings.vue'
vi.mock('@/api/admin/vm2apiFeature', () => ({ getVM2APIFeatureSettings: vi.fn().mockResolvedValue({ enabled: true }) }))
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: { connections: vi.fn().mockResolvedValue([{ id: 'conn', name: 'VM', enabled: true }, { id: 'cps', name: 'CPS', provider: 'cps', enabled: true }]) } }))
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
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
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
  it('keeps VM image model defaults editable while explaining local-only reasoning', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'vm2api', connectionId: 'conn' })
    await wrapper.vm.$nextTick()
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('[data-testid="model-image-models"]').setValue('vm-vision')
    expect(wrapper.get('[data-testid="model-reasoning-content"]').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('admin.accounts.modelCapabilities.reasoningVMHint')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ execution_mode: 'vm2api', extra: { image_input_models: ['vm-vision'] } })
    wrapper.unmount()
  })
  it('saves and restores explicit model capability defaults, including clearing and false', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('[data-testid="model-image-models"]').setValue('vision-model')
    await wrapper.get('[data-testid="model-reasoning-content"]').setValue('enabled')
    await submit(wrapper); await flushPromises()
    const saved = saveSettings.mock.lastCall?.[0]
    expect(saved.extra).toMatchObject({ image_input_models: ['vision-model'], openai_chat_reasoning_content: true })
    wrapper.unmount(); getSettings.mockResolvedValue(saved)
    const reopened = mountModal(); await flushPromises()
    expect((reopened.get('[data-testid="model-image-models"]').element as HTMLTextAreaElement).value).toBe('vision-model')
    await reopened.get('[data-testid="model-image-models"]').setValue('')
    await reopened.get('[data-testid="model-reasoning-content"]').setValue('disabled')
    await submit(reopened); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra).toMatchObject({ image_input_models: [], openai_chat_reasoning_content: false })
    reopened.unmount()
  })
  it('saves explicit OAuth scheduling and adopted TTL defaults then restores them', async () => {
    const wrapper=mountModal();await flushPromises();await enable(wrapper)
    await wrapper.get('[data-testid="json_import_auto_schedule-openai"]').setValue(false)
    await wrapper.get('[data-testid="two_fa_login_auto_schedule-openai"]').setValue(false)
    await wrapper.get('[data-testid="two_fa_login_auto_schedule-openai"]').setValue(true)
    await wrapper.get('[data-testid="request-cache-ttl"]').setValue(true)
    await submit(wrapper);await flushPromises()
    const payload=saveSettings.mock.lastCall?.[0]
    expect(payload).toMatchObject({json_import_auto_schedule:{openai:false},two_fa_login_auto_schedule:{openai:true},extra:{cache_ttl_billing_from_request:true}})
    wrapper.unmount();getSettings.mockResolvedValueOnce(payload)
    const restored=mountModal();await flushPromises()
    expect((restored.get('[data-testid="json_import_auto_schedule-openai"]').element as HTMLInputElement).checked).toBe(false)
    expect((restored.get('[data-testid="request-cache-ttl"]').element as HTMLInputElement).checked).toBe(true)
    restored.unmount()
  })
  it('keeps a manual header row input mounted while storing normalized names', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="import-header-override-mode"]').setValue('enabled')
    const add = wrapper.findAll('button').find(button => button.text() === 'admin.accounts.headerOverride.addRow')!
    await add.trigger('click')
    const input = wrapper.get('input[placeholder="admin.accounts.headerOverride.namePlaceholder"]')
    const element = input.element
    await input.setValue('X')
    expect(wrapper.get('input[placeholder="admin.accounts.headerOverride.namePlaceholder"]').element).toBe(element)
    await input.setValue('X-Custom')
    await wrapper.get('[data-testid="header-override-value"]').setValue('literal')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].credentials.header_overrides).toEqual({ 'x-custom': 'literal' })
    wrapper.unmount()
  })
  it('preserves missing header defaults and round-trips explicit templates without dropping other credentials', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    expect((wrapper.get('[data-testid="import-header-override-mode"]').element as HTMLSelectElement).value).toBe('preserve')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].credentials ?? {}).not.toHaveProperty('header_override_enabled')
    expect(saveSettings.mock.lastCall?.[0].credentials ?? {}).not.toHaveProperty('header_overrides')
    await wrapper.get('[data-testid="qwen-session-cache"]').setValue('enabled')
    await wrapper.get('[data-testid="import-header-override-mode"]').setValue('enabled')
    await wrapper.get('[data-testid="header-override-variable-user_id"]').trigger('click')
    await submit(wrapper); await flushPromises()
    const saved = saveSettings.mock.lastCall?.[0]
    expect(saved.credentials).toEqual({ qwen_session_cache_enabled: true, header_override_enabled: true, header_overrides: { 'x-gateway-user-id': '{{user_id}}' } })
    getSettings.mockResolvedValue(saved)
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
    expect((wrapper.get('[data-testid="import-header-override-mode"]').element as HTMLSelectElement).value).toBe('enabled')
    expect((wrapper.get('[data-testid="header-override-value"]').element as HTMLInputElement).value).toBe('{{user_id}}')
    await wrapper.get('[data-testid="import-header-override-mode"]').setValue('disabled')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].credentials).toEqual({ qwen_session_cache_enabled: true, header_override_enabled: false, header_overrides: {} })
    await wrapper.get('[data-testid="import-header-override-mode"]').setValue('preserve')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].credentials).toEqual({ qwen_session_cache_enabled: true })
    wrapper.unmount()
  })

  it('blocks unknown header templates and keeps defaults inactive when import settings are disabled', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="import-header-override-mode"]').setValue('enabled')
    await wrapper.get('[data-testid="header-override-variable-user_id"]').trigger('click')
    await wrapper.get('[data-testid="header-override-value"]').setValue('{{unknown}}')
    saveSettings.mockClear()
    await submit(wrapper); await flushPromises()
    expect(saveSettings).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('admin.accounts.headerOverride.invalidVariable')
    await wrapper.get('[data-testid="header-override-value"]').setValue('{{user_id}}')
    await enable(wrapper)
    expect(wrapper.get('[data-testid="import-header-override-mode"]').attributes('disabled')).toBeDefined()
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ enabled: false })
    wrapper.unmount()
  })
  it('saves and reopens group-sync defaults and clears them when probing is disabled', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    expect(wrapper.get('[data-testid="import-upstream-group-sync"]').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('[data-testid="import-upstream-billing-probe"]').attributes('aria-checked')).toBe('false')
    await wrapper.get('[data-testid="import-upstream-group-sync"]').trigger('click')
    expect(wrapper.get('[data-testid="import-upstream-billing-probe"]').attributes('aria-checked')).toBe('true')
    await submit(wrapper); await flushPromises()
    const saved = saveSettings.mock.lastCall?.[0]
    expect(saved).toMatchObject({ upstream_billing_probe_enabled: true, upstream_billing_group_sync_enabled: true })
    getSettings.mockResolvedValue(saved)
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
    expect(wrapper.get('[data-testid="import-upstream-group-sync"]').attributes('aria-checked')).toBe('true')
    await wrapper.get('[data-testid="import-upstream-billing-probe"]').trigger('click')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ upstream_billing_probe_enabled: false, upstream_billing_group_sync_enabled: false })
    wrapper.unmount()
  })
  it('round-trips optional passthrough defaults and clears its filter when disabled', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="import-openai-passthrough-model-filter"]').setValue('enabled')
    await submit(wrapper); await flushPromises()
    const saved = saveSettings.mock.lastCall?.[0]
    expect(saved.extra).toMatchObject({ openai_passthrough_model_filter: true })
    expect(saved.extra).not.toHaveProperty('openai_passthrough')
    expect(saved.credentials ?? {}).not.toHaveProperty('model_mapping')
    getSettings.mockResolvedValue(saved)
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
    expect((wrapper.get('[data-testid="import-openai-passthrough-model-filter"]').element as HTMLSelectElement).value).toBe('enabled')
    await wrapper.get('[data-testid="import-openai-passthrough"]').setValue('disabled')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra).toMatchObject({ openai_passthrough: false, openai_passthrough_model_filter: false })
    await wrapper.get('[data-testid="import-openai-passthrough"]').setValue('preserve')
    await wrapper.get('[data-testid="import-openai-passthrough-model-filter"]').setValue('preserve')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra).not.toHaveProperty('openai_passthrough_model_filter')
    wrapper.unmount()
  })
  it('persists and reloads the native OpenAI RPM default including zero', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="openai-rpm-limit"]').setValue('12')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].openai_rpm_limit).toBe(12)
    getSettings.mockResolvedValue(saveSettings.mock.lastCall?.[0])
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
    expect((wrapper.get('[data-testid="openai-rpm-limit"]').element as HTMLInputElement).value).toBe('12')
    await wrapper.get('[data-testid="openai-rpm-limit"]').setValue('0')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].openai_rpm_limit).toBe(0)
    wrapper.unmount()
  })
  it('round-trips independent Qwen defaults with preserve and explicit false', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="qwen-session-cache"]').setValue('enabled')
    await wrapper.get('[data-testid="qwen-strict-affinity"]').setValue('disabled')
    await submit(wrapper); await flushPromises()
    const saved = saveSettings.mock.lastCall?.[0]
    expect(saved.credentials).toEqual({ qwen_session_cache_enabled: true, qwen_strict_session_affinity: false })
    getSettings.mockResolvedValue(saved)
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
    expect((wrapper.get('[data-testid="qwen-session-cache"]').element as HTMLSelectElement).value).toBe('enabled')
    await wrapper.get('[data-testid="qwen-session-cache"]').setValue('preserve')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].credentials).toEqual({ qwen_strict_session_affinity: false })
    wrapper.unmount()
  })
  it('saves and reloads search and explicit cache defaults without mixing their maps', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="gateway-search-mode"]').setValue('enabled')
    await wrapper.get('[data-testid="gateway-cache-mode"]').setValue('enabled')
    await wrapper.get('[data-testid="gateway-cache-ttl"]').setValue('3600')
    await submit(wrapper); await flushPromises()
    const saved = saveSettings.mock.lastCall?.[0]
    expect(saved).toMatchObject({ extra: { web_search_emulation: 'enabled' }, credentials: { explicit_cache_upstream: true, explicit_cache_upstream_max_ttl_seconds: 3600 } })
    getSettings.mockResolvedValue(saved)
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
    expect((wrapper.get('[data-testid="gateway-cache-ttl"]').element as HTMLInputElement).value).toBe('3600')
    await wrapper.get('[data-testid="gateway-cache-mode"]').setValue('disabled')
    await wrapper.get('[data-testid="gateway-search-mode"]').setValue('preserve')
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra).not.toHaveProperty('web_search_emulation')
    expect(saveSettings.mock.lastCall?.[0].credentials).toEqual({ explicit_cache_upstream: false, explicit_cache_upstream_max_ttl_seconds: null })
    wrapper.unmount()
  })
  it('persists image tiers and model cooldown defaults and reloads them', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="import-image-size-tier-4K"]').setValue(false)
    await wrapper.get('[data-testid="import-error-rules-configured"]').setValue(true)
    await wrapper.get('[data-testid="temp-rules-enabled"]').setValue(true)
    const add = wrapper.findAll('button').find(button => button.text() === 'admin.accounts.errorRules.add')
    expect(add).toBeDefined(); await add!.trigger('click')
    await wrapper.get('[data-testid="temp-rules-stream"]').setValue('after_stream')
    await wrapper.get('[data-testid="temp-rules-count"]').setValue(3)
    await wrapper.get('[data-testid="temp-rules-window"]').setValue(10)
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({extra: {openai_image_size_tiers: ['1K', '2K']}, error_rules: {enabled: true, rules: [{error_code: 503, keywords: ['overloaded'], duration_minutes: 5, scope: 'model'}]}})
    getSettings.mockResolvedValue(saveSettings.mock.lastCall?.[0])
    await wrapper.setProps({show: false}); await wrapper.setProps({show: true}); await flushPromises()
    expect((wrapper.get('[data-testid="import-image-size-tier-4K"]').element as HTMLInputElement).checked).toBe(false)
    expect((wrapper.get('[data-testid="temp-rules-enabled"]').element as HTMLInputElement).checked).toBe(true)
    expect((wrapper.get('[data-testid="temp-rules-stream"]').element as HTMLSelectElement).value).toBe('after_stream')
    expect((wrapper.get('[data-testid="temp-rules-count"]').element as HTMLInputElement).value).toBe('3')
    expect((wrapper.get('[data-testid="temp-rules-window"]').element as HTMLInputElement).value).toBe('10')
    wrapper.unmount()
  })
  it('saves and reloads independent Vertex quota defaults with explicit zero and false', async () => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="quota-select-quota_daily_limit"]').setValue(true)
    await wrapper.get('[data-testid="quota-value-quota_daily_limit"]').setValue('0')
    await wrapper.get('[data-testid="quota-select-quota_notify_daily_enabled"]').setValue(true)
    await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra).toMatchObject({ quota_daily_limit: 0, quota_notify_daily_enabled: false })
    expect(saveSettings.mock.lastCall?.[0].extra).not.toHaveProperty('quota_weekly_limit')
    getSettings.mockResolvedValue(saveSettings.mock.lastCall?.[0])
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true }); await flushPromises()
    expect((wrapper.get('[data-testid="quota-select-quota_daily_limit"]').element as HTMLInputElement).checked).toBe(true)
    expect((wrapper.get('[data-testid="quota-value-quota_daily_limit"]').element as HTMLInputElement).value).toBe('0')
    wrapper.unmount()
  })
  it('keeps VM management actions out of import defaults', async () => {
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.find('details').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('vm2api.connectionsTitle')
    expect(wrapper.text()).not.toContain('vm2api.addConnection')
    wrapper.unmount()
  })
  it.each(['conn', 'cps'])('saves external connection %s defaults with local strategy defaults disabled', async connectionId => {
    const wrapper = mountModal(); await flushPromises(); await enable(wrapper)
    await wrapper.get('[data-testid="import-upstream-group-sync"]').trigger('click')
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'vm2api', connectionId })
    await flushPromises(); await submit(wrapper); await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: connectionId, codex_ticket_enabled: false, excel_bps_enabled: false, protection_enabled: false, upstream_billing_probe_enabled: false, upstream_billing_group_sync_enabled: false, proxy_mode: 'preserve', proxy_id: null })
    expect(saveSettings.mock.lastCall?.[0].extra).toEqual({ openai_prism_browser: false })
    wrapper.unmount()
  })
  it('reloads VM defaults and allows independently enabling local ticket and BPS switches', async () => {
    getSettings.mockResolvedValue({ ...defaultAccountImportSettings(), enabled: true, extra: { openai_request_timezone: 'Asia/Shanghai' } })
    const wrapper = mountModal()
    await flushPromises()
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'vm2api', connectionId: 'conn' })
    await flushPromises()
    await submit(wrapper)
    await flushPromises()
    const vmSettings = saveSettings.mock.lastCall?.[0]
    expect(vmSettings.extra).toEqual({ openai_request_timezone: 'Asia/Shanghai', openai_prism_browser: false })
    getSettings.mockResolvedValue(vmSettings)
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.get('[aria-labelledby="import-default-ticket"]').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('[data-testid="import-settings-excel-bps"]').attributes('aria-checked')).toBe('false')
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'local', connectionId: '' })
    await flushPromises()
    await wrapper.get('[aria-labelledby="import-default-ticket"]').trigger('click')
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ execution_mode: 'local', codex_ticket_enabled: true, excel_bps_enabled: false })
    expect(saveSettings.mock.lastCall?.[0].extra).not.toHaveProperty('codex_ticket_enabled')
    await wrapper.get('[data-testid="import-settings-excel-bps"]').trigger('click')
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0]).toMatchObject({ execution_mode: 'local', codex_ticket_enabled: true, excel_bps_enabled: true })
    wrapper.unmount()
  })
  it('requires a VM connection before saving defaults', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await enable(wrapper)
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'vm2api', connectionId: ' ' })
    await flushPromises()
    expect(wrapper.get('[data-testid="import-settings-save"]').attributes('disabled')).toBeDefined()
    await submit(wrapper)
    expect(saveSettings).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('drops retired mode defaults while keeping other account defaults editable', async () => {
    getSettings.mockResolvedValue({ ...defaultAccountImportSettings(), enabled: true, extra: {
      openai_cps_enabled: true, openai_cps_ticket_enabled: true, openai_cps_tls_strategy: 'compat',
      openai_cps_profile: { mode: 'custom' }, custom: 'keep'
    } })
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.find('[data-testid="import-settings-cps"]').exists()).toBe(false)
    await submit(wrapper)
    await flushPromises()
    expect(saveSettings.mock.lastCall?.[0].extra).toEqual({ custom: 'keep' })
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
