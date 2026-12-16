import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import BulkEditAccountModal from '../BulkEditAccountModal.vue'
import ModelWhitelistSelector from '../ModelWhitelistSelector.vue'
import CodexTicketProxySettings from '../CodexTicketProxySettings.vue'
import AccountExecutionSettings from '../AccountExecutionSettings.vue'
import OpenAIUploadTimeoutSettings from '../OpenAIUploadTimeoutSettings.vue'
vi.mock('@/api/admin/vm2apiFeature', () => ({ getVM2APIFeatureSettings: vi.fn().mockResolvedValue({ enabled: true }) }))
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: { connections: vi.fn().mockResolvedValue([{ id: 'conn', name: 'VM', enabled: true }, { id: 'cps', name: 'CPS', provider: 'cps', enabled: true }]) } }))
import { adminAPI } from '@/api/admin'

const { showError, showSuccess, translate, authIsSimpleMode } = vi.hoisted(() => ({
  showError: vi.fn(),
  showSuccess: vi.fn(),
  translate: vi.fn((key: string) => key),
  authIsSimpleMode: { value: true }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
    showInfo: vi.fn()
  })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get isSimpleMode() {
      return authIsSimpleMode.value
    }
  })
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    proxies: { listGroups: vi.fn().mockResolvedValue([{ id: 7, name: 'Tokyo pool', proxy_count: 2, active_proxy_count: 1 }]) },
    accounts: {
      getManagementCapabilities: vi.fn().mockResolvedValue({ web_search_enabled: false, account_quota_notify_enabled: false }),
      bulkUpdate: vi.fn(),
      checkMixedChannelRisk: vi.fn()
    }
  }
}))

vi.mock('@/api/admin/accounts', () => ({
  getAntigravityDefaultModelMapping: vi.fn()
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: translate
    })
  }
})

function mountModal(extraProps: Record<string, unknown> = {}) {
  return mount(BulkEditAccountModal, {
    props: {
      show: true,
      accountIds: [1, 2],
      selectedPlatforms: ['antigravity'],
      selectedTypes: ['apikey'],
      target: { mode: 'selected', selectedExcelBPSEligible: true },
      proxies: [],
      groups: [],
      ...extraProps
    } as any,
    global: {
      stubs: {
        BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
        ConfirmDialog: true,
        Select: {
          props: ['modelValue', 'options'],
          emits: ['update:modelValue'],
          template: `
            <select
              v-bind="$attrs"
              :value="modelValue"
              @change="$emit('update:modelValue', $event.target.value)"
            >
              <option v-for="option in options" :key="option.value" :value="option.value">
                {{ option.label }}
              </option>
            </select>
          `
        },
        ProxySelector: true,
        GroupSelector: true,
        Icon: true
      }
    }
  })
}

describe('BulkEditAccountModal', () => {
  it.each(['selected', 'filtered'])('updates only explicit video and pool settings for the complete %s target', async mode => {
    const wrapper = mountModal({ selectedPlatforms: [], selectedTypes: [], target: { mode, accountIds: [1, 2], filters: { platform: 'openai' }, selectedPlatforms: ['openai'], selectedTypes: ['apikey'] } })
    await wrapper.get('[data-testid="bulk-adopted-options"]').setValue(true)
    await wrapper.get('[data-testid="openai-videos-capability"]').setValue(true)
    await wrapper.get('[data-testid="openai-video-create-path"]').setValue('/v1/videos/generations')
    await wrapper.get('[data-testid="adopted-pool-mode"]').setValue('enabled')
    await wrapper.get('[data-testid="pool-guard-enabled"]').trigger('click')
    await wrapper.get('[data-testid="pool-guard-min_samples"]').setValue(30)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { credentials?: Record<string, unknown> }
    expect(payload().credentials).toMatchObject({ openai_video_create_path: '/v1/videos/generations', pool_mode: true, pool_error_guard: { enabled: true, min_samples: 30 } })
    await wrapper.get('[data-testid="bulk-adopted-options"]').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().credentials).toBeUndefined()
    wrapper.unmount()
  })
  it('rejects an invalid participating pool threshold before invoking a write', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'] })
    await wrapper.get('[data-testid="bulk-adopted-options"]').setValue(true)
    await wrapper.get('[data-testid="pool-guard-enabled"]').trigger('click')
    await wrapper.get('[data-testid="pool-guard-min_samples"]').setValue(1)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(showError).toHaveBeenCalledWith('admin.accounts.poolErrorGuard.invalid')
    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('only applies Codex compression to eligible selected accounts', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth', 'setup-token'] })
    await wrapper.get('[data-testid="bulk-apply-codex-compression"]').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { extra: { codex_request_compression: false } })
    await wrapper.setProps({ selectedTypes: ['apikey'] })
    expect(wrapper.find('[data-testid="bulk-apply-codex-compression"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('sets and clears participating thresholds using the complete %s target', async mode => {
    vi.mocked(adminAPI.accounts.checkMixedChannelRisk).mockResolvedValue({ has_risk: false } as any)
    vi.mocked(adminAPI.accounts.bulkUpdate).mockResolvedValue({ success: 2, failed: 0 } as any)
    const wrapper = mountModal({ selectedPlatforms: [], selectedTypes: [], target: {
      mode, accountIds: [10, 20], filters: { platform: 'kimi' }, selectedPlatforms: ['kimi', 'openai'], selectedTypes: ['apikey']
    } })
    await wrapper.get('[data-testid="bulk-scheduling-threshold-participate"]').setValue(true)
    await wrapper.get('[data-testid="scheduling-threshold-mode"]').setValue('override')
    await wrapper.get('[data-testid="scheduling-threshold-value"]').setValue(76)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { credentials?: Record<string, unknown> }
    expect(payload().credentials).toEqual({ account_scheduling_threshold: 76 })
    await wrapper.get('[data-testid="scheduling-threshold-mode"]').setValue('system')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().credentials).toEqual({ account_scheduling_threshold: null })
    await wrapper.get('[data-testid="bulk-scheduling-threshold-participate"]').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().credentials).toBeUndefined()
    await wrapper.setProps({ target: { mode, selectedPlatforms: ['openai', 'gemini'], selectedTypes: ['apikey'] } })
    expect(wrapper.find('[data-testid="bulk-scheduling-threshold-participate"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('filters external connections using complete %s target eligibility', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'], target: { mode, filters: { platform: 'openai' }, selectedExternalHostingEligible: true } })
    await wrapper.get('[data-testid="bulk-execution-enabled"]').setValue(true)
    await wrapper.get('[data-testid="execution-mode"]').setValue('vm2api'); await flushPromises()
    await wrapper.get('[data-testid="execution-connection"]').setValue('cps')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra: Record<string, unknown> }
    expect(payload.extra).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'cps', openai_codex_ticket_enabled: false })
    expect(payload.extra).not.toHaveProperty('vm2api_provider')
    await wrapper.setProps({ target: { mode, selectedExternalHostingEligible: false } })
    expect(wrapper.getComponent(AccountExecutionSettings).props('platforms')).toEqual([])
    expect(wrapper.get('[data-testid="execution-connection"] option[value="cps"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('omits retired mode controls and fields for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'], target: { mode, filters: { platform: 'openai' } } })
    expect(wrapper.find('#bulk-edit-openai-cps-enabled').exists()).toBe(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent')
    await flushPromises()
    const payload = vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra?: Record<string, unknown> }
    expect(Object.keys(payload.extra ?? {}).some(key => key.startsWith('openai_cps_'))).toBe(false)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('changes and clears only participating model capabilities for %s targets', async mode => {
    vi.mocked(adminAPI.accounts.checkMixedChannelRisk).mockResolvedValue({ has_risk: false } as any)
    vi.mocked(adminAPI.accounts.bulkUpdate).mockResolvedValue({ success: 2, failed: 0 } as any)
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'], target: { mode, filters: { platform: 'openai' } } })
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('[data-testid="model-image-models"]').setValue('vision-model')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra: Record<string, unknown> }
    expect(payload().extra).toEqual({ image_input_models: ['vision-model'] })
    await wrapper.get('[data-testid="model-image-models"]').setValue('')
    await wrapper.get('[data-testid="model-reasoning-content"]').setValue('disabled')
    await wrapper.get('[data-testid="model-chat-session-id"]').setValue('enabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ image_input_models: [], openai_chat_reasoning_content: false, openai_chat_session_id: true })
    await wrapper.get('[data-testid="model-image-participate"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ openai_chat_reasoning_content: false, openai_chat_session_id: true })
    await wrapper.get('[data-testid="model-chat-session-id"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ openai_chat_reasoning_content: false, openai_chat_session_id: false })
    wrapper.unmount()
  })
  it('uses all target platforms and types to hide incompatible model capabilities', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai', 'deepseek'], selectedTypes: ['apikey'] })
    expect(wrapper.find('[data-testid="model-image-participate"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="model-reasoning-content"]').exists()).toBe(false)
    await wrapper.setProps({ selectedPlatforms: ['openai', 'gemini'] })
    expect(wrapper.find('[data-testid="model-image-participate"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('changes only participating adopted settings for %s targets', async mode => {
    vi.mocked(adminAPI.accounts.checkMixedChannelRisk).mockResolvedValue({has_risk:false} as any)
    vi.mocked(adminAPI.accounts.bulkUpdate).mockResolvedValue({success:2,failed:0} as any)
    const wrapper = mountModal({selectedPlatforms:['anthropic'],selectedTypes:['apikey'],target:{mode,filters:{platform:'anthropic'}}})
    expect(wrapper.find('[data-testid="request-cache-ttl"]').exists()).toBe(false)
    await wrapper.get('[data-testid="bulk-adopted-options"]').setValue(true)
    await wrapper.get('[data-testid="request-cache-ttl"]').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as {extra:Record<string,unknown>}
    expect(adminAPI.accounts.bulkUpdate,JSON.stringify(showError.mock.calls)).toHaveBeenCalled()
    expect(payload().extra).toEqual({cache_ttl_billing_from_request:true})
    await wrapper.get('[data-testid="request-cache-ttl"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({cache_ttl_billing_from_request:false})
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('applies identity headers only to complete API-key %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'], target: { mode, filters: { platform: 'openai' } } })
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0]
    await wrapper.get('#bulk-edit-header-override-enabled').setValue(true)
    await wrapper.get('#bulk-edit-header-override-body > button').trigger('click')
    await wrapper.get('[data-testid="header-override-variable-user_id"]').trigger('click')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload()?.credentials).toEqual({ header_override_enabled: true, header_overrides: { 'x-gateway-user-id': '{{user_id}}' } })
    await wrapper.get('#bulk-edit-header-override-body > button').trigger('click')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload()?.credentials).toEqual({ header_override_enabled: false, header_overrides: {} })
    await wrapper.get('#bulk-edit-header-override-enabled').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload()?.credentials ?? {}).not.toHaveProperty('header_overrides')
    wrapper.unmount()
  })

  it.each([{ selectedTypes: ['oauth'] }, { selectedTypes: ['apikey', 'oauth'] }])('rejects identity templates for full Grok targets containing $selectedTypes', async ({ selectedTypes }) => {
    const wrapper = mountModal({ selectedPlatforms: ['grok'], selectedTypes: ['apikey'],
      target: { mode: 'selected', selectedPlatforms: ['grok'], selectedTypes } })
    await wrapper.get('#bulk-edit-header-override-enabled').setValue(true)
    await wrapper.get('#bulk-edit-header-override-body > button').trigger('click')
    expect(wrapper.find('[data-testid="header-override-variables"]').exists()).toBe(false)
    const add = wrapper.findAll('button').find(button => button.text() === 'admin.accounts.headerOverride.addRow')!
    await add.trigger('click')
    await wrapper.get('input[placeholder="admin.accounts.headerOverride.namePlaceholder"]').setValue('x-user')
    await wrapper.get('[data-testid="header-override-value"]').setValue('{{user_id}}')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.accounts.headerOverride.variableNotAllowed')
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('patches group sync only when configured for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'], target: { mode, filters: { platform: 'openai' }, selectedUpstreamGroupSyncEligible: true } })
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0]
    await wrapper.get('[data-testid="bulk-group-sync-configured"]').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload()).toMatchObject({ upstream_billing_group_sync_enabled: true, upstream_billing_probe_enabled: true })
    await wrapper.get('[data-testid="bulk-group-sync-mode"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload()).toMatchObject({ upstream_billing_group_sync_enabled: false })
    expect(payload()).not.toHaveProperty('upstream_billing_probe_enabled')
    await wrapper.get('[data-testid="bulk-group-sync-configured"]').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload()).not.toHaveProperty('upstream_billing_group_sync_enabled')
    wrapper.unmount()
  })

  it('keeps explicit probe disable dominant over group sync and hides it for OAuth targets', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'], target: { mode: 'selected', selectedUpstreamGroupSyncEligible: true } })
    await wrapper.get('[data-testid="bulk-group-sync-configured"]').setValue(true)
    await wrapper.get('#bulk-edit-upstream-billing-auto-probe-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-upstream-billing-auto-probe-select"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[1]).toMatchObject({ upstream_billing_probe_enabled: false, upstream_billing_group_sync_enabled: false })
    wrapper.unmount()
    const oauth = mountModal({ selectedPlatforms: ['grok'], selectedTypes: ['oauth'] })
    expect(oauth.find('[data-testid="bulk-group-sync-configured"]').exists()).toBe(false)
    oauth.unmount()
  })
  it.each([undefined, false])('hides group sync without verified complete target eligibility (%s)', eligible => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'],
      target: { mode: 'selected', selectedUpstreamGroupSyncEligible: eligible } })
    expect(wrapper.find('[data-testid="bulk-group-sync-configured"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('patches native OpenAI RPM for complete %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'], target: { mode, filters: { platform: 'openai' }, selectedOpenAIRPMEligible: true } })
    await wrapper.get('[data-testid="openai-rpm-limit"]').setValue('0')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0]
    expect(payload).toMatchObject({ extra: { base_rpm: 0 } })
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('patches only selected Qwen cache fields for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['qwen'], selectedTypes: ['apikey'], target: { mode, filters: { platform: 'qwen' } } })
    await wrapper.get('[data-testid="qwen-session-cache"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { credentials: Record<string, unknown> }
    expect(payload.credentials).toEqual({ qwen_session_cache_enabled: false })
    expect(payload.credentials).not.toHaveProperty('qwen_strict_session_affinity')
    wrapper.unmount()
  })
  it('hides Qwen switches for mixed and unsupported target sets', () => {
    for (const props of [{ selectedPlatforms: ['qwen', 'openai'] }, { selectedPlatforms: ['qwen'], selectedTypes: ['oauth'] }]) {
      const wrapper = mountModal(props)
      expect(wrapper.find('[data-testid="qwen-cache-settings"]').exists()).toBe(false)
      wrapper.unmount()
    }
  })
  it.each(['selected', 'filtered'])('submits search and cache patches independently for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['gemini'], selectedTypes: ['apikey'], target: { mode, filters: { platform: 'gemini' } } })
    expect(wrapper.find('[data-testid="gateway-search-mode"]').exists()).toBe(false)
    await wrapper.get('[data-testid="gateway-cache-mode"]').setValue('enabled')
    await wrapper.get('[data-testid="gateway-cache-ttl"]').setValue('7200')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { credentials: Record<string, unknown>; extra?: Record<string, unknown> }
    expect(payload().credentials).toEqual({ explicit_cache_upstream: true, explicit_cache_upstream_max_ttl_seconds: 7200 })
    expect(payload().extra).toBeUndefined()
    await wrapper.get('[data-testid="gateway-cache-mode"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().credentials).toEqual({ explicit_cache_upstream: false, explicit_cache_upstream_max_ttl_seconds: null })
    wrapper.unmount()
  })
  it('offers search emulation only to compatible API key targets', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'] })
    await wrapper.get('[data-testid="gateway-search-mode"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[1]).toMatchObject({ extra: { web_search_emulation: 'disabled' } })
    wrapper.unmount()
    const oauth = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'] })
    expect(oauth.find('[data-testid="gateway-search-mode"]').exists()).toBe(false)
    oauth.unmount()
  })
  it.each(['selected', 'filtered'])('applies only checked Vertex quota fields for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['gemini'], selectedTypes: ['service_account'], target: { mode, filters: { platform: 'gemini' } } })
    await wrapper.get('[data-testid="bulk-quota-participate"]').setValue(true)
    await wrapper.get('[data-testid="quota-select-quota_daily_limit"]').setValue(true)
    await wrapper.get('[data-testid="quota-value-quota_daily_limit"]').setValue('12')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra?: Record<string, unknown> }
    expect(payload().extra).toEqual({ quota_daily_limit: 12 })
    await wrapper.get('[data-testid="quota-value-quota_daily_limit"]').setValue('0')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ quota_daily_limit: 0 })
    await wrapper.get('[data-testid="quota-select-quota_daily_limit"]').setValue(false)
    await wrapper.get('[data-testid="quota-select-quota_notify_daily_enabled"]').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ quota_notify_daily_enabled: false })
    wrapper.unmount()
  })

  it('hides quota patch for mixed or unsupported account types', () => {
    const wrapper = mountModal({ selectedTypes: ['service_account', 'oauth'] })
    expect(wrapper.find('[data-testid="bulk-quota-participate"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('patches the Anthropic identity switch independently for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['anthropic'], selectedTypes: ['apikey'], target: { mode, filters: { platform: 'anthropic' } } })
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra?: Record<string, unknown> }
    await wrapper.get('[data-testid="bulk-strip-identity-participate"]').setValue(true)
    await wrapper.get('[data-testid="bulk-strip-identity-enabled"]').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ anthropic_strip_claude_code_identity: true })
    await wrapper.get('[data-testid="bulk-strip-identity-enabled"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ anthropic_strip_claude_code_identity: false })
    await wrapper.get('[data-testid="bulk-strip-identity-participate"]').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toBeUndefined()
    wrapper.unmount()
  })
  it('keeps the frozen target IDs when the live selection changes', async () => {
    const wrapper = mountModal({ accountIds: [1, 2], target: { mode: 'selected', accountIds: [1] } })
    await wrapper.setProps({ accountIds: [1, 2, 3] })
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[0]).toEqual([1])
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('only switches SIWC and upload limits when participating for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'], target: { mode, selectedPrismEligible: true, filters: { platform: 'openai' }, previewCount: 25 } })
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra?: Record<string, unknown> }
    await wrapper.get('[data-testid="bulk-siwc-participate"]').setValue(true)
    await wrapper.get('[data-testid="bulk-siwc-enabled"]').setValue(true)
    await wrapper.get('[data-testid="bulk-upload-timeout-enabled"]').setValue(true)
    wrapper.getComponent(OpenAIUploadTimeoutSettings).vm.$emit('update:modelValue', 90)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ openai_siwc: true, openai_upload_timeout_seconds: 90 })
    await wrapper.get('[data-testid="bulk-siwc-enabled"]').setValue(false)
    wrapper.getComponent(OpenAIUploadTimeoutSettings).vm.$emit('update:modelValue', null)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ openai_siwc: false, openai_upload_timeout_seconds: null })
    await wrapper.get('[data-testid="bulk-siwc-participate"]').setValue(false)
    await wrapper.get('[data-testid="bulk-upload-timeout-enabled"]').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toBeUndefined()
    await wrapper.setProps({ target: { mode, selectedPrismEligible: false } })
    expect(wrapper.find('[data-testid="bulk-siwc-participate"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('applies VM policy independently for %s targets and clears local execution', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'], target: { mode, filters: { platform: 'openai' }, previewCount: 2 } })
    await wrapper.get('[data-testid="bulk-execution-enabled"]').setValue(true)
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'vm2api', connectionId: 'conn' })
    await nextTick()
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const payload = vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra: Record<string, unknown>; proxy_id: number }
    expect(payload.extra).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'conn', openai_excel_bps: false, openai_codex_ticket_enabled: false })
    expect(payload.proxy_id).toBe(0)
    wrapper.unmount()
  })
  it.each(['selected', 'filtered'])('changes request timezone only when participating for %s targets', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'], target: { mode, filters: { platform: 'openai' }, previewCount: 2 } })
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra?: Record<string, unknown> }
    await wrapper.get('[data-testid="bulk-request-timezone-enabled"]').setValue(true)
    await wrapper.get('[data-testid="bulk-request-timezone"]').setValue('Asia/Shanghai')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ openai_request_timezone: 'Asia/Shanghai' })
    await wrapper.get('[data-testid="bulk-request-timezone"]').setValue('')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toEqual({ openai_request_timezone: '' })
    await wrapper.get('[data-testid="bulk-request-timezone-enabled"]').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(payload().extra).toBeUndefined()
    wrapper.unmount()
  })



  it.each(['selected', 'filtered'])('applies Prism only when participating to the complete %s target', async mode => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'], target: {
      mode, selectedPrismEligible: true, filters: mode === 'filtered' ? { platform: 'openai' } : undefined, previewCount: 25
    } })
    await wrapper.get('[data-testid="bulk-prism-participate"]').setValue(true)
    await wrapper.get('[data-testid="bulk-prism-toggle"]').setValue(true)
    await wrapper.get('[data-testid="bulk-prism-model-gpt-6-luna"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent')
    await flushPromises()
    const payload = () => vi.mocked(adminAPI.accounts.bulkUpdate).mock.lastCall?.[mode === 'selected' ? 1 : 0] as { extra?: Record<string, unknown> }
    expect(payload().extra).toMatchObject({ openai_prism_browser: true })
    expect(payload().extra?.openai_prism_browser_models).not.toContain('gpt-6-luna')
    await wrapper.get('[data-testid="bulk-prism-toggle"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent')
    await flushPromises()
    expect(payload().extra).toMatchObject({ openai_prism_browser: false, openai_prism_browser_models: [] })
    await wrapper.get('[data-testid="bulk-prism-participate"]').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('form').trigger('submit.prevent')
    await flushPromises()
    expect(payload().extra).toBeUndefined()
    await wrapper.setProps({ target: { mode, selectedPrismEligible: false } })
    expect(wrapper.find('[data-testid="bulk-prism-participate"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it('only applies region fields when explicitly enabled and leaves proxy settings untouched', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-proxy-region-enabled').setValue(true)
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('manual')
    await wrapper.get('[data-testid="proxy-region-country"]').setValue('JP')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { extra: { proxy_region_mode: 'manual', proxy_region_country: 'JP' } })
    wrapper.unmount()
  })

  it('does not submit an unchecked region field', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-proxy-region-enabled').setValue(true)
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('billing')
    await wrapper.get('#bulk-edit-proxy-region-enabled').setValue(false)
    await wrapper.get('#bulk-edit-concurrency-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { concurrency: 1 })
    wrapper.unmount()
  })

  it('explicitly clears region restrictions in bulk', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-proxy-region-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { extra: { proxy_region_mode: 'off', proxy_region_country: '' } })
    wrapper.unmount()
  })

  it('only applies account outbound inheritance after the ticket proxy field is enabled', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'] })
    expect(wrapper.get<HTMLInputElement>('#bulk-edit-codex-ticket-proxy-enabled').element.checked).toBe(false)
    expect(wrapper.get<HTMLInputElement>('[data-testid="codex-ticket-proxy-account"]').element.disabled).toBe(true)
    await wrapper.get('#bulk-edit-codex-ticket-proxy-enabled').setValue(true)
    await wrapper.get('[data-testid="codex-ticket-proxy-account"]').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { codex_ticket_proxy_mode: 'account', codex_ticket_proxy_id: 0, codex_ticket_proxy_strategy: 'affinity' }
    })
    wrapper.unmount()
  })

  it('writes ticket proxy settings only after explicitly enabling the bulk field', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'] })
    await wrapper.get('#bulk-edit-codex-ticket-proxy-enabled').setValue(true)
    await wrapper.get('[data-testid="codex-ticket-proxy-random"]').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { codex_ticket_proxy_mode: 'random', codex_ticket_proxy_id: 0, codex_ticket_proxy_strategy: 'affinity' }
    })
    wrapper.unmount()
  })

  it('does not write an unchecked ticket proxy field', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'] })
    await wrapper.get('#bulk-edit-codex-ticket-proxy-enabled').setValue(true)
    await wrapper.get('[data-testid="codex-ticket-proxy-random"]').setValue(true)
    await wrapper.get('#bulk-edit-codex-ticket-proxy-enabled').setValue(false)
    await wrapper.get('#bulk-edit-concurrency-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { concurrency: 1 })
    wrapper.unmount()
  })

  it('blocks fixed ticket proxy saving without an available managed proxy', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth', 'setup-token'] })
    await wrapper.get('#bulk-edit-codex-ticket-proxy-enabled').setValue(true)
    await wrapper.get('[data-testid="codex-ticket-proxy-fixed"]').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.accounts.codexTicketProxy.required')
    wrapper.unmount()
  })

  it('disables ticket proxy edits for mixed platforms or API keys', () => {
    for (const selectedPlatforms of [['openai', 'anthropic'], ['anthropic']]) {
      const wrapper = mountModal({ selectedPlatforms, selectedTypes: ['oauth'] })
      expect(wrapper.get<HTMLInputElement>('#bulk-edit-codex-ticket-proxy-enabled').element.disabled).toBe(true)
      expect(wrapper.findComponent(CodexTicketProxySettings).exists()).toBe(false)
      expect(wrapper.text()).toContain('admin.accounts.codexTicketProxy.bulkUnsupported')
      wrapper.unmount()
    }
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth', 'apikey'] })
    expect(wrapper.get<HTMLInputElement>('#bulk-edit-codex-ticket-proxy-enabled').element.disabled).toBe(true)
    wrapper.unmount()
  })

  it('only writes daily cooldown when bulk modification is explicitly selected', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-daily-cooldown-enabled').setValue(true)
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('#bulk-edit-daily-cooldown-enabled').setValue(false)
    await wrapper.get('#bulk-edit-proxy-enabled').setValue(true)
    await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(vi.mocked(adminAPI.accounts.bulkUpdate).mock.calls[0]?.[1]?.extra).not.toHaveProperty('daily_cooldown')
    wrapper.unmount()
  })

  it.each([true, false])('explicitly sets daily cooldown enabled=%s without writing other extra', async enabled => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-daily-cooldown-enabled').setValue(true)
    if (enabled) await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { daily_cooldown: enabled ? { enabled, start: '23:00', end: '08:00', timezone: 'Asia/Shanghai' } : { enabled: false } }
    })
    wrapper.unmount()
  })

  it('rejects an invalid timezone in an enabled bulk cooldown', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-daily-cooldown-enabled').setValue(true)
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('[data-testid="daily-cooldown-timezone"]').setValue('Invalid/Zone')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.accounts.dailyCooldown.invalidTimezone')
    wrapper.unmount()
  })

  it('allows disabling a bulk cooldown after entering invalid hidden values', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-daily-cooldown-enabled').setValue(true)
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    wrapper.getComponent('[data-testid="daily-cooldown-end"]').vm.$emit('update:modelValue', '23:00')
    await nextTick()
    await wrapper.get('[data-testid="daily-cooldown-timezone"]').setValue('Invalid/Zone')
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { extra: { daily_cooldown: { enabled: false } } })
    expect(showError).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('applies a selected random proxy pool to all selected accounts', async () => {
    const wrapper = mountModal({ proxies: [{ id: 7, name: 'Proxy 7', host: 'proxy.example.com', port: 8080, protocol: 'http' }] })
    await wrapper.get('#bulk-edit-proxy-enabled').setValue(true)
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('selected')
    await settings.get('input[value="7"]').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], expect.objectContaining({
      proxy_id: 0,
      extra: { proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [7], random_proxy_group_id: null, random_proxy_empty_pool_policy: 'reject', random_proxy_max_reuse_minutes: 0, random_proxy_region_fallback: 'pool' }
    }))
    wrapper.unmount()
  })

  it('blocks a bulk update with an empty selected proxy pool', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-proxy-enabled').setValue(true)
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('selected')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.accounts.randomProxyPoolRequired')
    wrapper.unmount()
  })

  it('requires a group and applies the selected group to every target account', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-proxy-enabled').setValue(true)
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('group')
    await flushPromises()
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    await settings.get('[data-testid="random-proxy-group"]').setValue('7')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], expect.objectContaining({
      proxy_id: 0,
      extra: expect.objectContaining({ random_proxy_pool_scope: 'group', random_proxy_group_id: 7, random_proxy_pool_ids: [] })
    }))
    wrapper.unmount()
  })

  it('explicitly clears group random routing when the bulk proxy field is set to direct', async () => {
    const wrapper = mountModal()
    await wrapper.get('#bulk-edit-proxy-enabled').setValue(true)
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('group')
    await flushPromises()
    await settings.get('[data-testid="random-proxy-group"]').setValue('7')
    await settings.get('input[type="checkbox"]').setValue(false)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      proxy_id: 0, extra: { proxy_mode: '' }
    })
    wrapper.unmount()
  })
  beforeEach(() => {
    authIsSimpleMode.value = true
    vi.mocked(adminAPI.accounts.bulkUpdate).mockReset()
    vi.mocked(adminAPI.accounts.checkMixedChannelRisk).mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    translate.mockClear()

    vi.mocked(adminAPI.accounts.bulkUpdate).mockResolvedValue({
      success: 2,
      failed: 0,
      results: []
    } as any)
    vi.mocked(adminAPI.accounts.checkMixedChannelRisk).mockResolvedValue({
      has_risk: false
    } as any)
  })

  describe('Excel / BPS bulk settings', () => {
    const oauthProps = { selectedPlatforms: ['openai'], selectedTypes: ['oauth'] }
    const defaultExtra = {
      openai_excel_bps: true,
      openai_excel_bps_models: ['gpt-6-astra', 'gpt-5.6-sol', 'gpt-5.6-terra'],
      openai_excel_bps_cache_creation_as_input: false,
      openai_excel_bps_ignore_images: false,
      openai_excel_bps_ignore_encrypted_content: false,
      openai_excel_bps_omit_unsupported_tools: false,
      openai_excel_bps_auto_disable_on_403: false,
      openai_excel_bps_auto_move_on_403: false,
      openai_excel_bps_403_target_group_id: null
    }
    const submit = async (wrapper: ReturnType<typeof mountModal>) => {
      await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
      await flushPromises()
    }
    const enableBPS = async (wrapper: ReturnType<typeof mountModal>) => {
      await wrapper.get('#bulk-edit-excel-bps-enabled').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-toggle"]').trigger('click')
    }

    it('blocks enabling BPS for a complete target containing a Free plan but permits disabling it', async () => {
      const wrapper = mountModal({ ...oauthProps, selectedPlanTypes: ['pro', ' FREE '] })
      await wrapper.get('#bulk-edit-excel-bps-enabled').setValue(true)
      const toggle = wrapper.get('[data-testid="bulk-excel-bps-toggle"]')
      expect(toggle.attributes('disabled')).toBeDefined()
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
        extra: { ...defaultExtra, openai_excel_bps: false, openai_excel_bps_models: null }
      })
      wrapper.unmount()
    })

    it.each([
      { selectedPlatforms: ['openai'], selectedTypes: ['apikey'] },
      { selectedPlatforms: ['openai'], selectedTypes: ['setup-token'] },
      { selectedPlatforms: ['openai'], selectedTypes: ['oauth', 'apikey'] },
      { selectedPlatforms: ['anthropic'], selectedTypes: ['oauth'] },
      { selectedPlatforms: ['openai', 'anthropic'], selectedTypes: ['oauth'] },
      { selectedPlatforms: ['openai'], selectedTypes: [] }
    ])('hides BPS for incompatible targets: %j', (props) => {
      expect(mountModal(props).find('#bulk-edit-excel-bps-enabled').exists()).toBe(false)
    })

    it('hides BPS when any selected OAuth account has an incompatible subtype', () => {
      const wrapper = mountModal({
        ...oauthProps,
        target: { mode: 'selected', selectedExcelBPSEligible: false }
      })
      expect(wrapper.find('#bulk-edit-excel-bps-enabled').exists()).toBe(false)
      wrapper.unmount()
    })

    it('does not submit BPS after target eligibility changes', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      await wrapper.setProps({ target: { mode: 'selected', selectedExcelBPSEligible: false } })
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it('leaves existing BPS settings untouched unless the apply checkbox is selected', async () => {
      const wrapper = mountModal(oauthProps)
      expect(wrapper.get('#bulk-edit-excel-bps-body').attributes('disabled')).toBeDefined()
      await enableBPS(wrapper)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-disable-on-403"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      await wrapper.get('#bulk-edit-excel-bps-enabled').setValue(false)
      await wrapper.get('#bulk-edit-status-enabled').setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { status: 'active' })
    })

    it('defaults BPS to Astra, 5.6 Sol and 5.6 Terra without changing other protocol settings', async () => {
      const wrapper = mountModal(oauthProps)
      expect(wrapper.get('[data-testid="bulk-excel-bps-options-hint"]').text())
        .toBe('admin.accounts.openai.excelBPSBulkOptionsHint')
      await enableBPS(wrapper)
      expect(wrapper.find('[data-testid="bulk-excel-bps-options-hint"]').exists()).toBe(false)
      expect(wrapper.get<HTMLInputElement>('[data-testid="bulk-excel-bps-ignore-encrypted-content"]').element.checked).toBe(false)
      expect(wrapper.get<HTMLInputElement>('[data-testid="bulk-excel-bps-omit-unsupported-tools"]').element.checked).toBe(false)
      expect(wrapper.get('[data-testid="bulk-excel-bps-model-selection"]').getComponent(ModelWhitelistSelector).props('modelValue'))
        .toEqual(defaultExtra.openai_excel_bps_models)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
        extra: defaultExtra
      })
    })

    it.each(['images', 'encrypted_content'])('requires explicit bulk selection for BPS %s omission and clears it with BPS', async field => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      const selector = '[data-testid="bulk-excel-bps-ignore-' + field.replace('_', '-') + '"]'
      expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
      await wrapper.get(selector).setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
        extra: { ...defaultExtra, ['openai_excel_bps_ignore_' + field]: true }
      })
      await wrapper.get('#bulk-edit-excel-bps-enabled').setValue(false)
      await wrapper.get('#bulk-edit-status-enabled').setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], { status: 'active' })
      await wrapper.get('#bulk-edit-status-enabled').setValue(false)
      await wrapper.get('#bulk-edit-excel-bps-enabled').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-toggle"]').trigger('click')
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
        extra: { ...defaultExtra, openai_excel_bps: false, openai_excel_bps_models: null }
      })
    })

    it('applies hosted-tool omission only with the selected BPS edit and clears it when disabled', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      const selector = '[data-testid="bulk-excel-bps-omit-unsupported-tools"]'
      expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
      await wrapper.get(selector).setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-ignore-encrypted-content"]').setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
        extra: { ...defaultExtra, openai_excel_bps_omit_unsupported_tools: true, openai_excel_bps_ignore_encrypted_content: true }
      })
      await wrapper.get(selector).setValue(false)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
        extra: { ...defaultExtra, openai_excel_bps_ignore_encrypted_content: true }
      })
      await wrapper.get(selector).setValue(true)
      await wrapper.get('#bulk-edit-excel-bps-enabled').setValue(false)
      await wrapper.get('#bulk-edit-status-enabled').setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], { status: 'active' })
      await wrapper.get('#bulk-edit-status-enabled').setValue(false)
      await wrapper.get('#bulk-edit-excel-bps-enabled').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-toggle"]').trigger('click')
      expect(wrapper.find(selector).exists()).toBe(false)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
        extra: { ...defaultExtra, openai_excel_bps: false, openai_excel_bps_models: null }
      })
      wrapper.unmount()
    })

    it.each(['ignore-images', 'ignore-encrypted-content', 'omit-unsupported-tools'])('resets BPS %s omission when the bulk modal is reopened', async field => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      const selector = '[data-testid="bulk-excel-bps-' + field + '"]'
      await wrapper.get(selector).setValue(true)
      await wrapper.setProps({ show: false })
      await wrapper.setProps({ show: true })
      await enableBPS(wrapper)
      expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    })

    it('submits normalized selected models, cache creation billing and 403 auto-disable', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      wrapper.get('[data-testid="bulk-excel-bps-model-selection"]')
        .getComponent(ModelWhitelistSelector).vm.$emit('update:modelValue', [' gpt-6-sol ', 'gpt-6-astra', 'gpt-6-sol', ' '])
      await wrapper.get('[data-testid="bulk-excel-bps-cache-creation-as-input"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-disable-on-403"]').setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
        extra: {
          ...defaultExtra,
          openai_excel_bps_models: ['gpt-6-sol', 'gpt-6-astra'],
          openai_excel_bps_cache_creation_as_input: true,
          openai_excel_bps_auto_disable_on_403: true
        }
      })
    })

    it.each([false, true])('preserves the distinction between empty and all models: all=%s', async (allModels) => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      wrapper.get('[data-testid="bulk-excel-bps-model-selection"]')
        .getComponent(ModelWhitelistSelector).vm.$emit('update:modelValue', [])
      await wrapper.get('[data-testid="bulk-excel-bps-all-models"]').setValue(allModels)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
        extra: {
          ...defaultExtra,
          openai_excel_bps_models: allModels ? null : [],
          // 全模型 BPS 与打票互斥，批量开启时同时关闭打票。
          ...(allModels ? { codex_ticket_enabled: false } : {})
        }
      })
    })

    it('restores Astra-only selection with the shortcut', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      const selector = wrapper.get('[data-testid="bulk-excel-bps-model-selection"]').getComponent(ModelWhitelistSelector)
      selector.vm.$emit('update:modelValue', ['gpt-6-sol'])
      await nextTick()
      await wrapper.get('[data-testid="bulk-excel-bps-astra-only"]').trigger('click')
      expect(selector.props('modelValue')).toEqual(['gpt-6-astra'])
    })

    it('explicitly disables BPS and clears subordinate settings', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      await wrapper.get('[data-testid="bulk-excel-bps-ignore-encrypted-content"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-cache-creation-as-input"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-disable-on-403"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-403-target-group"]').setValue('0')
      await wrapper.get('[data-testid="bulk-excel-bps-toggle"]').trigger('click')
      expect(wrapper.find('[data-testid="bulk-excel-bps-auto-disable-on-403"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="bulk-excel-bps-auto-move-on-403"]').exists()).toBe(false)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
        extra: {
          ...defaultExtra,
          openai_excel_bps: false,
          openai_excel_bps_models: null
        }
      })
    })

    it('resets BPS controls when the modal is reopened', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      wrapper.get('[data-testid="bulk-excel-bps-model-selection"]')
        .getComponent(ModelWhitelistSelector).vm.$emit('update:modelValue', ['gpt-6-sol'])
      await wrapper.get('[data-testid="bulk-excel-bps-all-models"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-ignore-encrypted-content"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-cache-creation-as-input"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-disable-on-403"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-403-target-group"]').setValue('0')
      await wrapper.setProps({ show: false })
      await wrapper.setProps({ show: true })
      expect((wrapper.get('#bulk-edit-excel-bps-enabled').element as HTMLInputElement).checked).toBe(false)
      expect(wrapper.get('[data-testid="bulk-excel-bps-toggle"]').attributes('aria-checked')).toBe('false')
      await enableBPS(wrapper)
      expect(wrapper.get('[data-testid="bulk-excel-bps-model-selection"]').getComponent(ModelWhitelistSelector).props('modelValue'))
        .toEqual(defaultExtra.openai_excel_bps_models)
      expect((wrapper.get('[data-testid="bulk-excel-bps-cache-creation-as-input"]').element as HTMLInputElement).checked).toBe(false)
      expect(wrapper.get<HTMLInputElement>('[data-testid="bulk-excel-bps-auto-disable-on-403"]').element.checked).toBe(false)
      expect(wrapper.get<HTMLInputElement>('[data-testid="bulk-excel-bps-auto-move-on-403"]').element.checked).toBe(false)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      expect(wrapper.get<HTMLSelectElement>('[data-testid="bulk-excel-bps-403-target-group"]').element.value).toBe('')
    })

    it('does not submit hidden settings after target eligibility changes', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      await wrapper.setProps({ selectedTypes: ['apikey'] })
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('admin.accounts.bulkEdit.noFieldsSelected')
      await wrapper.get('#bulk-edit-status-enabled').setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { status: 'active' })
    })

    it('supports all filtered OAuth accounts', async () => {
      const filters = { platform: 'openai', type: 'oauth', status: 'active' }
      const wrapper = mountModal({
        accountIds: [],
        target: { mode: 'filtered', filters, previewCount: 20, selectedExcelBPSEligible: true, ...oauthProps }
      })
      await enableBPS(wrapper)
      await wrapper.get('[data-testid="bulk-excel-bps-ignore-encrypted-content"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-omit-unsupported-tools"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-disable-on-403"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      await wrapper.get('[data-testid="bulk-excel-bps-403-target-group"]').setValue('0')
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
        filters,
        extra: {
          ...defaultExtra,
          openai_excel_bps_ignore_encrypted_content: true,
          openai_excel_bps_omit_unsupported_tools: true,
          openai_excel_bps_auto_disable_on_403: true,
          openai_excel_bps_auto_move_on_403: true,
          openai_excel_bps_403_target_group_id: 0
        }
      })
    })

    it.each([
      { disable: true, move: false, target: null },
      { disable: false, move: true, target: 0 },
      { disable: false, move: true, target: 7 },
      { disable: true, move: true, target: 0 },
      { disable: true, move: true, target: 7 }
    ])('saves independent BPS 403 actions: %j', async ({ disable, move, target }) => {
      const wrapper = mountModal({ ...oauthProps, groups: [{ id: 7, name: 'Quarantine', platform: 'openai' }] })
      await enableBPS(wrapper)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-disable-on-403"]').setValue(disable)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(move)
      if (move) await wrapper.get('[data-testid="bulk-excel-bps-403-target-group"]').setValue(String(target))
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
        extra: {
          ...defaultExtra,
          openai_excel_bps_auto_disable_on_403: disable,
          openai_excel_bps_auto_move_on_403: move,
          openai_excel_bps_403_target_group_id: target
        }
      })
      expect(showError).not.toHaveBeenCalled()
    })

    it('requires an explicit 403 group choice and clears it when the action is unchecked', async () => {
      const wrapper = mountModal(oauthProps)
      await enableBPS(wrapper)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('admin.accounts.openai.excelBPS403SelectTarget')
      await wrapper.get('[data-testid="bulk-excel-bps-403-target-group"]').setValue('0')
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(false)
      expect(wrapper.find('[data-testid="bulk-excel-bps-403-target-group"]').exists()).toBe(false)
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { extra: defaultExtra })
    })

    it.each([false, true])('filters 403 destinations for simple mode %s and validates stale selections', async simpleMode => {
      authIsSimpleMode.value = simpleMode
      const wrapper = mountModal({ ...oauthProps, groups: [
        { id: 7, name: 'Quarantine', platform: 'openai' },
        { id: 8, name: 'Composite', platform: 'composite' },
        { id: 9, name: 'Anthropic', platform: 'anthropic' }
      ] })
      await enableBPS(wrapper)
      await wrapper.get('[data-testid="bulk-excel-bps-auto-move-on-403"]').setValue(true)
      const selector = wrapper.get('[data-testid="bulk-excel-bps-403-target-group"]')
      expect(selector.findAll('option').map(option => option.element.value))
        .toEqual(simpleMode ? ['', '0', '7'] : ['', '0', '7', '8'])
      await selector.setValue(simpleMode ? '7' : '8')
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
        extra: {
          ...defaultExtra,
          openai_excel_bps_auto_move_on_403: true,
          openai_excel_bps_403_target_group_id: simpleMode ? 7 : 8
        }
      })
      vi.mocked(adminAPI.accounts.bulkUpdate).mockClear()
      await wrapper.setProps({ groups: [] })
      await submit(wrapper)
      expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('admin.accounts.openai.excelBPS403SelectTarget')
    })
  })

  it('批量修改倍率时提示自动同步账号需要先关闭同步', async () => {
    const wrapper = mountModal()

    expect(wrapper.find('[data-testid="bulk-rate-sync-warning"]').exists()).toBe(false)
    await wrapper.get('#bulk-edit-rate-multiplier-enabled').setValue(true)

    expect(wrapper.get('[data-testid="bulk-rate-sync-warning"]').text()).toContain(
      'admin.accounts.bulkEdit.rateSyncWarning'
    )
  })

  it('后端拒绝修改同步账号倍率时展示专用错误', async () => {
    vi.mocked(adminAPI.accounts.bulkUpdate).mockRejectedValueOnce({
      status: 409,
      reason: 'UPSTREAM_BILLING_RATE_SYNC_BULK_CONFLICT',
      metadata: { count: '2' },
      message: 'conflict'
    })
    const wrapper = mountModal()

    await wrapper.get('#bulk-edit-rate-multiplier-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('admin.accounts.bulkEdit.rateSyncConflict')
  })

  it('antigravity 白名单包含 Gemini 图片模型且过滤掉普通 GPT 模型', async () => {
    const wrapper = mountModal()
    const selector = wrapper.findComponent(ModelWhitelistSelector)
    expect(selector.exists()).toBe(true)

    await selector.find('div.cursor-pointer').trigger('click')

    expect(wrapper.text()).toContain('gemini-3.1-flash-image')
    expect(wrapper.text()).toContain('gemini-2.5-flash-image')
    expect(wrapper.text()).not.toContain('gpt-5.3-codex')
  })

  it('antigravity 映射预设包含图片映射并过滤 OpenAI 预设', async () => {
    const wrapper = mountModal()

    const mappingTab = wrapper.findAll('button').find((btn) => btn.text().includes('admin.accounts.modelMapping'))
    expect(mappingTab).toBeTruthy()
    await mappingTab!.trigger('click')

    expect(wrapper.text()).toContain('3.1-Flash-Image透传')
    expect(wrapper.text()).toContain('3-Pro-Image→3.1')
    expect(wrapper.text()).not.toContain('GPT-5.3 Codex Spark')
  })

  it('仅勾选模型限制且白名单留空时，确认后提交空 model_mapping 以支持所有模型', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['anthropic'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
    const confirm = wrapper.findAllComponents({ name: 'ConfirmDialog' }).find(dialog => dialog.props('show'))
    expect(confirm).toBeDefined()
    confirm!.vm.$emit('confirm')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: {
        model_mapping: {}
      }
    })
  })

  it('全部目标为 Grok OAuth 时，官方主机 base_url 作为手动端点切换正常提交', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['grok'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-base-url-enabled').setValue(true)
    await wrapper.get('#bulk-edit-base-url').setValue('https://api.x.ai/v1')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: {
        base_url: 'https://api.x.ai/v1'
      }
    })
  })

  it('所选全为 grok 时展示快捷端点，点击后填入并自动勾选 base_url', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['grok'],
      selectedTypes: ['oauth']
    })

    const presets = wrapper.findAll('[data-testid="grok-base-url-preset"]')
    expect(presets.length).toBe(5)

    // 第三个预设为区域 API (us-east-1.api.x.ai/v1)
    await presets[2].trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: {
        base_url: 'https://us-east-1.api.x.ai/v1'
      }
    })
  })

  it('所选含非 grok 平台时不展示快捷端点', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['grok', 'anthropic'],
      selectedTypes: ['apikey']
    })

    expect(wrapper.findAll('[data-testid="grok-base-url-preset"]').length).toBe(0)
  })

  it.each(['kimi', 'zhipu', 'deepseek', 'minimax'])('全部目标为 %s API Key 时展示请求头覆写', (platform) => {
    const wrapper = mountModal({
      selectedPlatforms: [platform],
      selectedTypes: ['apikey']
    })

    expect(wrapper.find('#bulk-edit-header-override-enabled').exists()).toBe(true)
  })

  it.each(['kimi', 'zhipu', 'deepseek', 'minimax'])('目标为 %s OAuth 时不展示请求头覆写', (platform) => {
    const wrapper = mountModal({
      selectedPlatforms: [platform],
      selectedTypes: ['oauth']
    })

    expect(wrapper.find('#bulk-edit-header-override-enabled').exists()).toBe(false)
  })

  it('全部目标为 Grok OAuth 时，第三方 base_url 正常提交', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['grok'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-base-url-enabled').setValue(true)
    await wrapper.get('#bulk-edit-base-url').setValue('https://relay.example.com/v1')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: {
        base_url: 'https://relay.example.com/v1'
      }
    })
  })

  it('混合类型选择（含 apikey）时官方主机 base_url 不拦截', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['grok'],
      selectedTypes: ['apikey', 'oauth']
    })

    await wrapper.get('#bulk-edit-base-url-enabled').setValue(true)
    await wrapper.get('#bulk-edit-base-url').setValue('https://api.x.ai/v1')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: {
        base_url: 'https://api.x.ai/v1'
      }
    })
  })

  it.each(['oauth', 'apikey'])('OpenAI %s 仅开启自动透传时保留原有模型筛选设置', async (type) => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: [type]
    })

    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-passthrough-toggle').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_passthrough: true
      }
    })
  })

  it('OpenAI OAuth 批量编辑可开启 namespace 摊平兼容开关', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-flatten-namespaces-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-flatten-namespaces-toggle').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_responses_flatten_namespaces: true
      }
    })
  })

  it('namespace 摊平开关不对 setup-token 等非 OAuth 选择展示', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth', 'setup-token']
    })

    expect(wrapper.find('#bulk-edit-openai-flatten-namespaces-enabled').exists()).toBe(false)
  })

  it('OpenAI OAuth 批量编辑应提交 OAuth 专属 WS mode 字段（含 http_bridge）', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-ws-mode-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-ws-mode-select"]').setValue('http_bridge')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_oauth_responses_websockets_v2_mode: 'http_bridge',
        openai_oauth_responses_websockets_v2_enabled: true
      }
    })
  })

  it('OpenAI API Key 批量编辑不显示 WS mode 入口', () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    expect(wrapper.find('#bulk-edit-openai-ws-mode-enabled').exists()).toBe(false)
  })

  it('OpenAI OAuth 批量编辑应提交 codex_cli_only 字段', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-codex-cli-only-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-codex-cli-only-toggle').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        codex_cli_only: true
      }
    })
  })

  it('OpenAI OAuth 批量编辑应提交 codex_cli_only_allow_app_server 字段（需同时开启父开关）', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    // 子开关从属于 codex_cli_only：必须同时批量开启父开关才写入
    await wrapper.get('#bulk-edit-openai-codex-cli-only-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-codex-cli-only-toggle').trigger('click')
    await wrapper.get('#bulk-edit-openai-codex-app-server-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-codex-app-server-toggle').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        codex_cli_only: true,
        codex_cli_only_allow_app_server: true
      }
    })
  })

  it('未同时开启父开关时不应写入 codex_cli_only_allow_app_server', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    // 仅开启子开关、不批量设置父开关 codex_cli_only：不应写入孤立字段，也不应调用接口
    await wrapper.get('#bulk-edit-openai-codex-app-server-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-codex-app-server-toggle').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).not.toHaveBeenCalled()
  })

  it('OpenAI API Key 批量编辑应提交 API Key 专属 WS mode 字段', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-openai-apikey-ws-mode-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-apikey-ws-mode-select"]').setValue('ctx_pool')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_apikey_responses_websockets_v2_mode: 'ctx_pool',
        openai_apikey_responses_websockets_v2_enabled: true
      }
    })
  })

  it('OpenAI 支持类型展示长上下文设置，混合平台隐藏全部新增设置', () => {
    for (const selectedTypes of [['oauth'], ['setup-token'], ['apikey'], ['oauth', 'setup-token', 'apikey']]) {
      const wrapper = mountModal({
        selectedPlatforms: ['openai'],
        selectedTypes
      })
      expect(wrapper.find('#bulk-edit-openai-long-context-billing-enabled').exists()).toBe(true)
      wrapper.unmount()
    }

    const mixed = mountModal({
      selectedPlatforms: ['openai', 'anthropic'],
      selectedTypes: ['apikey']
    })
    expect(mixed.find('#bulk-edit-openai-long-context-billing-enabled').exists()).toBe(false)
    expect(mixed.find('#bulk-edit-openai-endpoint-capabilities-enabled').exists()).toBe(false)
    expect(mixed.find('#bulk-edit-openai-responses-mode-enabled').exists()).toBe(false)
  })

  it('端点能力与 Responses 路由仅对全部 OpenAI API Key 目标展示', () => {
    const apiKey = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    expect(apiKey.find('#bulk-edit-openai-endpoint-capabilities-enabled').exists()).toBe(true)
    expect(apiKey.find('#bulk-edit-openai-responses-mode-enabled').exists()).toBe(true)
    apiKey.unmount()

    const oauth = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })
    expect(oauth.find('#bulk-edit-openai-endpoint-capabilities-enabled').exists()).toBe(false)
    expect(oauth.find('#bulk-edit-openai-responses-mode-enabled').exists()).toBe(false)
  })

  it('长上下文设置独立启用并提交布尔值', async () => {
    const enabledWrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await enabledWrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await enabledWrapper.get('[data-testid="bulk-edit-openai-long-context-billing-toggle"]').trigger('click')
    await enabledWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
      extra: { openai_long_context_billing_enabled: true }
    })
    enabledWrapper.unmount()

    vi.mocked(adminAPI.accounts.bulkUpdate).mockClear()
    const disabledWrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['setup-token']
    })
    await disabledWrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await disabledWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { openai_long_context_billing_enabled: false }
    })
  })

  it('生图尺寸档位独立启用，全选时提交空列表表示不限', async () => {
    const restricted = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth', 'apikey']
    })
    await restricted.get('#bulk-edit-openai-image-size-tiers-enabled').setValue(true)
    await restricted.get('[data-testid="bulk-edit-openai-image-size-tier-4K"]').setValue(false)
    await restricted.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
      extra: { openai_image_size_tiers: ['1K', '2K'] }
    })
    restricted.unmount()

    vi.mocked(adminAPI.accounts.bulkUpdate).mockClear()
    const unrestricted = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    await unrestricted.get('#bulk-edit-openai-image-size-tiers-enabled').setValue(true)
    await unrestricted.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { openai_image_size_tiers: [] }
    })
    unrestricted.unmount()

    const mixed = mountModal({
      selectedPlatforms: ['openai', 'anthropic'],
      selectedTypes: ['apikey']
    })
    expect(mixed.find('#bulk-edit-openai-image-size-tiers-enabled').exists()).toBe(false)
  })

  it('only submits cooldown rules when the bulk field participates', async () => {
    const wrapper = mountModal({selectedPlatforms: ['openai'], selectedTypes: ['oauth']})
    await wrapper.get('[data-testid="bulk-error-rules-participate"]').setValue(true)
    await wrapper.get('[data-testid="temp-rules-enabled"]').setValue(true)
    const add = wrapper.findAll('button').find(button => button.text() === 'admin.accounts.errorRules.add')
    expect(add).toBeDefined(); await add!.trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent'); await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1,2], {credentials: {temp_unschedulable_enabled: true, temp_unschedulable_rules: [{error_code:503,keywords:['overloaded'],duration_minutes:5,description:'',scope:'model'}]}})
    wrapper.unmount()
  })

  it('端点能力默认值提交 null，表示恢复两个默认端点', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: { openai_capabilities: null }
    })
  })

  it('Responses 路由独立启用，auto 提交 null，强制模式提交明确值', async () => {
    const autoWrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    await autoWrapper.get('#bulk-edit-openai-responses-mode-enabled').setValue(true)
    await autoWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
      extra: { openai_responses_mode: null }
    })
    autoWrapper.unmount()

    vi.mocked(adminAPI.accounts.bulkUpdate).mockClear()
    const forcedWrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    await forcedWrapper.get('#bulk-edit-openai-responses-mode-enabled').setValue(true)
    await forcedWrapper.get('[data-testid="bulk-edit-openai-responses-mode-select"]').setValue('force_responses')
    await forcedWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { openai_responses_mode: 'force_responses' }
    })
  })

  it('仅启用 Embeddings 时恢复 Responses 自动模式并精确提交联动字段', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-responses-mode-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-responses-mode-select"]').setValue('force_chat_completions')
    await wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-chat_completions"]').setValue(false)

    expect((wrapper.get('[data-testid="bulk-edit-openai-responses-mode-select"]').element as HTMLSelectElement).value)
      .toBe('auto')
    expect(wrapper.find('[data-testid="bulk-edit-openai-responses-mode-not-applicable"]').exists()).toBe(true)

    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: { openai_capabilities: ['embeddings'] },
      extra: { openai_responses_mode: null }
    })
  })

  it('persists Seedance in a two-capability bulk update', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'] })
    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-embeddings"]').setValue(false)
    await wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-seedance"]').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      credentials: { openai_capabilities: ['chat_completions', 'seedance'] }
    })
  })

  it('关闭端点能力修改后 Responses 路由恢复独立可编辑', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-chat_completions"]').setValue(false)
    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(false)
    await wrapper.get('#bulk-edit-openai-responses-mode-enabled').setValue(true)

    const select = wrapper.get('[data-testid="bulk-edit-openai-responses-mode-select"]')
    expect(select.attributes('disabled')).toBeUndefined()
    await select.setValue('force_responses')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { openai_responses_mode: 'force_responses' }
    })
  })

  it('目标变化后不提交已经隐藏的 OpenAI 设置', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-responses-mode-enabled').setValue(true)
    await wrapper.setProps({ selectedPlatforms: ['anthropic'], selectedTypes: ['apikey'] })
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      status: 'active'
    })
  })

  it('至少保留一个端点能力', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-chat_completions"]').setValue(false)
    await wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-embeddings"]').setValue(false)

    expect((wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-embeddings"]').element as HTMLInputElement).checked)
      .toBe(true)
  })

  it('关闭弹窗后重置新增设置的启用状态和值', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    await wrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-long-context-billing-toggle"]').trigger('click')
    await wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-chat_completions"]').setValue(false)
    await wrapper.get('#bulk-edit-openai-responses-mode-enabled').setValue(true)

    await wrapper.setProps({ show: false })
    await nextTick()

    expect((wrapper.get('#bulk-edit-openai-long-context-billing-enabled').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="bulk-edit-openai-long-context-billing-toggle"]').attributes('aria-checked')).toBe('false')
    expect((wrapper.get('#bulk-edit-openai-endpoint-capabilities-enabled').element as HTMLInputElement).checked).toBe(false)
    expect((wrapper.get('[data-testid="bulk-edit-openai-endpoint-capability-chat_completions"]').element as HTMLInputElement).checked).toBe(true)
    expect((wrapper.get('[data-testid="bulk-edit-openai-responses-mode-select"]').element as HTMLSelectElement).value).toBe('auto')
  })

  it('筛选全量模式固定展示影子继承说明并按 filters 提交', async () => {
    const wrapper = mountModal({
      accountIds: [],
      selectedPlatforms: [],
      selectedTypes: [],
      target: {
        mode: 'filtered',
        filters: { platform: 'openai', type: 'oauth', status: 'active' },
        previewCount: 20,
        selectedPlatforms: ['openai'],
        selectedTypes: ['oauth']
      }
    })

    expect(wrapper.get('[data-testid="bulk-edit-openai-long-context-shadow-hint"]').text())
      .toContain('admin.accounts.bulkEdit.longContextShadowHint')
    await wrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-long-context-billing-toggle"]').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: { platform: 'openai', type: 'oauth', status: 'active' },
      extra: { openai_long_context_billing_enabled: true }
    })
  })

  it('成功响应包含影子继承数量时展示专用提示', async () => {
    vi.mocked(adminAPI.accounts.bulkUpdate).mockResolvedValueOnce({
      success: 2,
      failed: 0,
      long_context_inherited_count: 1,
      results: []
    } as any)
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })
    await wrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(showSuccess).toHaveBeenCalledWith('admin.accounts.bulkEdit.successWithInherited')
    expect(translate).toHaveBeenCalledWith('admin.accounts.bulkEdit.successWithInherited', {
      count: 2,
      inherited: 1
    })
  })

  it('部分成功且包含影子继承数量时展示组合提示', async () => {
    vi.mocked(adminAPI.accounts.bulkUpdate).mockResolvedValueOnce({
      success: 1,
      failed: 1,
      long_context_inherited_count: 1,
      results: []
    } as any)
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })
    await wrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('admin.accounts.bulkEdit.partialSuccessWithInherited')
    expect(translate).toHaveBeenCalledWith('admin.accounts.bulkEdit.partialSuccessWithInherited', {
      success: 1,
      failed: 1,
      inherited: 1
    })
  })

  it('全影子长上下文错误使用专用提示并保持弹窗打开', async () => {
    vi.mocked(adminAPI.accounts.bulkUpdate).mockRejectedValueOnce({
      status: 400,
      reason: 'OPENAI_LONG_CONTEXT_PARENT_REQUIRED',
      message: 'select parent'
    })
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })
    await wrapper.get('#bulk-edit-openai-long-context-billing-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('admin.accounts.bulkEdit.longContextParentRequired')
    expect(wrapper.emitted('close')).toBeUndefined()
  })

  it('OpenAI API Key 批量编辑可统一开启上游倍率自动探测', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-upstream-billing-auto-probe-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      upstream_billing_probe_enabled: true
    })
  })

  it('非 OpenAI 平台的 API Key 批量编辑同样可开启上游倍率自动探测', async () => {
    // 探测已放宽到全部 API-key 平台，混合平台选择只要求类型全为 apikey。
    const wrapper = mountModal({
      selectedPlatforms: ['grok', 'anthropic'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-upstream-billing-auto-probe-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      upstream_billing_probe_enabled: true
    })
  })

  it('OpenAI API Key 批量编辑可统一关闭上游倍率自动探测', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })

    await wrapper.get('#bulk-edit-upstream-billing-auto-probe-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-upstream-billing-auto-probe-select"]').setValue('disabled')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      upstream_billing_probe_enabled: false
    })
  })

  it('非 OpenAI API Key 目标不显示上游倍率自动探测批量开关', () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    expect(wrapper.find('#bulk-edit-upstream-billing-auto-probe-enabled').exists()).toBe(false)
  })

  it('筛选结果批量编辑可统一开启上游倍率自动探测', async () => {
    const wrapper = mountModal({
      accountIds: [],
      selectedPlatforms: [],
      selectedTypes: [],
      target: {
        mode: 'filtered',
        filters: { platform: 'openai', type: 'apikey', status: 'active' },
        previewCount: 20,
        selectedPlatforms: ['openai'],
        selectedTypes: ['apikey']
      }
    })

    await wrapper.get('#bulk-edit-upstream-billing-auto-probe-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: { platform: 'openai', type: 'apikey', status: 'active' },
      upstream_billing_probe_enabled: true
    })
  })

  it('筛选 OpenAI 账号批量编辑应提交 Compact 模式和专属模型映射', async () => {
    const wrapper = mountModal({
      accountIds: [],
      selectedPlatforms: [],
      selectedTypes: [],
      target: {
        mode: 'filtered',
        filters: { platform: 'openai' },
        previewCount: 12,
        selectedPlatforms: ['openai'],
        selectedTypes: ['oauth', 'apikey']
      }
    })

    await wrapper.get('#bulk-edit-openai-compact-mode-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-compact-mode-select"]').setValue('force_on')
    await wrapper.get('#bulk-edit-openai-compact-model-mapping-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-edit-openai-compact-model-mapping-add"]').trigger('click')
    const inputs = wrapper.findAll('[data-testid="bulk-edit-openai-compact-model-mapping-input"]')
    await inputs[0].setValue('gpt-5.4')
    await inputs[1].setValue('gpt-5.4-openai-compact')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: { platform: 'openai' },
      extra: {
        openai_compact_mode: 'force_on'
      },
      credentials: {
        compact_model_mapping: {
          'gpt-5.4': 'gpt-5.4-openai-compact'
        }
      }
    })
  })

  it.each(['oauth', 'apikey'])('OpenAI %s 仅关闭自动透传时保留原有模型筛选设置', async (type) => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: [type]
    })

    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_passthrough: false,
        openai_oauth_passthrough: false
      }
    })
  })

  it('明确关闭模型筛选并开启 OpenAI 自动透传时不再同时提交模型限制', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-passthrough-toggle').trigger('click')
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(true)
    await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_passthrough: true,
        openai_passthrough_model_filter: false
      }
    })
    expect(wrapper.text()).toContain('admin.accounts.openai.modelRestrictionDisabledByPassthrough')
  })

  it('can bulk-enable passthrough model filtering and submit an explicit whitelist', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'] })
    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-passthrough-toggle').trigger('click')
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-openai-passthrough-model-filter"]').setValue(true)
    await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
    wrapper.findComponent({ name: 'ModelWhitelistSelector' }).vm.$emit('update:modelValue', ['qwen3.8-max'])
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { openai_passthrough: true, openai_passthrough_model_filter: true },
      credentials: { model_mapping: { 'qwen3.8-max': 'qwen3.8-max' } }
    })
  })

  it.each([
    ['oauth', true],
    ['oauth', false],
    ['apikey', true],
    ['apikey', false]
  ])('can set model filtering to %s/%s without changing passthrough', async (type, enabled) => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: [type] })
    const filter = wrapper.get('[data-testid="bulk-openai-passthrough-model-filter"]')
    expect(filter.attributes('disabled')).toBeDefined()
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(true)
    await filter.setValue(enabled)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { openai_passthrough_model_filter: enabled }
    })
  })

  it('can update a whitelist while preserving existing passthrough model filtering', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['oauth'] })
    await wrapper.get('#bulk-edit-openai-passthrough-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-passthrough-toggle').trigger('click')
    await wrapper.get('#bulk-edit-model-restriction-enabled').setValue(true)
    wrapper.findComponent(ModelWhitelistSelector).vm.$emit('update:modelValue', ['qwen3.8-max'])
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: { openai_passthrough: true },
      credentials: { model_mapping: { 'qwen3.8-max': 'qwen3.8-max' } }
    })
    expect(wrapper.text()).not.toContain('admin.accounts.openai.modelRestrictionDisabledByPassthrough')
  })

  it('can independently disable model filtering for filtered results', async () => {
    const wrapper = mountModal({
      accountIds: [],
      target: {
        mode: 'filtered',
        filters: { platform: 'openai', status: 'active' },
        previewCount: 12,
        selectedPlatforms: ['openai'],
        selectedTypes: ['oauth', 'apikey']
      }
    })
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: { platform: 'openai', status: 'active' },
      extra: { openai_passthrough_model_filter: false }
    })
  })

  it('omits model filtering after its modification checkbox is cleared', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'] })
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-openai-passthrough-model-filter"]').setValue(true)
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { status: 'active' })
  })

  it('resets model filtering and its modification checkbox when reopened', async () => {
    const wrapper = mountModal({ selectedPlatforms: ['openai'], selectedTypes: ['apikey'] })
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-openai-passthrough-model-filter"]').setValue(true)
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    expect((wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').element as HTMLInputElement).checked).toBe(false)
    expect((wrapper.get('[data-testid="bulk-openai-passthrough-model-filter"]').element as HTMLInputElement).checked).toBe(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], { status: 'active' })
  })

  it('omits model filtering when the target changes to mixed platforms', async () => {
    const wrapper = mountModal({
      accountIds: [],
      target: {
        mode: 'filtered',
        filters: { platform: 'openai' },
        previewCount: 12,
        selectedPlatforms: ['openai'],
        selectedTypes: ['apikey']
      }
    })
    await wrapper.get('#bulk-edit-openai-passthrough-model-filter-enabled').setValue(true)
    await wrapper.get('[data-testid="bulk-openai-passthrough-model-filter"]').setValue(true)
    await wrapper.setProps({
      target: {
        mode: 'filtered',
        filters: { status: 'active' },
        previewCount: 20,
        selectedPlatforms: ['openai', 'anthropic'],
        selectedTypes: ['apikey']
      }
    })
    expect(wrapper.find('#bulk-edit-openai-passthrough-model-filter-enabled').exists()).toBe(false)
    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: { status: 'active' },
      status: 'active'
    })
  })

  it('filtered-results 模式下应提交 filters 而不是 account_ids', async () => {
    const wrapper = mountModal({
      accountIds: [],
      target: {
        mode: 'filtered',
        filters: {
          platform: 'openai',
          type: 'oauth',
          status: 'active',
          group: '12',
          search: 'bulk-target',
          privacy_mode: 'training_set_cf_blocked'
        },
        previewCount: 5,
        selectedPlatforms: ['openai'],
        selectedTypes: ['oauth']
      }
    })

    await wrapper.get('#bulk-edit-status-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: {
        platform: 'openai',
        type: 'oauth',
        status: 'active',
        group: '12',
        search: 'bulk-target',
        privacy_mode: 'training_set_cf_blocked'
      },
      status: 'active'
    })
  })
  // issue #6327：批量编辑无法把 Codex 指纹收敛关掉。
  //
  // 批量更新走 JSONB 顶层合并（extra = COALESCE(extra,'{}') || payload），删掉 payload
  // 里的键只表示「本次不更新该键」，清不掉账号已有的 device/session/full；而且只删不写会让
  // payload 退化成 {extra:{}}，被后端 len(req.Extra) > 0 判为空更新直接 400
  // "No updates provided"。Create/Edit 那两个表单能删键，是因为它们提交完整 extra 对象、
  // 后端整体 SetExtra 覆盖——两种持久化语义不能共用同一套写法。
  it('OpenAI OAuth 批量编辑选择「关闭」时应显式提交 codex_fingerprint_mode=off（issue #6327）', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    // 下拉框默认就是 off，用户只勾选「编辑该项」即提交——正是 issue 描述的操作路径。
    await wrapper.get('#bulk-edit-openai-codex-fingerprint-mode-enabled').setValue(true)
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        codex_fingerprint_mode: 'off'
      }
    })

    // 缺陷时期的形状：extra 为空对象，后端必然回 400。显式钉死不得回退。
    const payload = vi.mocked(adminAPI.accounts.bulkUpdate).mock.calls[0][1] as {
      extra: Record<string, unknown>
    }
    expect(Object.keys(payload.extra).length).toBeGreaterThan(0)
  })

  // 与兄弟字段 codex_cli_only 的写法对齐：关闭态同样落显式值，不靠省略表达。
  it('OpenAI OAuth 批量编辑显式 opt-in 模式仍原样提交', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-codex-fingerprint-mode-enabled').setValue(true)
    await wrapper
      .get('[data-testid="bulk-codex-fingerprint-mode-select"]')
      .setValue('session')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        codex_fingerprint_mode: 'session'
      }
    })
  })

  // 未勾选「编辑该项」时不得写入该键，否则批量编辑别的字段会顺手清掉账号的收敛设置。
  it('未勾选编辑该项时不写入 codex_fingerprint_mode', async () => {
    const wrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })

    await wrapper.get('#bulk-edit-openai-codex-cli-only-enabled').setValue(true)
    await wrapper.get('#bulk-edit-openai-codex-cli-only-toggle').trigger('click')
    await wrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        codex_cli_only: true
      }
    })
  })

  it('仅对全 OpenAI API Key 账号显示忽略上游 default 档位降级开关并独立提交布尔值', async () => {
    const nonApiKey = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth']
    })
    expect(
      nonApiKey.find('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled').exists()
    ).toBe(false)
    nonApiKey.unmount()

    const mixedTypes = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['oauth', 'apikey']
    })
    expect(
      mixedTypes.find('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled').exists()
    ).toBe(false)
    mixedTypes.unmount()

    const enabledWrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    await enabledWrapper
      .get('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled')
      .setValue(true)
    await enabledWrapper
      .get('[data-testid="bulk-edit-openai-ignore-default-service-tier-downgrade-toggle"]')
      .trigger('click')
    await enabledWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenLastCalledWith([1, 2], {
      extra: {
        openai_ignore_default_service_tier_downgrade: true
      }
    })
    enabledWrapper.unmount()

    vi.mocked(adminAPI.accounts.bulkUpdate).mockClear()
    const disabledWrapper = mountModal({
      selectedPlatforms: ['openai'],
      selectedTypes: ['apikey']
    })
    await disabledWrapper
      .get('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled')
      .setValue(true)
    await disabledWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith([1, 2], {
      extra: {
        openai_ignore_default_service_tier_downgrade: false
      }
    })
    disabledWrapper.unmount()
  })

  it('支持筛选结果批量编辑并能通过取消勾选或重新打开弹窗重置忽略上游 default 档位降级开关', async () => {
    vi.mocked(adminAPI.accounts.bulkUpdate).mockClear()
    const filteredWrapper = mountModal({
      accountIds: [],
      selectedPlatforms: [],
      selectedTypes: [],
      target: {
        mode: 'filtered',
        previewCount: 5,
        filters: { platform: 'openai', type: 'apikey' },
        selectedPlatforms: ['openai'],
        selectedTypes: ['apikey']
      }
    })

    await filteredWrapper
      .get('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled')
      .setValue(true)
    await filteredWrapper
      .get('[data-testid="bulk-edit-openai-ignore-default-service-tier-downgrade-toggle"]')
      .trigger('click')
    await filteredWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: {
        platform: 'openai',
        type: 'apikey'
      },
      extra: { openai_ignore_default_service_tier_downgrade: true }
    })

    // 关闭再重新打开后复选框与开关均应复位
    await filteredWrapper.setProps({ show: false })
    await filteredWrapper.setProps({ show: true })
    expect(
      (
        filteredWrapper.get('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled')
          .element as HTMLInputElement
      ).checked
    ).toBe(false)
    expect(
      filteredWrapper
        .get('[data-testid="bulk-edit-openai-ignore-default-service-tier-downgrade-toggle"]')
        .attributes('aria-checked')
    ).toBe('false')

    // 勾选后再取消勾选并仅修改状态时，不应提交该 extra 键
    vi.mocked(adminAPI.accounts.bulkUpdate).mockClear()
    await filteredWrapper
      .get('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled')
      .setValue(true)
    await filteredWrapper
      .get('[data-testid="bulk-edit-openai-ignore-default-service-tier-downgrade-toggle"]')
      .trigger('click')
    await filteredWrapper
      .get('#bulk-edit-openai-ignore-default-service-tier-downgrade-enabled')
      .setValue(false)
    await filteredWrapper.get('#bulk-edit-status-enabled').setValue(true)
    await filteredWrapper.get('#bulk-edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledTimes(1)
    expect(adminAPI.accounts.bulkUpdate).toHaveBeenCalledWith({
      filters: {
        platform: 'openai',
        type: 'apikey'
      },
      status: 'active'
    })
    filteredWrapper.unmount()
  })
})
