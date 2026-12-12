import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import AccountExecutionSettings from '../AccountExecutionSettings.vue'
import OpenAIUploadTimeoutSettings from '../OpenAIUploadTimeoutSettings.vue'
vi.mock('@/api/admin/vm2apiFeature', () => ({ getVM2APIFeatureSettings: vi.fn().mockResolvedValue({ enabled: true }) }))
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: { connections: vi.fn().mockResolvedValue([{ id: 'conn', name: 'VM', enabled: true }]), status: vi.fn().mockResolvedValue({ observed_state: 'ready' }) } }))
vi.mock('../ExcelOAuthGrantPanel.vue', () => ({ default: { template: '<div data-testid="excel-grant-stub" />' } }))
vi.mock('@/api/admin/siwc', () => ({
  getSIWCStatus: vi.fn().mockResolvedValue({ bound: false, enabled: false }),
  authorizeSIWC: vi.fn(), completeSIWC: vi.fn(), loginSIWCWithSavedCredentials: vi.fn(),
}))
import {
  BUILTIN_PLATFORM_CATALOG,
  resetPlatformCatalog,
  setPlatformCatalog
} from '@/constants/platformCatalog'

const { updateAccountMock, checkMixedChannelRiskMock, previewUpstreamGroup, authIsSimpleMode } = vi.hoisted(() => ({
  updateAccountMock: vi.fn(),
  previewUpstreamGroup: vi.fn(),
  checkMixedChannelRiskMock: vi.fn(),
  authIsSimpleMode: { value: true }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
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
      update: updateAccountMock,
      previewUpstreamGroup,
      checkMixedChannelRisk: checkMixedChannelRiskMock
    },
    settings: {
      getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false, providers: [] }),
      getSettings: vi.fn().mockResolvedValue({})
    },
    tlsFingerprintProfiles: {
      list: vi.fn().mockResolvedValue([])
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
      t: (key: string) => key
    })
  }
})

import EditAccountModal from '../EditAccountModal.vue'
import CodexTicketProxySettings from '../CodexTicketProxySettings.vue'
import RandomProxySettings from '../RandomProxySettings.vue'

const BaseDialogStub = defineComponent({
  name: 'BaseDialog',
  props: {
    show: {
      type: Boolean,
      default: false
    }
  },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>'
})

const ModelWhitelistSelectorStub = defineComponent({
  name: 'ModelWhitelistSelector',
  props: {
    modelMappings: { type: Array, default: () => [] },
    modelValue: {
      type: Array,
      default: () => []
    }
  },
  emits: ['update:modelValue'],
  template: `
    <div>
      <button
        type="button"
        data-testid="rewrite-to-snapshot"
        @click="$emit('update:modelValue', ['gpt-5.2-2025-12-11'])"
      >
        rewrite
      </button>
      <span data-testid="model-whitelist-value">
        {{ Array.isArray(modelValue) ? modelValue.join(',') : '' }}
      </span>
    </div>
  `
})

const SelectStub = defineComponent({
  name: 'SelectStub',
  props: {
    modelValue: {
      type: [String, Number, Boolean, null],
      default: ''
    },
    options: {
      type: Array,
      default: () => []
    }
  },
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
})

const GroupSelectorStub = defineComponent({
  name: 'GroupSelector',
  props: {
    modelValue: {
      type: Array,
      default: () => []
    }
  },
  emits: ['update:modelValue'],
  template: `
    <div data-testid="group-selector">
      <button
        type="button"
        data-testid="set-shadow-group"
        @click="$emit('update:modelValue', [7])"
      >
        group
      </button>
    </div>
  `
})

function buildAccount() {
  return {
    id: 1,
    name: 'OpenAI Key',
    notes: '',
    platform: 'openai',
    type: 'apikey',
    credentials: {
      api_key: 'sk-test',
      base_url: 'https://api.openai.com',
      model_mapping: {
        'gpt-5.2': 'gpt-5.2'
      }
    },
    extra: {},
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    group_ids: [],
    expires_at: null,
    auto_pause_on_expired: false
  } as any
}

function buildOpenAISparkShadowAccount() {
  const account = buildAccount()
  return {
    ...account,
    id: 4,
    name: 'OpenAI Spark Shadow',
    type: 'oauth',
    parent_account_id: 1,
    credentials: {
      access_token: 'parent-access-token',
      refresh_token: 'parent-refresh-token',
      api_key: 'sk-parent',
      base_url: 'https://api.openai.com',
      model_mapping: {
        'gpt-5.3-codex-spark': 'gpt-5.3-codex-spark'
      },
      compact_model_mapping: {
        'gpt-5.3-codex-spark': 'gpt-5.3-codex-spark-compact'
      }
    },
    group_ids: []
  } as any
}

function buildVertexAccount() {
  return {
    id: 2,
    name: 'Vertex SA',
    notes: '',
    platform: 'gemini',
    type: 'service_account',
    credentials: {
      service_account_json: '{"type":"service_account","client_email":"sa@example.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\\nMIIE\\n-----END PRIVATE KEY-----\\n"}',
      project_id: 'demo-project',
      client_email: 'sa@example.iam.gserviceaccount.com',
      location: 'us-central1',
      tier_id: 'vertex'
    },
    extra: {},
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    group_ids: [],
    expires_at: null,
    auto_pause_on_expired: false
  } as any
}

function buildAntigravityAccount(projectId = 'configured-project') {
  return {
    id: 3,
    name: 'Antigravity OAuth',
    notes: '',
    platform: 'antigravity',
    type: 'oauth',
    credentials: {
      antigravity_project_id: projectId,
      model_mapping: {
        'gemini-2.5-flash': 'gemini-2.5-flash'
      }
    },
    extra: {},
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    group_ids: [],
    expires_at: null,
    auto_pause_on_expired: false
  } as any
}

function buildGrokOAuthAccount() {
  return {
    id: 5,
    name: 'Grok OAuth',
    notes: '',
    platform: 'grok',
    type: 'oauth',
    credentials: {
      refresh_token: 'grok-rt',
      base_url: 'https://api.x.ai/v1',
      model_mapping: {
        'grok-latest': 'grok-4.3'
      }
    },
    extra: {},
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    group_ids: [],
    expires_at: null,
    auto_pause_on_expired: false
  } as any
}

function buildGrokAPIKeyAccount() {
  return {
    ...buildAccount(),
    id: 6,
    name: 'Grok API Key',
    platform: 'grok',
    credentials: {},
    credentials_status: { has_api_key: true },
    concurrency: 2
  } as any
}

function buildOpenAISetupTokenAccount() {
  return {
    ...buildAccount(),
    type: 'setup-token',
    extra: {
      openai_oauth_responses_websockets_v2_mode: 'ctx_pool',
      openai_oauth_responses_websockets_v2_enabled: true
    }
  } as any
}

function buildOpenAIOAuthParentAccount() {
  return {
    ...buildAccount(),
    id: 7,
    name: 'OpenAI OAuth Parent',
    type: 'oauth',
    parent_account_id: null,
    credentials: { access_token: 'oauth-token' },
    extra: {}
  } as any
}

function mountModal(account = buildAccount(), renderGroupSelector = false) {
  return mount(EditAccountModal, {
    props: {
      show: true,
      account,
      proxies: [],
      groups: []
    },
    global: {
      stubs: {
        BaseDialog: BaseDialogStub,
        Select: SelectStub,
        Icon: true,
        ProxySelector: true,
        GroupSelector: renderGroupSelector ? false : GroupSelectorStub,
        ModelWhitelistSelector: ModelWhitelistSelectorStub
      }
    }
  })
}

describe('EditAccountModal', () => {
  it('edits VM image declarations while retaining the binding and credentials boundary', async () => {
    const account = { ...buildOpenAIOAuthParentAccount(), extra: { execution_mode: 'vm2api', vm2api_connection_id: 'conn', image_input_models: ['old-vision'], openai_chat_reasoning_content: true } }
    const wrapper = mountModal(account); await flushPromises()
    await wrapper.get('[data-testid="model-image-models"]').setValue('new-vision')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1]).toMatchObject({ extra: {
      execution_mode: 'vm2api', vm2api_connection_id: 'conn', image_input_models: ['new-vision']
    } })
    expect(updateAccountMock.mock.lastCall?.[1]).not.toHaveProperty('credentials')
    expect(updateAccountMock.mock.lastCall?.[1].extra).not.toHaveProperty('openai_chat_reasoning_content')
    wrapper.unmount()
  })
  it('keeps an existing image declaration when unchecked and clears it only through an empty saved list', async () => {
    const account = { ...buildAccount(), extra: { image_input_models: ['vision-model'], local_policy: 'keep' } }
    const wrapper = mountModal(account); await flushPromises()
    expect(wrapper.text()).toContain('admin.accounts.modelCapabilities.imageHint')
    await wrapper.get('[data-testid="model-image-participate"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    const kept = updateAccountMock.mock.lastCall?.[1].extra
    expect(kept.image_input_models).toEqual(['vision-model'])
    wrapper.unmount()
    const reopened = mountModal({ ...account, extra: kept }); await flushPromises()
    expect((reopened.get('[data-testid="model-image-models"]').element as HTMLTextAreaElement).value).toBe('vision-model')
    await reopened.get('[data-testid="model-image-models"]').setValue('')
    await reopened.get('form').trigger('submit.prevent'); await flushPromises()
    const cleared = updateAccountMock.mock.lastCall?.[1].extra
    expect(cleared.image_input_models).toEqual([])
    expect(cleared.local_policy).toBe('keep')
    reopened.unmount()
    const final = mountModal({ ...account, extra: cleared }); await flushPromises()
    expect((final.get('[data-testid="model-image-participate"]').element as HTMLInputElement).checked).toBe(true)
    expect((final.get('[data-testid="model-image-models"]').element as HTMLTextAreaElement).value).toBe('')
    final.unmount()
  })
  it('restores and clears model capabilities without changing unrelated extra', async () => {
    const account = { ...buildAccount(), extra: { image_input_models: ['vision-model'], openai_chat_reasoning_content: true, openai_chat_session_id: true, local_policy: 'keep' } }
    const wrapper = mountModal(account); await flushPromises()
    expect((wrapper.get('[data-testid="model-image-models"]').element as HTMLTextAreaElement).value).toBe('vision-model')
    await wrapper.get('[data-testid="model-image-models"]').setValue('')
    await wrapper.get('[data-testid="model-reasoning-content"]').setValue('disabled')
    await wrapper.get('[data-testid="model-chat-session-id"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1]).toMatchObject({ extra: {
      image_input_models: [], openai_chat_reasoning_content: false, openai_chat_session_id: false, local_policy: 'keep'
    } })
    wrapper.unmount()
  })
  it.each([{}, []])('preserves Qwen inherited text capabilities on an untouched save (%j)', async capabilities => {
    const account={...buildAccount(),platform:'qwen',type:'apikey',credentials:{api_key:'synthetic',base_url:'https://example.test/v1',openai_capabilities:capabilities},extra:{}} as any
    updateAccountMock.mockResolvedValue(account);checkMixedChannelRiskMock.mockResolvedValue({has_risk:false})
    const wrapper=mountModal(account);await flushPromises()
    await wrapper.get('form').trigger('submit.prevent');await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1].credentials.openai_capabilities).toEqual(capabilities)
    wrapper.unmount()
  })
  it.each([{}, []])('preserves Qwen inherited text capabilities when enabling then disabling videos (%j)', async capabilities => {
    const account={...buildAccount(),platform:'qwen',type:'apikey',credentials:{api_key:'synthetic',base_url:'https://example.test/v1',openai_capabilities:capabilities},extra:{}} as any
    updateAccountMock.mockResolvedValue(account);checkMixedChannelRiskMock.mockResolvedValue({has_risk:false})
    const wrapper=mountModal(account);await flushPromises()
    await wrapper.get('[data-testid="openai-videos-capability"]').setValue(true)
    await wrapper.get('form').trigger('submit.prevent');await flushPromises()
    const enabled=updateAccountMock.mock.lastCall?.[1].credentials.openai_capabilities
    if(Array.isArray(enabled)) expect(enabled).toEqual(expect.arrayContaining(['chat_completions','embeddings','videos']))
    else expect(enabled).toMatchObject({chat_completions:true,embeddings:true,videos:true})
    await wrapper.get('[data-testid="openai-videos-capability"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent');await flushPromises()
    const disabled=updateAccountMock.mock.lastCall?.[1].credentials.openai_capabilities
    if(Array.isArray(disabled)) { expect(disabled).toEqual(expect.arrayContaining(['chat_completions','embeddings']));expect(disabled).not.toContain('videos') }
    else expect(disabled).toMatchObject({chat_completions:true,embeddings:true,videos:false})
    wrapper.unmount()
  })
  it('restores and explicitly disables adopted TTL without dropping stored credentials', async () => {
    const account={...buildAccount(),platform:'anthropic',type:'apikey',credentials:{api_key:'synthetic',base_url:'https://example.test'},extra:{cache_ttl_billing_from_request:true,local_policy:'keep'}} as any
    checkMixedChannelRiskMock.mockResolvedValue({has_risk:false});updateAccountMock.mockResolvedValue(account)
    const wrapper=mountModal(account);await flushPromises()
    expect((wrapper.get('[data-testid="request-cache-ttl"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('[data-testid="request-cache-ttl"]').setValue(false)
    await wrapper.get('form').trigger('submit.prevent');await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1]).toMatchObject({extra:{cache_ttl_billing_from_request:false,local_policy:'keep'},credentials:{api_key:'synthetic'}})
    wrapper.unmount()
  })
  it('reloads and clears a native OpenAI RPM ceiling independently', async () => {
    const wrapper = mountModal({ ...buildOpenAIOAuthParentAccount(), extra: { base_rpm: 12, openai_cps_enabled: true } })
    await flushPromises()
    expect((wrapper.get('[data-testid="openai-rpm-limit"]').element as HTMLInputElement).value).toBe('12')
    await wrapper.get('[data-testid="openai-rpm-limit"]').setValue('0')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1]).toMatchObject({ extra: { base_rpm: 0 } })
    expect(updateAccountMock.mock.lastCall?.[1].extra).not.toHaveProperty('openai_cps_enabled')
    wrapper.unmount()
  })
  it('reloads and disables Qwen cache without enabling strict affinity', async () => {
    const account = { ...buildAccount(), platform: 'qwen', credentials: { base_url: 'https://relay.example.invalid/v1', api_key: 'fixture-key', qwen_session_cache_enabled: true, qwen_strict_session_affinity: false } } as any
    const wrapper = mountModal(account)
    await flushPromises()
    expect((wrapper.get('[data-testid="qwen-session-cache"]').element as HTMLSelectElement).value).toBe('enabled')
    await wrapper.get('[data-testid="qwen-session-cache"]').setValue('disabled')
    await wrapper.get('form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1]).toMatchObject({ credentials: { qwen_session_cache_enabled: false, qwen_strict_session_affinity: false } })
    wrapper.unmount()
  })
  it.each(['vm2api', 'cps'] as const)('saves a ready %s account without local OAuth tokens or local strategies', async provider => {
    const account = { ...buildOpenAIOAuthParentAccount(), credentials: {}, extra: { execution_mode: 'vm2api', vm2api_connection_id: 'conn', vm2api_provider: provider, openai_cps_enabled: true, openai_excel_bps: true, openai_codex_ticket_enabled: true } }
    const wrapper = mountModal(account)
    await flushPromises()
    expect(wrapper.getComponent(AccountExecutionSettings).props('modelValue')).toEqual({ mode: 'vm2api', connectionId: 'conn' })
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({ extra: expect.objectContaining({ execution_mode: 'vm2api', vm2api_connection_id: 'conn', openai_excel_bps: false, openai_codex_ticket_enabled: false }) }))
    expect(updateAccountMock.mock.lastCall?.[1]).not.toHaveProperty('credentials')
    expect(updateAccountMock.mock.lastCall?.[1].extra).not.toHaveProperty('vm2api_provider')
    wrapper.unmount()
  })
  it('ignores retired mode settings while preserving proxy and ordinary account options', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.proxy_id = 7
    account.extra = { openai_cps_enabled: true, openai_cps_ticket_enabled: true, openai_cps_profile: { mode: 'custom' }, openai_cps_tls_strategy: 'compat', custom_flag: 'keep' }
    const wrapper = mountModal(account)
    await flushPromises()
    expect(wrapper.find('[data-testid="edit-openai-cps-mode-toggle"]').exists()).toBe(false)
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const payload = updateAccountMock.mock.lastCall?.[1]
    expect(payload).toMatchObject({ proxy_id: 7, extra: { custom_flag: 'keep' } })
    expect(Object.keys(payload.extra).some(key => key.startsWith('openai_cps_'))).toBe(false)
    wrapper.unmount()
  })
  it('loads and clears the upload override while preserving independent settings', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { openai_upload_timeout_seconds: 120, openai_request_timezone: 'Asia/Shanghai' }
    const wrapper = mountModal(account)
    await flushPromises()
    expect(wrapper.getComponent(OpenAIUploadTimeoutSettings).props('modelValue')).toBe(120)
    wrapper.getComponent(OpenAIUploadTimeoutSettings).vm.$emit('update:modelValue', null)
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1].extra).toMatchObject({ openai_upload_timeout_seconds: null, openai_request_timezone: 'Asia/Shanghai' })
    wrapper.unmount()
  })
  it('loads and explicitly clears the request timezone without replacing the primary credentials', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { openai_request_timezone: 'Asia/Shanghai' }
    const wrapper = mountModal(account)
    await flushPromises()
    expect((wrapper.get('[data-testid="edit-request-timezone"]').element as HTMLInputElement).value).toBe('Asia/Shanghai')
    await wrapper.get('[data-testid="edit-request-timezone"]').setValue('')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1].extra.openai_request_timezone).toBe('')
    wrapper.unmount()
  })






  it('passes the resolved subscription country only for OAuth accounts', () => {
    const oauth = buildOpenAIOAuthParentAccount()
    oauth.credentials = { access_token: 'oauth-token', price_country: ' jp ' }
    const oauthWrapper = mountModal(oauth)
    expect(oauthWrapper.getComponent(RandomProxySettings).props('regionCountry')).toBe('JP')
    oauthWrapper.unmount()

    const apiKeyWrapper = mountModal(buildAccount())
    expect(apiKeyWrapper.getComponent(RandomProxySettings).props('regionCountry')).toBeUndefined()
    apiKeyWrapper.unmount()
  })

  it('filters forwarding proxies by billing region and retains a selected Philippine proxy', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.proxy_id = 2
    account.extra = { proxy_region_mode: 'billing' }
    account.credentials = { ...account.credentials, billing_currency: 'JPY' }
    const wrapper = mountModal(account)
    await wrapper.setProps({ proxies: [
      { id: 1, country_code: 'JP' }, { id: 2, country_code: 'PH' }, { id: 3, country_code: 'US' }
    ] as any })
    const selector = wrapper.getComponent({ name: 'ProxySelector' })
    expect(selector.props('proxies').map((proxy: { id: number }) => proxy.id)).toEqual([1, 2])
    expect(selector.props('modelValue')).toBe(2)
    expect(wrapper.text()).toContain('admin.accounts.proxyRegion.fixedMismatch')
    selector.vm.$emit('update:modelValue', 1)
    await nextTick()
    expect(selector.props('proxies').map((proxy: { id: number }) => proxy.id)).toEqual([1])
    wrapper.unmount()
  })

  it('loads and edits the billing fallback country across forwarding and ticket proxy choices', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { custom_flag: 'keep', proxy_region_mode: 'billing', proxy_region_fallback_country: ' jp ' }
    account.credentials = { ...account.credentials, billing_currency: 'USD' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.setProps({ proxies: [
      { id: 1, country_code: 'JP' }, { id: 2, country_code: 'PH' }, { id: 3, country_code: 'US' }
    ] as any })
    const fallback = wrapper.get<HTMLSelectElement>('[data-testid="proxy-region-fallback-country"]')
    const selector = wrapper.getComponent({ name: 'ProxySelector' })
    expect(fallback.element.value).toBe('JP')
    expect(selector.props('proxies').map((proxy: { id: number }) => proxy.id)).toEqual([1])
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBe('JP')
    expect(wrapper.getComponent(CodexTicketProxySettings).props('regionCountry')).toBe('JP')
    expect(wrapper.text()).not.toContain('admin.accounts.proxyRegion.unknownBilling')

    await fallback.setValue('PH')
    expect(selector.props('proxies').map((proxy: { id: number }) => proxy.id)).toEqual([2])
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBe('PH')
    expect(wrapper.getComponent(CodexTicketProxySettings).props('regionCountry')).toBe('PH')
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({
      extra: expect.objectContaining({ custom_flag: 'keep', proxy_region_mode: 'billing', proxy_region_fallback_country: 'PH' }),
      credentials: expect.objectContaining({ billing_currency: 'USD' })
    }))
    wrapper.unmount()
  })

  it.each(['billing', undefined])('explicitly clears a saved fallback country with %s region mode', async mode => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { ...(mode ? { proxy_region_mode: mode } : {}), proxy_region_fallback_country: 'JP' }
    account.credentials = { ...account.credentials, billing_currency: 'USD' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="proxy-region-fallback-country"]').setValue('')
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBeUndefined()
    expect(wrapper.text()).toContain('admin.accounts.proxyRegion.unknownBilling')
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({
      extra: expect.objectContaining({ proxy_region_mode: 'billing', proxy_region_fallback_country: '' })
    }))
    wrapper.unmount()
  })

  it('keeps dormant fallback inactive until an implicit OAuth account explicitly enables it', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { proxy_region_fallback_country: 'JP' }
    account.credentials = { ...account.credentials, billing_currency: 'USD' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const fallback = wrapper.get<HTMLSelectElement>('[data-testid="proxy-region-fallback-country"]')
    expect(fallback.element.value).toBe('')
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBeUndefined()
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls.at(-1)?.[1].extra).not.toHaveProperty('proxy_region_mode')
    expect(updateAccountMock.mock.calls.at(-1)?.[1].extra.proxy_region_fallback_country).toBe('JP')

    await fallback.setValue('JP')
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBe('JP')
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls.at(-1)?.[1].extra).toMatchObject({ proxy_region_mode: 'billing', proxy_region_fallback_country: 'JP' })
    wrapper.unmount()
  })

  it.each([
    { credentials: { price_country: 'PH', billing_currency: 'JPY' }, country: 'PH' },
    { credentials: { billing_currency: 'JPY' }, country: 'JP' }
  ])('prioritizes billing evidence over fallback country: $country', async ({ credentials, country }) => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { proxy_region_mode: 'billing', proxy_region_fallback_country: 'US' }
    account.credentials = { ...account.credentials, ...credentials }
    const wrapper = mountModal(account)
    await wrapper.setProps({ proxies: [
      { id: 1, country_code: 'JP' }, { id: 2, country_code: 'PH' }, { id: 3, country_code: 'US' }
    ] as any })
    expect(wrapper.get<HTMLSelectElement>('[data-testid="proxy-region-fallback-country"]').element.value).toBe('US')
    expect(wrapper.getComponent({ name: 'ProxySelector' }).props('proxies')).toEqual([expect.objectContaining({ country_code: country })])
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBe(country)
    expect(wrapper.getComponent(CodexTicketProxySettings).props('regionCountry')).toBe(country)
    wrapper.unmount()
  })

  it('resets unsaved fallback edits when switching accounts without adding an implicit region policy', async () => {
    const first = buildOpenAIOAuthParentAccount()
    first.extra = { proxy_region_mode: 'billing', proxy_region_fallback_country: 'JP' }
    const wrapper = mountModal(first)
    await wrapper.get('[data-testid="proxy-region-fallback-country"]').setValue('PH')
    const second = { ...buildOpenAIOAuthParentAccount(), id: 8, extra: { proxy_region_mode: 'billing', proxy_region_fallback_country: 'US' } }
    await wrapper.setProps({ account: second })
    expect(wrapper.get<HTMLSelectElement>('[data-testid="proxy-region-fallback-country"]').element.value).toBe('US')
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBe('US')

    const third = { ...buildOpenAIOAuthParentAccount(), id: 9 }
    await wrapper.setProps({ account: third })
    expect(wrapper.get<HTMLSelectElement>('[data-testid="proxy-region-fallback-country"]').element.value).toBe('')
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBeUndefined()
    updateAccountMock.mockReset().mockResolvedValue(third)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls.at(-1)?.[0]).toBe(third.id)
    expect(updateAccountMock.mock.calls.at(-1)?.[1].extra).not.toHaveProperty('proxy_region_mode')
    expect(updateAccountMock.mock.calls.at(-1)?.[1].extra).not.toHaveProperty('proxy_region_fallback_country')
    wrapper.unmount()
  })

  it('keeps implicit OAuth region policy omitted until the user explicitly disables it', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.credentials = { ...account.credentials, price_country: 'JP' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.get<HTMLSelectElement>('[data-testid="proxy-region-mode"]').element.value).toBe('billing')
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls.at(-1)?.[1].extra).not.toHaveProperty('proxy_region_mode')

    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('off')
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBeUndefined()
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls.at(-1)?.[1].extra).toMatchObject({ proxy_region_mode: 'off', proxy_region_country: '' })
    wrapper.unmount()
  })

  it('saves region independently while retaining proxy settings, ticket strategy, and billing evidence', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { custom_flag: 'keep', proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [2], codex_ticket_proxy_strategy: 'round_robin' }
    account.credentials = { ...account.credentials, billing_currency: 'JPY', price_country: '' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('billing')
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({
      extra: expect.objectContaining({ custom_flag: 'keep', random_proxy_pool_ids: [2], codex_ticket_proxy_strategy: 'round_robin', proxy_region_mode: 'billing', proxy_region_country: '' }),
      credentials: expect.objectContaining({ billing_currency: 'JPY', price_country: '' })
    }))
    wrapper.unmount()
  })

  it.each(['billing', 'manual'])('explicitly disables existing %s region matching without replacing a fixed proxy', async mode => {
    const account = buildOpenAIOAuthParentAccount()
    account.proxy_id = 2
    account.extra = { proxy_region_mode: mode, proxy_region_country: 'JP', proxy_region_fallback_country: 'PH' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('off')
    expect(wrapper.find('[data-testid="proxy-region-fallback-country"]').exists()).toBe(false)
    expect(wrapper.getComponent(RandomProxySettings).props('regionCountry')).toBeUndefined()
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({ proxy_id: 2, extra: expect.objectContaining({ proxy_region_mode: 'off', proxy_region_country: '', proxy_region_fallback_country: '' }) }))
    wrapper.unmount()
  })

  it.each([
    { proxyId: 7, extra: {} },
    { proxyId: null, extra: { proxy_mode: 'random', random_proxy_pool_scope: 'all' } },
    { proxyId: null, extra: { proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [7] } },
    { proxyId: null, extra: { proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7 } }
  ])('explicitly follows account outbound settings without a second selection: $extra.random_proxy_pool_scope', async ({ proxyId, extra }) => {
    const account = buildOpenAIOAuthParentAccount()
    account.proxy_id = proxyId
    account.extra = extra
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await flushPromises()
    expect(wrapper.getComponent(CodexTicketProxySettings).props('modelValue').mode).toBe('inherit')
    await wrapper.get('[data-testid="codex-ticket-proxy-account"]').setValue(true)
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({
      proxy_id: proxyId ?? 0,
      extra: expect.objectContaining({ ...extra, codex_ticket_proxy_mode: 'account', codex_ticket_proxy_id: 0 })
    }))
    wrapper.unmount()
  })

  it('saves the ticket proxy separately and preserves outbound random proxy settings', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { custom_flag: 'keep', proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [2] }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.setProps({ proxies: [{ id: 7, name: 'Ticket', protocol: 'http', host: 'ticket.example', port: 8080, status: 'active' }] as any })
    wrapper.getComponent(CodexTicketProxySettings).vm.$emit('update:modelValue', { mode: 'fixed', proxyId: 7 })
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({
      proxy_id: 0,
      extra: expect.objectContaining({ custom_flag: 'keep', proxy_mode: 'random', random_proxy_pool_ids: [2], codex_ticket_proxy_mode: 'fixed', codex_ticket_proxy_id: 7 })
    }))
    wrapper.unmount()
  })

  it('blocks an unavailable saved ticket proxy and allows explicit global inheritance', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.proxy_id = 2
    account.extra = { codex_ticket_proxy_mode: 'fixed', codex_ticket_proxy_id: 99 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.getComponent(CodexTicketProxySettings).props('modelValue')).toEqual({ mode: 'fixed', proxyId: 99, strategy: 'affinity' })
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="codex-ticket-proxy-inherit"]').setValue(true)
    await wrapper.get('#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledWith(account.id, expect.objectContaining({
      proxy_id: 2, extra: expect.objectContaining({ codex_ticket_proxy_mode: 'inherit', codex_ticket_proxy_id: 0 })
    }))
    wrapper.unmount()
  })

  it('hides account ticket overrides for API keys and shadow accounts', () => {
    for (const account of [buildAccount(), buildOpenAISparkShadowAccount()]) {
      const wrapper = mountModal(account)
      expect(wrapper.findComponent(CodexTicketProxySettings).exists()).toBe(false)
      wrapper.unmount()
    }
  })

  beforeEach(() => {
    authIsSimpleMode.value = true
  })

  afterEach(() => vi.useRealTimers())

  it.each([
    { mode: 'legacy', fingerprint: 'session' },
    { mode: 'mode2', fingerprint: 'full' }
  ])('routes $mode fingerprint changes through protection management', ({ mode, fingerprint }) => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = {
      anti_degrade: { enabled: true, mode },
      codex_fingerprint_mode: fingerprint,
      enable_tls_fingerprint: true
    }
    const wrapper = mountModal(account)
    const select = wrapper.get<HTMLSelectElement>('[data-testid="edit-codex-fingerprint-mode-select"]')
    expect(select.element.value).toBe(fingerprint)
    expect(select.element.disabled).toBe(true)
    expect(wrapper.get('[data-testid="protection-managed-notice"] a').attributes('href'))
      .toBe('/admin/account-protection?account_id=7')
    wrapper.unmount()
  })

  it.each([undefined, 'invalid', { enabled: false, mode: 'mode2' }, { enabled: true, mode: 'generic' }])(
    'keeps unmanaged fingerprint settings editable', (marker) => {
      const account = buildOpenAIOAuthParentAccount()
      account.extra = { anti_degrade: marker, codex_fingerprint_mode: 'off' }
      const wrapper = mountModal(account)
      expect(wrapper.get<HTMLSelectElement>('[data-testid="edit-codex-fingerprint-mode-select"]').element.disabled).toBe(false)
      expect(wrapper.find('[data-testid="protection-managed-notice"]').exists()).toBe(false)
      wrapper.unmount()
    }
  )

  it('loads and disables daily cooldown without losing unrelated extra or proxy reuse', async () => {
    const account = buildAccount()
    account.extra = {
      custom_flag: 'keep', proxy_mode: 'random', random_proxy_max_reuse_minutes: 120,
      daily_cooldown: { enabled: true, start: '22:15', end: '07:30', timezone: 'UTC' }
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.getComponent('[data-testid="daily-cooldown-start"]').props('modelValue')).toBe('22:15')
    expect(wrapper.get('[data-testid="daily-cooldown-timezone"]').element).toHaveProperty('value', 'UTC')
    expect(wrapper.find('[data-testid="random-proxy-reuse-minutes"]').exists()).toBe(false)
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toMatchObject({
      custom_flag: 'keep', proxy_mode: 'random', random_proxy_max_reuse_minutes: 120,
      daily_cooldown: { enabled: false }
    })
    wrapper.unmount()
  })

  it('does not introduce a cooldown on legacy accounts when editing unrelated fields', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.get('[data-testid="daily-cooldown-enabled"]').attributes('aria-checked')).toBe('false')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('daily_cooldown')
    wrapper.unmount()
  })

  it('allows disabling cooldown after making its hidden times and timezone invalid', async () => {
    const account = buildAccount()
    account.extra = { custom_flag: 'keep', daily_cooldown: { enabled: true, start: '23:00', end: '08:00', timezone: 'Asia/Shanghai' } }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    wrapper.getComponent('[data-testid="daily-cooldown-end"]').vm.$emit('update:modelValue', '23:00')
    await nextTick()
    await wrapper.get('[data-testid="daily-cooldown-timezone"]').setValue('Invalid/Zone')
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra.daily_cooldown).toEqual({ enabled: false })
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra.custom_flag).toBe('keep')
    wrapper.unmount()
  })

  it('preserves selected unavailable proxies while editing an account', async () => {
    const account = buildAccount()
    account.extra = { proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [99], random_proxy_empty_pool_policy: 'direct' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.get('[data-testid="random-proxy-scope"]').element).toHaveProperty('value', 'selected')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]).toMatchObject({
      proxy_id: 0,
      extra: { proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [99], random_proxy_empty_pool_policy: 'direct' }
    })
    wrapper.unmount()
  })

  it('blocks saving an explicitly selected empty proxy pool', async () => {
    const account = buildAccount()
    account.extra = { proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [] }
    updateAccountMock.mockReset()
    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('initializes group random mode and removes the stale group when switching to global', async () => {
    const account = buildAccount()
    account.extra = { custom_flag: 'keep', proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await flushPromises()
    expect(wrapper.get('[data-testid="random-proxy-group"]').element).toHaveProperty('value', '7')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toMatchObject({
      custom_flag: 'keep', random_proxy_pool_scope: 'group', random_proxy_group_id: 7
    })
    await wrapper.get('[data-testid="random-proxy-scope"]').setValue('all')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls.at(-1)?.[1]?.extra).toMatchObject({
      custom_flag: 'keep', random_proxy_pool_scope: 'all', random_proxy_group_id: null
    })
    wrapper.unmount()
  })

  it('blocks a deleted group and clears its settings when random mode is disabled', async () => {
    const account = buildAccount()
    account.extra = { custom_flag: 'keep', proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 99 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await flushPromises()
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toMatchObject({ custom_flag: 'keep', proxy_mode: '' })
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('random_proxy_group_id')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('random_proxy_pool_scope')
    wrapper.unmount()
  })

  it.each([null, 7])('explicitly disables existing group random mode when choosing fixed proxy %s', async proxyId => {
    const account = buildAccount()
    account.extra = { custom_flag: 'keep', proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await flushPromises()
    await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(false)
    wrapper.findComponent({ name: 'ProxySelector' }).vm.$emit('update:modelValue', proxyId)
    await nextTick()
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload.proxy_id).toBe(proxyId ?? 0)
    expect(payload.extra).toMatchObject({ custom_flag: 'keep', proxy_mode: '' })
    expect(payload.extra).not.toHaveProperty('random_proxy_group_id')
    expect(payload.extra).not.toHaveProperty('random_proxy_pool_scope')
    wrapper.unmount()
  })

  it('saves and restores Excel BPS independently of existing OAuth settings', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.credentials = { access_token: 'test-token', chatgpt_account_id: 'test-account' }
    account.extra = { unrelated: 'preserve', openai_oauth_responses_websockets_v2_mode: 'ctx_pool' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="excel-bps-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(wrapper.find('[data-testid="excel-bps-cache-creation-as-input"]').exists()).toBe(false)
    await toggle.trigger('click')
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-cache-creation-as-input"]').element.checked).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_excel_bps).toBe(true)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_excel_bps_cache_creation_as_input).toBeUndefined()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.unrelated).toBe('preserve')
  })

  it('saves and restores the selected Prism models without changing other OAuth settings', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = { unrelated: 'preserve' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)

    await wrapper.get('[data-testid="openai-prism-browser-oauth-toggle"]').setValue(true)
    await wrapper.get('[data-testid="prism-model-gpt-6-luna"]').setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const saved = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(saved).toMatchObject({ openai_prism_browser: true, unrelated: 'preserve' })
    expect(saved.openai_prism_browser_models).not.toContain('gpt-6-luna')

    await wrapper.setProps({ account: { ...account, extra: saved } })
    expect(wrapper.get<HTMLInputElement>('[data-testid="prism-model-gpt-6-luna"]').element.checked).toBe(false)
    await wrapper.get('[data-testid="openai-prism-browser-oauth-toggle"]').setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra).not.toHaveProperty('openai_prism_browser')
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra).not.toHaveProperty('openai_prism_browser_models')
    wrapper.unmount()
  })

  it('does not allow enabling BPS for a known Free plan and allows disabling a legacy setting', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.credentials.plan_type = ' FREE '
    account.extra = { openai_excel_bps: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="excel-bps-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(toggle.attributes('disabled')).toBeDefined()
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_excel_bps).toBeUndefined()
    wrapper.unmount()
  })

  it('turns off tickets for all-model Excel BPS and never resends a stale ticket switch', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.credentials = { access_token: 'test-token', chatgpt_account_id: 'test-account' }
    account.extra = { openai_excel_bps: true, codex_ticket_enabled: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.codex_ticket_enabled).toBe(false)

    await wrapper.setProps({ account: { ...account, extra: { openai_excel_bps: true, openai_excel_bps_models: ['gpt-6-astra'], codex_ticket_enabled: true } } })
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra).not.toHaveProperty('codex_ticket_enabled')

    await wrapper.setProps({ account: { ...account, extra: { codex_ticket_enabled: false } } })
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[2]?.[1]?.extra).not.toHaveProperty('codex_ticket_enabled')
    wrapper.unmount()
  })

  it('saves, restores and clears the explicit BPS image omission option', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, unrelated: 'preserve' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-ignore-images"]'
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    await wrapper.get(selector).setValue(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const savedExtra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(savedExtra).toMatchObject({ openai_excel_bps_ignore_images: true, unrelated: 'preserve' })
    await wrapper.setProps({ account: { ...account, extra: savedExtra } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.get(selector).setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra).not.toHaveProperty('openai_excel_bps_ignore_images')
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra?.unrelated).toBe('preserve')
  })

  it('resets BPS image omission across accounts and clears it when BPS is disabled', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_ignore_images: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-ignore-images"]'
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.setProps({ account: { ...account, id: 2, extra: { openai_excel_bps: true } } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    await wrapper.setProps({ account })
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.find(selector).exists()).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('openai_excel_bps_ignore_images')
  })

  it('hides BPS image omission for API keys and shadow accounts with stale settings', () => {
    for (const account of [buildAccount(), buildOpenAISparkShadowAccount()]) {
      account.extra = { openai_excel_bps: true, openai_excel_bps_ignore_images: true }
      const wrapper = mountModal(account)
      expect(wrapper.find('[data-testid="excel-bps-ignore-images"]').exists()).toBe(false)
      wrapper.unmount()
    }
  })

  it('saves, restores and clears Excel BPS cache creation input billing', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, unrelated: 'preserve' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-cache-creation-as-input"]'
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    await wrapper.get(selector).setValue(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const savedExtra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(savedExtra.openai_excel_bps_cache_creation_as_input).toBe(true)
    expect(savedExtra.openai_excel_bps).toBe(true)
    expect(savedExtra.unrelated).toBe('preserve')

    await wrapper.setProps({ account: { ...account, extra: savedExtra } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.get(selector).setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const clearedExtra = updateAccountMock.mock.calls[1]?.[1]?.extra
    expect(clearedExtra.openai_excel_bps_cache_creation_as_input).toBeUndefined()
    expect(clearedExtra.openai_excel_bps).toBe(true)
    expect(clearedExtra.unrelated).toBe('preserve')
  })

  it('clears cache creation input billing when Excel BPS is disabled', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_cache_creation_as_input: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.find('[data-testid="excel-bps-cache-creation-as-input"]').exists()).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const extra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(extra.openai_excel_bps).toBeUndefined()
    expect(extra.openai_excel_bps_cache_creation_as_input).toBeUndefined()
  })

  it('resets the BPS billing checkbox when editing a different account', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_cache_creation_as_input: true }
    const wrapper = mountModal(account)
    await wrapper.setProps({ account: { ...account, id: 2, extra: { openai_excel_bps: true } } })
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-cache-creation-as-input"]').element.checked).toBe(false)
  })

  it('hides BPS cache billing for API keys and shadow accounts even with stale settings', () => {
    for (const account of [buildAccount(), buildOpenAISparkShadowAccount()]) {
      account.extra = { openai_excel_bps: true, openai_excel_bps_cache_creation_as_input: true }
      const wrapper = mountModal(account)
      expect(wrapper.find('[data-testid="excel-bps-cache-creation-as-input"]').exists()).toBe(false)
      wrapper.unmount()
    }
  })

  it('saves, restores and clears the BPS auto-disable option', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, unrelated: 'preserve' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-auto-disable-on-403"]'
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    await wrapper.get(selector).setValue(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const savedExtra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(savedExtra.openai_excel_bps_auto_disable_on_403).toBe(true)
    expect(savedExtra.openai_excel_bps).toBe(true)
    expect(savedExtra.unrelated).toBe('preserve')

    await wrapper.setProps({ account: { ...account, extra: savedExtra } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.get(selector).setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const clearedExtra = updateAccountMock.mock.calls[1]?.[1]?.extra
    expect(clearedExtra.openai_excel_bps_auto_disable_on_403).toBeUndefined()
    expect(clearedExtra.openai_excel_bps).toBe(true)
    expect(clearedExtra.unrelated).toBe('preserve')
    wrapper.unmount()
  })

  it('saves and clears BPS hosted-tool omission independently of other extra fields', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_ignore_encrypted_content: true, unrelated: 'preserve' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-omit-unsupported-tools"]'
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    await wrapper.get(selector).setValue(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const savedExtra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(savedExtra).toMatchObject({
      openai_excel_bps_omit_unsupported_tools: true,
      openai_excel_bps_ignore_encrypted_content: true,
      unrelated: 'preserve'
    })
    await wrapper.setProps({ account: { ...account, extra: savedExtra } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.get(selector).setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const clearedExtra = updateAccountMock.mock.calls[1]?.[1]?.extra
    expect(clearedExtra).not.toHaveProperty('openai_excel_bps_omit_unsupported_tools')
    expect(clearedExtra).toMatchObject({ openai_excel_bps_ignore_encrypted_content: true, unrelated: 'preserve' })
    wrapper.unmount()
  })

  it.each([undefined, false, 'true', 1])('resets hosted-tool omission for an account with legacy value %s', async value => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_omit_unsupported_tools: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-omit-unsupported-tools"]'
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.setProps({ account: { ...account, id: 2, extra: {
      openai_excel_bps: true, openai_excel_bps_omit_unsupported_tools: value, unrelated: 'keep'
    } } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('openai_excel_bps_omit_unsupported_tools')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.unrelated).toBe('keep')
    wrapper.unmount()
  })

  it('removes hosted-tool omission when BPS is disabled', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_omit_unsupported_tools: true, unrelated: 'keep' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.find('[data-testid="excel-bps-omit-unsupported-tools"]').exists()).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const extra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(extra).not.toHaveProperty('openai_excel_bps')
    expect(extra).not.toHaveProperty('openai_excel_bps_omit_unsupported_tools')
    expect(extra?.unrelated).toBe('keep')
    wrapper.unmount()
  })

  it('hides hosted-tool omission for incompatible accounts with stale extra', () => {
    const setupToken = { ...buildAccount(), type: 'setup-token' as const }
    const anthropic = { ...buildAccount(), platform: 'anthropic' as const, type: 'oauth' as const }
    for (const account of [buildAccount(), setupToken, anthropic, buildOpenAISparkShadowAccount()]) {
      account.extra = { openai_excel_bps: true, openai_excel_bps_omit_unsupported_tools: true }
      const wrapper = mountModal(account)
      expect(wrapper.find('[data-testid="excel-bps-omit-unsupported-tools"]').exists()).toBe(false)
      wrapper.unmount()
    }
  })

  it('saves, restores and clears the BPS encrypted-content option', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, unrelated: 'preserve' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-ignore-encrypted-content"]'
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    await wrapper.get(selector).setValue(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const savedExtra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(savedExtra.openai_excel_bps_ignore_encrypted_content).toBe(true)
    expect(savedExtra.unrelated).toBe('preserve')

    await wrapper.setProps({ account: { ...account, extra: savedExtra } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.find(selector).exists()).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const clearedExtra = updateAccountMock.mock.calls[1]?.[1]?.extra
    expect(clearedExtra.openai_excel_bps).toBeUndefined()
    expect(clearedExtra.openai_excel_bps_ignore_encrypted_content).toBeUndefined()
    expect(clearedExtra.unrelated).toBe('preserve')
    wrapper.unmount()
  })

  it('clears the auto-disable option when manually turning off BPS', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_auto_disable_on_403: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.find('[data-testid="excel-bps-auto-disable-on-403"]').exists()).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const extra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(extra.openai_excel_bps).toBeUndefined()
    expect(extra.openai_excel_bps_auto_disable_on_403).toBeUndefined()
    wrapper.unmount()
  })

  it('restores the opt-in after automatic disable and resets it for another account', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: false, openai_excel_bps_auto_disable_on_403: true }
    const wrapper = mountModal(account)
    const selector = '[data-testid="excel-bps-auto-disable-on-403"]'
    expect(wrapper.find(selector).exists()).toBe(false)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(true)
    await wrapper.setProps({ account: { ...account, id: 2, extra: { openai_excel_bps: true } } })
    expect(wrapper.get<HTMLInputElement>(selector).element.checked).toBe(false)
    wrapper.unmount()
  })

  it('hides the auto-disable option for API keys and shadow accounts', () => {
    for (const account of [buildAccount(), buildOpenAISparkShadowAccount()]) {
      account.extra = { openai_excel_bps: true, openai_excel_bps_auto_disable_on_403: true }
      const wrapper = mountModal(account)
      expect(wrapper.find('[data-testid="excel-bps-auto-disable-on-403"]').exists()).toBe(false)
      wrapper.unmount()
    }
  })

  it.each([0, 7])('saves and restores BPS 403 group target %s independently of disabling BPS', async target => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, unrelated: 'keep' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.setProps({ groups: [{ id: 7, name: 'Quarantine', platform: 'openai' }, { id: 8, name: 'Other', platform: 'anthropic' }] as any })
    const toggle = '[data-testid="excel-bps-auto-move-on-403"]'
    expect(wrapper.get<HTMLInputElement>(toggle).element.checked).toBe(false)
    await wrapper.get(toggle).setValue(true)
    const selector = wrapper.get('[data-testid="excel-bps-403-target-group"]')
    expect(selector.find('option[value="8"]').exists()).toBe(false)
    await selector.setValue(String(target))
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const extra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(extra.openai_excel_bps_auto_move_on_403).toBe(true)
    expect(extra.openai_excel_bps_403_target_group_id).toBe(target)
    expect(extra.openai_excel_bps_auto_disable_on_403).toBeUndefined()
    expect(extra.unrelated).toBe('keep')
    await wrapper.setProps({ account: { ...account, extra } })
    expect(wrapper.get<HTMLInputElement>(toggle).element.checked).toBe(true)
    expect(wrapper.get<HTMLSelectElement>('[data-testid="excel-bps-403-target-group"]').element.value).toBe(String(target))
    await wrapper.get(toggle).setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const cleared = updateAccountMock.mock.calls[1]?.[1]?.extra
    expect(cleared.openai_excel_bps_auto_move_on_403).toBeUndefined()
    expect(cleared.openai_excel_bps_403_target_group_id).toBeUndefined()
    wrapper.unmount()
  })

  it('requires an explicit BPS 403 group choice and resets it when changing accounts', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="excel-bps-auto-move-on-403"]').setValue(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="excel-bps-403-target-group"]').setValue('0')
    await wrapper.setProps({ account: { ...account, id: 2 } })
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-auto-move-on-403"]').element.checked).toBe(false)
    expect(wrapper.find('[data-testid="excel-bps-403-target-group"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('clears BPS 403 group settings when disabling BPS and hides them for ineligible accounts', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_auto_move_on_403: true, openai_excel_bps_403_target_group_id: 0 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const extra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(extra.openai_excel_bps_auto_move_on_403).toBeUndefined()
    expect(extra.openai_excel_bps_403_target_group_id).toBeUndefined()
    wrapper.unmount()
    for (const ineligible of [buildAccount(), buildOpenAISparkShadowAccount()]) {
      ineligible.extra = account.extra
      const hidden = mountModal(ineligible)
      expect(hidden.find('[data-testid="excel-bps-auto-move-on-403"]').exists()).toBe(false)
      hidden.unmount()
    }
  })

  it('restores and saves both 403 options after re-enabling an automatically disabled protocol', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: false, openai_excel_bps_auto_disable_on_403: true, openai_excel_bps_auto_move_on_403: true, openai_excel_bps_403_target_group_id: 0 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-auto-disable-on-403"]').element.checked).toBe(true)
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-auto-move-on-403"]').element.checked).toBe(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toMatchObject({
      openai_excel_bps: true, openai_excel_bps_auto_disable_on_403: true,
      openai_excel_bps_auto_move_on_403: true, openai_excel_bps_403_target_group_id: 0
    })
  })

  it.each([false, true])('limits 403 destinations according to simple mode %s', async simpleMode => {
    authIsSimpleMode.value = simpleMode
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_auto_move_on_403: true, openai_excel_bps_403_target_group_id: 8 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.setProps({ groups: [{ id: 8, name: 'Composite', platform: 'composite' }] as any })
    const selector = wrapper.get('[data-testid="excel-bps-403-target-group"]')
    expect(selector.find('option[value="8"]').exists()).toBe(!simpleMode)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).toHaveBeenCalledTimes(simpleMode ? 0 : 1)
  })

  it('rejects a 403 destination removed while the edit modal is open', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_auto_move_on_403: true, openai_excel_bps_403_target_group_id: 7 }
    updateAccountMock.mockReset().mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.setProps({ groups: [{ id: 7, name: 'Quarantine', platform: 'openai' }] as any })
    await wrapper.setProps({ groups: [] })
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock).not.toHaveBeenCalled()
  })

  it('defaults new BPS settings to Astra, 5.6 Sol and 5.6 Terra', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = {}
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-all-models"]').element.checked).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_excel_bps_models).toEqual(['gpt-6-astra', 'gpt-5.6-sol', 'gpt-5.6-terra'])
  })

  it('preserves legacy all-model settings and lets users select Astra only', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, unrelated: 'preserve' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-all-models"]').element.checked).toBe(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('openai_excel_bps_models')
    await wrapper.get('[data-testid="excel-bps-all-models"]').setValue(false)
    await wrapper.get('[data-testid="excel-bps-astra-only"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra?.openai_excel_bps_models).toEqual(['gpt-6-astra'])
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra?.unrelated).toBe('preserve')
  })

  it('restores the default BPS models when switching to an unconfigured account', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_models: ['gpt-6-sol'] }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await wrapper.setProps({ account: { ...account, id: 2, extra: {} } })
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    expect(wrapper.get('[data-testid="excel-bps-model-selection"]').text())
      .toContain('gpt-6-astra,gpt-5.6-sol,gpt-5.6-terra')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_excel_bps_models)
      .toEqual(['gpt-6-astra', 'gpt-5.6-sol', 'gpt-5.6-terra'])
  })

  it.each([{ models: [] }, { models: ['gpt-6-astra'] }, { models: ['gpt-6-astra', 'gpt-6-sol'] }])('restores and saves explicit BPS selection $models', async ({ models }) => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { openai_excel_bps: true, openai_excel_bps_models: models }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.get<HTMLInputElement>('[data-testid="excel-bps-all-models"]').element.checked).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_excel_bps_models).toEqual(models)
    await wrapper.get('[data-testid="excel-bps-toggle"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra).not.toHaveProperty('openai_excel_bps')
    expect(updateAccountMock.mock.calls[1]?.[1]?.extra).not.toHaveProperty('openai_excel_bps_models')
  })

  it('hides Excel BPS on API Key accounts', () => {
    expect(mountModal(buildAccount()).find('[data-testid="excel-bps-toggle"]').exists()).toBe(false)
  })

  it('loads and removes Copilot SDK mode without dropping unrelated extra', async () => {
    const account = buildAccount()
    account.extra = { openai_copilot_sdk: true, unrelated_setting: 'keep' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.get<HTMLInputElement>('[data-testid="copilot-sdk-toggle"]').element.checked).toBe(true)
    await wrapper.get('[data-testid="copilot-sdk-toggle"]').setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_copilot_sdk).toBeUndefined()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.unrelated_setting).toBe('keep')
    wrapper.unmount()
  })

  it('uses the saved connection until the administrator changes the upstream', async () => {
    const account = buildAccount()
    account.notes = 'local notes'
    const wrapper = mountModal(account)
    const sync = wrapper.getComponent({ name: 'UpstreamGroupSyncButton' }).get('button')
    previewUpstreamGroup.mockResolvedValue({ name: 'Updated group' })
    await sync.trigger('click')
    await flushPromises()
    expect(previewUpstreamGroup).toHaveBeenLastCalledWith({ account_id: account.id }, expect.anything())
    expect(wrapper.get<HTMLInputElement>('[data-tour="edit-account-form-name"]').element.value).toBe('Updated group')
    expect(wrapper.get<HTMLTextAreaElement>('textarea').element.value).toBe('local notes')

    await wrapper.get('input[placeholder="https://api.openai.com"]').setValue('https://new-relay.example')
    expect(sync.element.disabled).toBe(true)
    await wrapper.get('input[type="password"]').setValue('replacement-key')
    await sync.trigger('click')
    expect(previewUpstreamGroup).toHaveBeenLastCalledWith({
      platform: 'openai', base_url: 'https://new-relay.example', api_key: 'replacement-key', proxy_id: null
    }, expect.anything())
    wrapper.unmount()
  })

  it('round-trips group sync, omits unchanged labels and clears sync when probing is disabled', async () => {
    const account = buildAccount()
    account.extra = { upstream_billing_probe_enabled: true, upstream_billing_group_sync_enabled: true }
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    expect(wrapper.get('[data-testid="upstream-billing-group-sync"]').attributes('aria-checked')).toBe('true')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent'); await flushPromises()
    const saved = updateAccountMock.mock.lastCall?.[1]
    expect(saved).toMatchObject({ upstream_billing_probe_enabled: true, upstream_billing_group_sync_enabled: true })
    expect(saved).not.toHaveProperty('name')
    expect(saved).not.toHaveProperty('notes')
    await wrapper.setProps({ show: false }); await wrapper.setProps({ show: true, account: { ...account } })
    expect(wrapper.get('[data-testid="upstream-billing-group-sync"]').attributes('aria-checked')).toBe('true')
    await wrapper.get('[data-testid="upstream-billing-auto-probe"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1]).toMatchObject({ upstream_billing_probe_enabled: false, upstream_billing_group_sync_enabled: false })
    wrapper.unmount()
  })

  it('keeps Grok OAuth fixed headers and unknown credentials while rejecting identity templates', async () => {
    const account = buildGrokOAuthAccount()
    account.credentials.header_override_enabled = true
    account.credentials.header_overrides = { 'x-custom': 'literal' }
    account.credentials.vendor_extension = { keep: true }
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    expect(wrapper.find('[data-testid="header-override-variables"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="header-override-variables-unavailable"]').exists()).toBe(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock.mock.lastCall?.[1]?.credentials).toMatchObject({
      header_overrides: { 'x-custom': 'literal' }, vendor_extension: { keep: true }
    })
    updateAccountMock.mockClear()
    await wrapper.get('[data-testid="header-override-value"]').setValue('{{user_id}}')
    expect(wrapper.get('[data-testid="header-override-row-error"]').text()).toContain('variableNotAllowed')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent'); await flushPromises()
    expect(updateAccountMock).not.toHaveBeenCalled()
    expect((wrapper.get('[data-testid="header-override-value"]').element as HTMLInputElement).value).toBe('{{user_id}}')
    wrapper.unmount()
  })

  it.each(['apikey', 'oauth'])('can opt a passthrough %s account into model filtering without changing groups', async (type) => {
    const account = buildAccount()
    account.type = type
    account.extra = { openai_passthrough: true }
    account.group_ids = [17]
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)

    expect(wrapper.findComponent(ModelWhitelistSelectorStub).exists()).toBe(false)
    await wrapper.get('[data-testid="edit-openai-passthrough-model-filter"]').setValue(true)
    await wrapper.get('[data-testid="rewrite-to-snapshot"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload.extra.openai_passthrough).toBe(true)
    expect(payload.extra.openai_passthrough_model_filter).toBe(true)
    expect(payload.credentials.model_mapping).toEqual({ 'gpt-5.2-2025-12-11': 'gpt-5.2-2025-12-11' })
    expect(payload.group_ids).toEqual([17])
    wrapper.unmount()
  })

  it('loads the saved model filter and removes it when passthrough is disabled', async () => {
    const account = buildAccount()
    account.extra = { openai_passthrough: true, openai_passthrough_model_filter: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)

    expect(wrapper.get<HTMLInputElement>('[data-testid="edit-openai-passthrough-model-filter"]').element.checked).toBe(true)
    expect(wrapper.findComponent(ModelWhitelistSelectorStub).exists()).toBe(true)
    await wrapper.get('[data-testid="edit-openai-passthrough-toggle"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra.openai_passthrough_model_filter).toBe(false)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials.model_mapping).toEqual(account.credentials.model_mapping)
    wrapper.unmount()
  })

  it('passes existing non-identity mappings to the whitelist selector and preserves them on save', async () => {
    const account = buildAccount()
    account.credentials.model_mapping = { 'gpt-5.2': 'gpt-5.2', 'gpt-latest': 'deepseek-chat' }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    expect(wrapper.getComponent(ModelWhitelistSelectorStub).props('modelMappings')).toEqual([
      { from: 'gpt-latest', to: 'deepseek-chat' }
    ])
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.model_mapping).toEqual(account.credentials.model_mapping)
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true, account: { ...account } })
    expect(wrapper.getComponent(ModelWhitelistSelectorStub).props('modelMappings')).toEqual([
      { from: 'gpt-latest', to: 'deepseek-chat' }
    ])
  })

  it('sets expiry presets from now instead of extending the saved expiry', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2028-02-29T12:34:00'))
    const account = buildAccount()
    account.expires_at = new Date('2030-06-15T09:00:00').getTime() / 1000
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const input = wrapper.get<HTMLInputElement>('input[type="datetime-local"]')

    for (const [label, expected] of [
      ['payment.oneMonth', '2028-03-29T12:34'],
      ['payment.oneYear', '2029-02-28T12:34'],
    ]) {
      const button = wrapper.findAll('button').find((candidate) => candidate.text() === label)!
      expect(button.attributes('type')).toBe('button')
      await button.trigger('click')
      expect(input.element.value).toBe(expected)
      expect(updateAccountMock).not.toHaveBeenCalled()
    }

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.expires_at).toBe(new Date('2029-02-28T12:34:00').getTime() / 1000)
    wrapper.unmount()
  })

  it('can clear a selected expiry preset before saving the account', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const button = wrapper.findAll('button').find((candidate) => candidate.text() === 'payment.oneYear')!
    await button.trigger('click')
    const input = wrapper.get<HTMLInputElement>('input[type="datetime-local"]')
    expect(input.element.value).not.toBe('')
    await input.setValue('')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.expires_at).toBe(0)
    wrapper.unmount()
  })

  it('allows removing assigned inactive groups and undoing the selection before saving', async () => {
    authIsSimpleMode.value = false
    const account = buildAccount()
    const activeGroup = {
      id: 1,
      name: 'Active group',
      platform: 'openai',
      status: 'active',
      subscription_type: 'standard',
      rate_multiplier: 1
    }
    const inactiveGroup = { ...activeGroup, id: 2, name: 'Paused group', status: 'inactive' }
    account.group_ids = [1, 2]
    account.groups = [
      { ...activeGroup, name: 'Outdated name' },
      inactiveGroup,
      inactiveGroup,
      { ...inactiveGroup, id: 3, name: 'Unassigned paused group' }
    ]
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account, true)
    await wrapper.setProps({ groups: [activeGroup] as any })
    const selector = wrapper.get('[data-tour="account-form-groups"]')
    expect(selector.findAll('input[type="checkbox"]').map(input => input.attributes('value')))
      .toEqual(['1', '2'])
    expect(selector.text()).toContain('Active group')
    expect(selector.text()).not.toContain('Outdated name')
    const pausedCheckbox = selector.get<HTMLInputElement>('input[value="2"]')
    expect(pausedCheckbox.element.checked).toBe(true)

    await pausedCheckbox.setValue(false)
    expect(selector.get<HTMLInputElement>('input[value="2"]').element.checked).toBe(false)
    await pausedCheckbox.setValue(true)
    expect(pausedCheckbox.element.checked).toBe(true)
    await pausedCheckbox.setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.group_ids).toEqual([1])
    expect(account.group_ids).toEqual([1, 2])
  })

  it('reopening the same account rehydrates the OpenAI whitelist from props', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.2')

    await wrapper.get('[data-testid="rewrite-to-snapshot"]').trigger('click')
    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.2-2025-12-11')

    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })

    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.2')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.model_mapping).toEqual({
      'gpt-5.2': 'gpt-5.2'
    })
  })

  it.each([false, true])('preserves Mistral settings and redacted key when rotating=%s', async (rotate) => {
    const account = buildAccount()
    account.platform = 'mistral'
    account.credentials = {
      account_mode: 'payg',
      api_protocol: 'adaptive',
      base_url: 'https://relay.example.com/v1',
      api_base_urls: { chat_completions: 'https://relay.example.com/v1' },
      model_mapping: { 'public-mistral': 'mistral-small-latest', 'codestral-latest': 'codestral-latest' },
    }
    account.credentials_status = { has_api_key: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const keyInput = wrapper.get('form#edit-account-form input[type="password"]')
    expect((keyInput.element as HTMLInputElement).value).toBe('')
    if (rotate) await keyInput.setValue('fixture-rotated-mistral-key')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const credentials = updateAccountMock.mock.calls[0]?.[1]?.credentials
    expect(credentials).toMatchObject(account.credentials)
    expect(credentials.api_base_urls).toEqual({ chat_completions: 'https://relay.example.com/v1' })
    if (rotate) expect(credentials.api_key).toBe('fixture-rotated-mistral-key')
    else expect(credentials).not.toHaveProperty('api_key')
  })

  it('preserves OpenCode Zen account type and endpoints on submit', async () => {
    const account = buildAccount()
    account.platform = 'opencode_go'
    account.credentials = {
      api_key: 'sk-opencode',
      account_mode: 'zen',
      api_protocol: 'adaptive',
      base_url: 'https://opencode.ai/zen/v1',
      api_base_urls: {
        chat_completions: 'https://opencode.ai/zen/v1',
        anthropic: 'https://opencode.ai/zen',
        responses: 'https://opencode.ai/zen/v1'
      },
      protocol_rules: [
        { pattern: 'grok-*', protocol: 'responses' },
        { pattern: 'gpt-*', protocol: 'responses' },
        { pattern: 'muse-spark-*', protocol: 'responses' },
        { pattern: 'claude-*', protocol: 'anthropic' },
        { pattern: 'qwen*', protocol: 'anthropic' }
      ]
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      account_mode: 'zen',
      api_protocol: 'adaptive',
      base_url: 'https://opencode.ai/zen/v1',
      api_base_urls: {
        chat_completions: 'https://opencode.ai/zen/v1',
        anthropic: 'https://opencode.ai/zen',
        responses: 'https://opencode.ai/zen/v1'
      },
      protocol_rules: [
        { pattern: 'grok-*', protocol: 'responses' },
        { pattern: 'gpt-*', protocol: 'responses' },
        { pattern: 'muse-spark-*', protocol: 'responses' },
        { pattern: 'claude-*', protocol: 'anthropic' },
        { pattern: 'qwen*', protocol: 'anthropic' }
      ]
    })
  })

  it('edits the Ollama Cloud monthly credit in credits mode', async () => {
    const account = buildAccount()
    account.platform = 'ollama_cloud'
    account.credentials = {
      api_key: 'sk-ollama',
      account_mode: 'ollama_credits',
      api_protocol: 'chat_completions',
      base_url: 'https://ollama.com/v1',
      monthly_credit_usd: 60
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    const input = wrapper.get('[data-testid="edit-ollama-monthly-credit-usd"]')
    expect((input.element as HTMLInputElement).value).toBe('60')
    await input.setValue('300')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      account_mode: 'ollama_credits',
      monthly_credit_usd: 300
    })
  })

  it('drops the Ollama Cloud monthly credit in legacy mode', async () => {
    const account = buildAccount()
    account.platform = 'ollama_cloud'
    account.credentials = {
      api_key: 'sk-ollama',
      account_mode: 'ollama_legacy',
      api_protocol: 'chat_completions',
      base_url: 'https://ollama.com/v1',
      monthly_credit_usd: 60
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    expect(wrapper.find('[data-testid="edit-ollama-monthly-credit-usd"]').exists()).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const credentials = updateAccountMock.mock.calls[0]?.[1]?.credentials
    expect(credentials).toMatchObject({ account_mode: 'ollama_legacy' })
    expect('monthly_credit_usd' in credentials).toBe(false)
  })

  it('treats a legacy OpenCode account without account_mode as GO', async () => {
    const account = buildAccount()
    account.platform = 'opencode_go'
    account.credentials = {
      api_key: 'sk-opencode',
      api_protocol: 'adaptive',
      base_url: 'https://opencode.ai/zen/go/v1',
      api_base_urls: {
        chat_completions: 'https://opencode.ai/zen/go/v1',
        anthropic: 'https://opencode.ai/zen/go',
        responses: 'https://opencode.ai/zen/go/v1'
      }
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      account_mode: 'go',
      api_protocol: 'adaptive',
      base_url: 'https://opencode.ai/zen/go/v1'
    })
  })

  describe('providers using the generic form', () => {
    beforeEach(() => {
      setPlatformCatalog({
        platforms: [
          ...BUILTIN_PLATFORM_CATALOG.platforms,
          {
            id: 'acme_router',
            display_name: 'Acme Router',
            gateway: 'openai',
            cn_provider: false,
            multi_protocol: {
              default_mode: 'standard',
              routing: 'by_model',
              modes: [
                {
                  mode: 'standard',
                  base_urls: {
                    chat_completions: 'https://api.acme-router.example/provider/v1',
                    anthropic: 'https://api.acme-router.example/provider'
                  },
                  protocol_rules: [{ pattern: 'claude-*', protocol: 'anthropic' }]
                },
                {
                  mode: 'team',
                  base_urls: {
                    chat_completions: 'https://team.acme-router.example/provider/v1',
                    anthropic: 'https://team.acme-router.example/provider'
                  },
                  protocol_rules: [{ pattern: 'sonnet-*', protocol: 'anthropic' }]
                }
              ]
            }
          }
        ],
        composite_precedence: [...BUILTIN_PLATFORM_CATALOG.composite_precedence, 'acme_router']
      })
      checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    })

    afterEach(() => {
      resetPlatformCatalog()
    })

    function commandCodeAccount() {
      const account = buildAccount()
      account.platform = 'acme_router'
      account.credentials = {
        api_key: 'sk-cc',
        account_mode: 'standard',
        api_protocol: 'adaptive',
        base_url: 'https://relay.example.com/v1',
        api_base_urls: {
          chat_completions: 'https://relay.example.com/v1',
          anthropic: 'https://relay.example.com'
        },
        protocol_rules: [{ pattern: 'custom-*', protocol: 'anthropic' }]
      }
      updateAccountMock.mockReset().mockResolvedValue(account)
      return account
    }

    it('preserves stored endpoints and rules on submit', async () => {
      const wrapper = mountModal(commandCodeAccount())
      await wrapper.get('form#edit-account-form').trigger('submit.prevent')

      expect(updateAccountMock).toHaveBeenCalledTimes(1)
      expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
        account_mode: 'standard',
        api_protocol: 'adaptive',
        base_url: 'https://relay.example.com/v1',
        api_base_urls: {
          chat_completions: 'https://relay.example.com/v1',
          anthropic: 'https://relay.example.com'
        },
        protocol_rules: [{ pattern: 'custom-*', protocol: 'anthropic' }]
      })
      expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.api_base_urls).not.toHaveProperty('responses')
    })

    it('offers the provider modes and keeps customised endpoints when switching mode', async () => {
      const wrapper = mountModal(commandCodeAccount())
      const modeButtons = wrapper.get('[data-testid="edit-generic-account-mode"]').findAll('button')
      expect(modeButtons.map(button => button.text())).toEqual(['standard', 'team'])
      await modeButtons[1].trigger('click')
      await wrapper.get('form#edit-account-form').trigger('submit.prevent')

      expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
        account_mode: 'team',
        // 自定义端点与规则不是上一模式的默认值，切换模式时保留。
        api_base_urls: {
          chat_completions: 'https://relay.example.com/v1',
          anthropic: 'https://relay.example.com'
        },
        protocol_rules: [{ pattern: 'custom-*', protocol: 'anthropic' }]
      })
    })
  })

  it('preserves adaptive Kimi Responses endpoint on submit', async () => {
    const account = buildAccount()
    account.platform = 'kimi'
    account.credentials = {
      api_key: 'sk-kimi',
      account_mode: 'payg',
      api_protocol: 'adaptive',
      base_url: 'https://api.moonshot.cn/v1',
      api_base_urls: {
        chat_completions: 'https://api.moonshot.cn/v1',
        anthropic: 'https://api.moonshot.cn/anthropic',
        responses: 'https://api.moonshot.cn/v1'
      }
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      account_mode: 'payg',
      api_protocol: 'adaptive',
      base_url: 'https://api.moonshot.cn/v1',
      api_base_urls: {
        chat_completions: 'https://api.moonshot.cn/v1',
        anthropic: 'https://api.moonshot.cn/anthropic',
        responses: 'https://api.moonshot.cn/v1'
      }
    })
  })

  it('preserves adaptive GLM endpoints on submit', async () => {
    const account = buildAccount()
    account.platform = 'zhipu'
    account.credentials = {
      api_key: 'sk-glm',
      account_mode: 'coding',
      api_protocol: 'adaptive',
      base_url: 'https://open.bigmodel.cn/api/coding/paas/v4',
      api_base_urls: {
        chat_completions: 'https://open.bigmodel.cn/api/coding/paas/v4',
        anthropic: 'https://open.bigmodel.cn/api/anthropic'
      }
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      account_mode: 'coding',
      api_protocol: 'adaptive',
      base_url: 'https://open.bigmodel.cn/api/coding/paas/v4',
      api_base_urls: {
        chat_completions: 'https://open.bigmodel.cn/api/coding/paas/v4',
        anthropic: 'https://open.bigmodel.cn/api/anthropic'
      }
    })
  })

  it.each([
    ['explicit Chat Completions', 'chat_completions'],
    ['legacy missing protocol', undefined]
  ])('preserves a custom CN relay for %s accounts', async (_name, storedProtocol) => {
    const account = buildAccount()
    account.platform = 'zhipu'
    account.credentials = {
      api_key: 'sk-glm',
      account_mode: 'payg',
      base_url: 'https://relay.example.com/v1'
    }
    if (storedProtocol) {
      account.credentials.api_protocol = storedProtocol
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const submittedCredentials = updateAccountMock.mock.calls[0]?.[1]?.credentials
    expect(submittedCredentials).toMatchObject({
      account_mode: 'payg',
      api_protocol: 'chat_completions',
      base_url: 'https://relay.example.com/v1'
    })
    expect(submittedCredentials).not.toHaveProperty('api_base_urls')
  })

  it.each([
    { switchMode: false, custom: true },
    { switchMode: false, custom: false },
    { switchMode: true, custom: true },
    { switchMode: true, custom: false }
  ])('keeps a custom CN endpoint while updating defaults (mode=$switchMode, custom=$custom)', async ({ switchMode, custom }) => {
    const account = buildAccount()
    account.platform = 'zhipu'
    const baseUrl = custom ? 'https://relay.example.com/v1' : 'https://open.bigmodel.cn/api/paas/v4'
    account.credentials = { api_key: 'sk-glm', account_mode: 'payg', api_protocol: 'chat_completions', base_url: baseUrl }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    await flushPromises()
    const label = switchMode ? 'admin.accounts.cnProviders.accountMode.coding' : 'admin.accounts.cnProviders.apiProtocol.anthropic'
    const button = wrapper.findAll('button').find((item) => item.text() === label)
    expect(button).toBeDefined()
    await button!.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      account_mode: switchMode ? 'coding' : 'payg',
      api_protocol: switchMode ? 'chat_completions' : 'anthropic',
      base_url: custom ? baseUrl : switchMode ? 'https://open.bigmodel.cn/api/coding/paas/v4' : 'https://open.bigmodel.cn/api/anthropic'
    })
    wrapper.unmount()
  })

  it('uses the legacy base_url when adaptive endpoints are missing', async () => {
    const account = buildAccount()
    account.platform = 'zhipu'
    account.credentials = {
      api_key: 'sk-glm',
      account_mode: 'payg',
      api_protocol: 'adaptive',
      base_url: 'https://relay.example.com/v1',
      api_base_urls: {
        chat_completions: '   '
      }
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      api_protocol: 'adaptive',
      base_url: 'https://relay.example.com/v1',
      api_base_urls: {
        chat_completions: 'https://relay.example.com/v1',
        anthropic: 'https://open.bigmodel.cn/api/anthropic'
      }
    })
  })

  it('carries a fixed Chat relay into Adaptive when the user switches protocols', async () => {
    const account = buildAccount()
    account.platform = 'zhipu'
    account.credentials = {
      api_key: 'sk-glm',
      account_mode: 'payg',
      api_protocol: 'chat_completions',
      base_url: 'https://relay.example.com/v1'
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    const adaptiveButton = wrapper
      .findAll('button')
      .find(button => button.text().includes('admin.accounts.cnProviders.apiProtocol.adaptive'))
    expect(adaptiveButton).toBeDefined()
    await adaptiveButton!.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      api_protocol: 'adaptive',
      base_url: 'https://relay.example.com/v1',
      api_base_urls: {
        chat_completions: 'https://relay.example.com/v1'
      }
    })
  })

  it.each([
    {
      name: 'Anthropic',
      platform: 'zhipu',
      protocol: 'anthropic',
      baseUrl: 'https://relay.example.com/anthropic',
      expectedBaseUrl: 'https://open.bigmodel.cn/api/paas/v4',
      expectedProtocolUrls: {
        chat_completions: 'https://open.bigmodel.cn/api/paas/v4',
        anthropic: 'https://relay.example.com/anthropic'
      }
    },
    {
      name: 'Responses',
      platform: 'deepseek',
      protocol: 'responses',
      baseUrl: 'https://relay.example.com/responses',
      expectedBaseUrl: 'https://api.deepseek.com',
      expectedProtocolUrls: {
        chat_completions: 'https://api.deepseek.com',
        anthropic: 'https://api.deepseek.com/anthropic',
        responses: 'https://relay.example.com/responses'
      }
    }
  ])('keeps a fixed $name relay in its protocol slot when switching to Adaptive', async (testCase) => {
    const account = buildAccount()
    account.platform = testCase.platform
    account.credentials = {
      api_key: 'sk-cn',
      account_mode: 'payg',
      api_protocol: testCase.protocol,
      base_url: testCase.baseUrl
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    const adaptiveButton = wrapper
      .findAll('button')
      .find(button => button.text().includes('admin.accounts.cnProviders.apiProtocol.adaptive'))
    expect(adaptiveButton).toBeDefined()
    await adaptiveButton!.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      api_protocol: 'adaptive',
      base_url: testCase.expectedBaseUrl,
      api_base_urls: testCase.expectedProtocolUrls
    })
  })

  it('preserves model mappings when editing the whitelist', async () => {
    const account = buildAccount()
    account.credentials.model_mapping = {
      'gpt-5.2': 'gpt-5.2',
      'gpt-latest': 'gpt-5.2'
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('gpt-5.2')

    await wrapper.get('[data-testid="rewrite-to-snapshot"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.model_mapping).toEqual({
      'gpt-5.2-2025-12-11': 'gpt-5.2-2025-12-11',
      'gpt-latest': 'gpt-5.2'
    })
  })

  it('submits OpenAI compact mode and compact-only model mapping', async () => {
    const account = buildAccount()
    account.extra = {
      openai_compact_mode: 'force_on'
    }
    account.credentials = {
      ...account.credentials,
      compact_model_mapping: {
        'gpt-5.4': 'gpt-5.4-openai-compact'
      }
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_compact_mode).toBe('force_on')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.compact_model_mapping).toEqual({
      'gpt-5.4': 'gpt-5.4-openai-compact'
    })
  })

  it('loads and submits the per-account OpenAI long-context billing toggle', async () => {
    const account = buildAccount()
    account.extra = {
      openai_long_context_billing_enabled: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="openai-long-context-billing-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('true')

    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_long_context_billing_enabled).toBe(false)
  })

  it('loads and clears the OAuth-only Codex namespace flatten toggle', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = {
      openai_responses_flatten_namespaces: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="edit-openai-flatten-namespaces-toggle"]')

    // 关闭后应从 extra 中删除该键，而不是写入 false
    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty(
      'openai_responses_flatten_namespaces'
    )
  })

  it('submits the Codex namespace flatten toggle when switched on', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="edit-openai-flatten-namespaces-toggle"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_responses_flatten_namespaces).toBe(
      true
    )
  })

  it('loads the Codex request compression toggle and writes false when it is cleared', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    account.extra = { codex_request_compression: true }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="edit-codex-request-compression-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('true')

    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.codex_request_compression).toBe(false)
  })

  it('submits the Codex request compression toggle when switched on', async () => {
    const account = buildAccount()
    account.type = 'oauth'
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="edit-codex-request-compression-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')

    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.codex_request_compression).toBe(true)
  })

  it('omits the Codex request compression toggle for OpenAI API key accounts', async () => {
    const account = buildAccount()
    account.type = 'apikey'
    const wrapper = mountModal(account)

    expect(wrapper.find('[data-testid="edit-codex-request-compression-toggle"]').exists()).toBe(false)
  })

  it('writes the upstream request id header into extra only when it changes', async () => {
    const account = buildAccount()
    account.extra = { openai_compact_mode: 'force_on' }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const untouched = mountModal(account)
    await untouched.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.upstream_request_id_header).toBeUndefined()

    updateAccountMock.mockClear()
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue(' X-Oneapi-Request-Id ')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toMatchObject({
      openai_compact_mode: 'force_on',
      upstream_request_id_header: 'X-Oneapi-Request-Id'
    })
  })

  it('removes the upstream request id header from extra when cleared', async () => {
    const account = buildAccount()
    account.extra = { upstream_request_id_header: 'X-Request-ID' }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    expect((wrapper.get('[data-testid="upstream-request-id-header"]').element as HTMLInputElement).value).toBe('X-Request-ID')
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toBeDefined()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('upstream_request_id_header')
  })

  it('writes images_url_to_b64_json into extra when toggled on', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="openai-images-url-to-b64-json-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.images_url_to_b64_json).toBe(true)
  })

  it('removes images_url_to_b64_json from extra when toggled off', async () => {
    const account = buildAccount()
    account.extra = { images_url_to_b64_json: true }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="openai-images-url-to-b64-json-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('true')
    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toBeDefined()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('images_url_to_b64_json')
  })

  it('writes restricted image size tiers into extra', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="openai-image-size-tier-1K"]').setValue(false)
    await wrapper.get('[data-testid="openai-image-size-tier-2K"]').setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_image_size_tiers).toEqual(['4K'])
  })

  it('removes image size tiers from extra when every tier is selected again', async () => {
    const account = buildAccount()
    account.extra = { openai_image_size_tiers: ['1K', '2K'] }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const tier4K = wrapper.get('[data-testid="openai-image-size-tier-4K"]')
    expect((tier4K.element as HTMLInputElement).checked).toBe(false)
    await tier4K.setValue(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toBeDefined()
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('openai_image_size_tiers')
  })

  it('hides the Codex namespace flatten toggle for non-OAuth OpenAI accounts', async () => {
    const account = buildAccount()
    const wrapper = mountModal(account)

    expect(wrapper.find('[data-testid="edit-openai-flatten-namespaces-toggle"]').exists()).toBe(
      false
    )
  })

  it('defaults legacy OpenAI accounts to long-context billing disabled', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="openai-long-context-billing-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_long_context_billing_enabled).toBe(false)
  })

  it('does not render or submit the long-context billing toggle for Spark shadow accounts', async () => {
    const account = buildOpenAISparkShadowAccount()
    account.extra = {
      openai_long_context_billing_enabled: false
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)

    expect(wrapper.find('[data-testid="openai-long-context-billing-toggle"]').exists()).toBe(false)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty(
      'openai_long_context_billing_enabled'
    )
  })

  it('preserves an explicit OpenAI long-context billing opt-out', async () => {
    const account = buildAccount()
    account.extra = {
      openai_long_context_billing_enabled: false
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="openai-long-context-billing-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_long_context_billing_enabled).toBe(false)
  })

  it('fails closed for malformed OpenAI long-context billing values', async () => {
    const account = buildAccount()
    account.extra = {
      openai_long_context_billing_enabled: 'false'
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    expect(wrapper.get('[data-testid="openai-long-context-billing-toggle"]').attributes('aria-checked')).toBe('false')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_long_context_billing_enabled).toBe(false)
  })

  it('loads and submits Grok OAuth model mapping edits', async () => {
    const account = buildGrokOAuthAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    expect(wrapper.text()).toContain('Imagine Image')
    expect(wrapper.text()).toContain('Imagine Video')

    const inputWithValue = (value: string) => {
      const input = wrapper
        .findAll('input')
        .find((input) => (input.element as HTMLInputElement).value === value)
      expect(input).toBeTruthy()
      return input!
    }

    await inputWithValue('grok-latest').setValue('grok')
    await inputWithValue('grok-4.3').setValue('grok-build-0.1')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.model_mapping).toEqual({
      grok: 'grok-build-0.1'
    })
  })

  it('uses the official xAI base URL when a Grok API-key account omits base_url', async () => {
    const account = buildGrokAPIKeyAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    expect((wrapper.get('input[placeholder="https://api.x.ai/v1"]').element as HTMLInputElement).value)
      .toBe('https://api.x.ai/v1')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.base_url).toBe('https://api.x.ai/v1')
  })

  it('only submits model mapping credentials when saving an OpenAI spark shadow account', async () => {
    authIsSimpleMode.value = false
    const account = buildOpenAISparkShadowAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('[data-testid="set-shadow-group"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload?.group_ids).toEqual([7])
    expect(payload?.credentials).toEqual({
      model_mapping: {
        'gpt-5.3-codex-spark': 'gpt-5.3-codex-spark'
      },
      compact_model_mapping: {
        'gpt-5.3-codex-spark': 'gpt-5.3-codex-spark-compact'
      }
    })
  })

  it('submits OpenAI APIKey Responses support override mode', async () => {
    const account = buildAccount()
    account.extra = {
      openai_responses_mode: 'force_chat_completions',
      openai_responses_supported: false
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('[data-testid="openai-responses-mode-select"]').setValue('force_responses')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_responses_mode).toBe('force_responses')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_responses_supported).toBe(false)
  })

  it('submits the account upstream billing auto-probe setting', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="upstream-billing-auto-probe"]')
    expect(toggle.attributes('aria-checked')).toBe('false')

    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.upstream_billing_probe_enabled).toBe(true)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty(
      'upstream_billing_probe_enabled'
    )
  })

  it('exposes the upstream billing auto-probe toggle for non-OpenAI API-key accounts', async () => {
    // 探测已放宽到全部 API-key 平台：grok 账号同样能开启并保存。
    const account = buildAccount()
    account.platform = 'grok'
    account.name = 'grok-relay'
    account.credentials = { api_key: 'sk-grok', base_url: 'https://relay.example/v1' }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="upstream-billing-auto-probe"]')
    expect(toggle.attributes('aria-checked')).toBe('false')

    await toggle.trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.upstream_billing_probe_enabled).toBe(true)
  })

  it('opts into group sync independently and clears it when probing stops', async () => {
    const account = buildAccount()
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    const group = wrapper.get('[data-testid="upstream-billing-group-sync"]')
    const probe = wrapper.get('[data-testid="upstream-billing-auto-probe"]')
    const rate = wrapper.get('[data-testid="upstream-billing-rate-sync"]')
    expect(group.attributes('aria-checked')).toBe('false')
    await group.trigger('click')
    expect(probe.attributes('aria-checked')).toBe('true')
    expect(rate.attributes('aria-checked')).toBe('false')
    await wrapper.get('form').trigger('submit.prevent')
    expect(updateAccountMock.mock.lastCall?.[1]).toMatchObject({
      upstream_billing_group_sync_enabled: true, upstream_billing_rate_sync_enabled: false
    })
    await probe.trigger('click')
    expect(group.attributes('aria-checked')).toBe('false')
    wrapper.unmount()
  })

  it('enabling rate sync also enables probing and stops submitting a manual rate', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const syncToggle = wrapper.get('[data-testid="upstream-billing-rate-sync"]')
    const probeToggle = wrapper.get('[data-testid="upstream-billing-auto-probe"]')
    const rateInput = wrapper.get<HTMLInputElement>('[data-testid="account-rate-multiplier"]')
    expect(syncToggle.attributes('aria-checked')).toBe('false')
    expect(probeToggle.attributes('aria-checked')).toBe('false')
    expect(rateInput.element.disabled).toBe(false)
    expect(wrapper.text()).toContain('admin.accounts.billingRateMultiplierHint')
    expect(wrapper.text()).not.toContain('admin.accounts.upstreamBilling.syncRateManagedHint')

    await syncToggle.trigger('click')
    expect(syncToggle.attributes('aria-checked')).toBe('true')
    expect(probeToggle.attributes('aria-checked')).toBe('true')
    expect(rateInput.element.disabled).toBe(true)
    expect(wrapper.text()).toContain('admin.accounts.upstreamBilling.syncRateManagedHint')
    expect(wrapper.text()).not.toContain('admin.accounts.billingRateMultiplierHint')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload?.upstream_billing_probe_enabled).toBe(true)
    expect(payload?.upstream_billing_rate_sync_enabled).toBe(true)
    expect(payload).not.toHaveProperty('rate_multiplier')
  })

  it('disabling probing also disables rate sync and restores manual rate editing', async () => {
    const account = buildAccount()
    account.extra = {
      upstream_billing_probe_enabled: true,
      upstream_billing_rate_sync_enabled: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const syncToggle = wrapper.get('[data-testid="upstream-billing-rate-sync"]')
    const probeToggle = wrapper.get('[data-testid="upstream-billing-auto-probe"]')
    const rateInput = wrapper.get<HTMLInputElement>('[data-testid="account-rate-multiplier"]')
    expect(syncToggle.attributes('aria-checked')).toBe('true')
    expect(rateInput.element.disabled).toBe(true)

    await probeToggle.trigger('click')
    expect(probeToggle.attributes('aria-checked')).toBe('false')
    expect(syncToggle.attributes('aria-checked')).toBe('false')
    expect(rateInput.element.disabled).toBe(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload?.upstream_billing_probe_enabled).toBe(false)
    expect(payload?.upstream_billing_rate_sync_enabled).toBe(false)
    expect(payload?.rate_multiplier).toBe(1)
  })

  it('disabling only rate sync keeps automatic probing enabled', async () => {
    const account = buildAccount()
    account.extra = {
      upstream_billing_probe_enabled: true,
      upstream_billing_rate_sync_enabled: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="upstream-billing-rate-sync"]').trigger('click')
    expect(wrapper.get('[data-testid="upstream-billing-auto-probe"]').attributes('aria-checked')).toBe(
      'true'
    )
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload?.upstream_billing_probe_enabled).toBe(true)
    expect(payload?.upstream_billing_rate_sync_enabled).toBe(false)
    expect(payload?.rate_multiplier).toBe(1)
  })

  it('clears OpenAI APIKey Responses override when set back to auto', async () => {
    const account = buildAccount()
    account.extra = {
      openai_responses_mode: 'force_chat_completions',
      openai_responses_supported: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('[data-testid="openai-responses-mode-select"]').setValue('auto')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('openai_responses_mode')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_responses_supported).toBe(true)
  })

  it('submits OpenAI APIKey endpoint capabilities from credentials', async () => {
    const account = buildAccount()
    account.credentials.openai_capabilities = ['chat_completions']
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    expect(wrapper.findAll('input[type="checkbox"]').some((input) => (input.element as HTMLInputElement).checked)).toBe(true)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.openai_capabilities).toEqual([
      'chat_completions'
    ])
  })

	it('submits OpenAI quota auto-pause thresholds in extra', async () => {
	  const account = buildAccount()
	  account.extra = {
		auto_pause_5h_threshold: 0.9,
		auto_pause_7d_threshold: 0.8
	  }
	  updateAccountMock.mockReset()
	  checkMixedChannelRiskMock.mockReset()
	  checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
	  updateAccountMock.mockResolvedValue(account)

	  const wrapper = mountModal(account)

	  await wrapper.get('[data-testid="auto-pause-5h-threshold"]').setValue('95')
	  await wrapper.get('[data-testid="auto-pause-7d-threshold"]').setValue('96')
	  await wrapper.get('form#edit-account-form').trigger('submit.prevent')

	  expect(updateAccountMock).toHaveBeenCalledTimes(1)
	  expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.auto_pause_5h_threshold).toBe(0.95)
	  expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.auto_pause_7d_threshold).toBe(0.96)
	})

	it('submits OpenAI quota auto-pause disable flag in extra', async () => {
	  // Toggling the per-account disable flag must persist as auto_pause_5h_disabled
	  // so an admin can exempt one account from auto-pause even when a global default
	  // threshold is configured (otherwise leaving the threshold blank would silently
	  // fall back to the global default).
	  const account = buildAccount()
	  updateAccountMock.mockReset()
	  checkMixedChannelRiskMock.mockReset()
	  checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
	  updateAccountMock.mockResolvedValue(account)

	  const wrapper = mountModal(account)

	  await wrapper.get('[data-testid="auto-pause-5h-disabled"]').trigger('click')
	  await wrapper.get('form#edit-account-form').trigger('submit.prevent')

	  expect(updateAccountMock).toHaveBeenCalledTimes(1)
	  expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.auto_pause_5h_disabled).toBe(true)
	  expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.auto_pause_7d_disabled).toBeUndefined()
	})

  it('preserves Seedance when exactly two endpoint capabilities are selected', async () => {
    const account = buildAccount()
    account.credentials.openai_capabilities = ['chat_completions', 'seedance']
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    expect(wrapper.get<HTMLInputElement>('[data-testid="openai-endpoint-capability-seedance"]').element.checked).toBe(true)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.openai_capabilities).toEqual(['chat_completions', 'seedance'])
  })

  it('keeps at least one OpenAI APIKey endpoint capability selected', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    const chatCheckbox = wrapper.get<HTMLInputElement>(
      '[data-testid="openai-endpoint-capability-chat_completions"]'
    )
    const embeddingsCheckbox = wrapper.get<HTMLInputElement>(
      '[data-testid="openai-endpoint-capability-embeddings"]'
    )

    expect(chatCheckbox.element.checked).toBe(true)
    expect(embeddingsCheckbox.element.checked).toBe(true)

    await embeddingsCheckbox.setValue(false)

    expect(chatCheckbox.element.checked).toBe(true)
    expect(embeddingsCheckbox.element.checked).toBe(false)

    await chatCheckbox.setValue(false)

    expect(chatCheckbox.element.checked).toBe(true)
    expect(embeddingsCheckbox.element.checked).toBe(false)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.openai_capabilities).toEqual([
      'chat_completions'
    ])
  })

  it('disables text generation protocol when only embeddings requests are accepted', async () => {
    const account = buildAccount()
    account.credentials.openai_capabilities = ['embeddings']
    account.extra = {
      openai_responses_mode: 'force_responses',
      openai_responses_supported: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    const responsesModeSelect = wrapper.get<HTMLSelectElement>(
      '[data-testid="openai-responses-mode-select"]'
    )

    expect(responsesModeSelect.element.disabled).toBe(true)
    expect(wrapper.find('[data-testid="openai-responses-mode-not-applicable"]').exists()).toBe(true)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.openai_capabilities).toEqual([
      'embeddings'
    ])
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('openai_responses_mode')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_responses_supported).toBe(true)
  })

  it('submits Codex image tool force-inject mode as bridge override', async () => {
    const account = buildAccount()
    account.extra = {
      codex_image_generation_bridge: false,
      codex_image_generation_bridge_enabled: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    expect(wrapper.text()).toContain('admin.accounts.openai.codexImageTool')
    expect(wrapper.text()).toContain('admin.accounts.openai.codexImageToolDesc')
    expect(wrapper.text()).toContain('admin.accounts.openai.codexImageToolEnabledDesc')

    await wrapper.get('button[data-testid="codex-image-tool-enabled"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.codex_image_generation_bridge).toBe(true)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('codex_image_generation_bridge_enabled')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('codex_image_generation_explicit_tool_policy')
  })

  it('submits Codex image tool no-injection mode without strip policy', async () => {
    const account = buildAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('button[data-testid="codex-image-tool-disabled"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.codex_image_generation_bridge).toBe(false)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('codex_image_generation_explicit_tool_policy')
  })

  it('submits Codex image tool block mode as strip policy and clears bridge override', async () => {
    const account = buildAccount()
    account.extra = {
      codex_image_generation_bridge: true
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    expect(wrapper.text()).toContain('admin.accounts.openai.codexImageToolBlock')
    expect(wrapper.text()).toContain('admin.accounts.openai.codexImageToolBlockDesc')

    await wrapper.get('button[data-testid="codex-image-tool-block"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.codex_image_generation_explicit_tool_policy).toBe('strip')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('codex_image_generation_bridge')
  })

  it('loads strip policy as block mode and clears both keys when reset to inherit', async () => {
    const account = buildAccount()
    account.extra = {
      codex_image_generation_explicit_tool_policy: 'strip'
    }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('button[data-testid="codex-image-tool-inherit"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('codex_image_generation_explicit_tool_policy')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty('codex_image_generation_bridge')
  })

  it('setup-token account can select and submit OAuth WS mode', async () => {
    const account = buildOpenAISetupTokenAccount()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('[data-testid="edit-openai-ws-mode-select"]').setValue('http_bridge')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_oauth_responses_websockets_v2_mode).toBe('http_bridge')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_oauth_responses_websockets_v2_enabled).toBe(true)
  })

  it('allows saving apikey account when backend redacted api_key but credentials_status reports it exists', async () => {
    // 新前端 + 新后端：响应已脱敏，credentials 里没有 api_key，credentials_status.has_api_key=true
    const account = buildAccount()
    account.credentials = {
      base_url: 'https://api.openai.com',
      model_mapping: { 'gpt-5.2': 'gpt-5.2' }
    }
    account.credentials_status = { has_api_key: true }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    // 用户未输入新 key 时，payload 不应带 api_key，由后端合并保留旧值
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).not.toHaveProperty('api_key')
  })

  it('allows saving apikey account against legacy backend without credentials_status', async () => {
    // 新前端 + 旧后端：credentials_status 缺失，但 credentials.api_key 仍是明文，应允许保存
    const account = buildAccount()
    // 显式确保没有 credentials_status
    expect(account.credentials_status).toBeUndefined()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    // 旧后端响应未脱敏，原 api_key 会随 currentCredentials 一起传回去（旧行为，等价于无操作）
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.api_key).toBe('sk-test')
  })

  it('blocks apikey save when neither credentials_status nor legacy api_key indicates existence', async () => {
    const account = buildAccount()
    account.credentials = {
      base_url: 'https://api.openai.com'
    }
    // 既没有 credentials_status 也没有旧的 api_key
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).not.toHaveBeenCalled()
  })

  it.each(['us', 'eu'])('saves Vertex SA location %s while preserving redacted credentials', async (location) => {
    // 新前端 + 新后端：响应已脱敏，credentials 里没有 service_account_json，credentials_status.has_service_account_json=true
    const account = buildVertexAccount()
    account.credentials = {
      project_id: 'demo-project',
      client_email: 'sa@example.iam.gserviceaccount.com',
      location: 'us-central1',
      tier_id: 'vertex'
    }
    account.credentials_status = { has_service_account_json: true }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    const locationSelect = wrapper.findAll('select').find(select => select.find('option[value="us"]').exists())
    expect(locationSelect).toBeDefined()
    await locationSelect!.setValue(location)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.project_id).toBe('demo-project')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.location).toBe(location)
  })

  it('saves and reloads Vertex quota limits and clears only the disabled dimension', async () => {
    const account = buildVertexAccount()
    account.extra = { quota_limit: 200, quota_daily_limit: 20, unrelated: true }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const card = wrapper.getComponent({ name: 'QuotaLimitCard' })
    expect(card.props('totalLimit')).toBe(200)
    expect(card.props('dailyLimit')).toBe(20)
    card.vm.$emit('update:dailyLimit', null)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent'); await flushPromises()
    const extra = updateAccountMock.mock.lastCall?.[1]?.extra
    expect(extra).toMatchObject({ quota_limit: 200, unrelated: true })
    expect(extra).not.toHaveProperty('quota_daily_limit')
    await wrapper.setProps({ account: { ...account, extra } })
    await flushPromises()
    expect(wrapper.getComponent({ name: 'QuotaLimitCard' }).props('totalLimit')).toBe(200)
    expect(wrapper.getComponent({ name: 'QuotaLimitCard' }).props('dailyLimit')).toBeNull()
    wrapper.unmount()
  })

  it('allows saving Vertex SA account against legacy backend without credentials_status', async () => {
    // 新前端 + 旧后端：credentials_status 缺失，但 credentials.service_account_json 仍是明文，应允许保存
    const account = buildVertexAccount()
    expect(account.credentials_status).toBeUndefined()
    expect(account.credentials.service_account_json).toBeTruthy()
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
  })

  it('blocks Vertex SA save when neither credentials_status nor legacy json indicates existence', async () => {
    const account = buildVertexAccount()
    account.credentials = {
      project_id: 'demo-project',
      client_email: 'sa@example.iam.gserviceaccount.com',
      location: 'us-central1',
      tier_id: 'vertex'
    }
    // 既没有 credentials_status 也没有旧的 service_account_json
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).not.toHaveBeenCalled()
  })

  it('keeps the redacted Vertex API key when saving without entering a new one', async () => {
    const account = buildVertexAccount()
    account.credentials = {
      auth_mode: 'apikey',
      project_id: 'demo-project',
      location: 'us-central1',
      tier_id: 'vertex'
    }
    account.credentials_status = { has_api_key: true }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    expect(wrapper.find('[data-testid="edit-vertex-api-key-input"]').exists()).toBe(true)
    await wrapper.get('[data-testid="edit-vertex-api-key-project-id-input"]').setValue('')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const credentials = updateAccountMock.mock.calls[0]?.[1]?.credentials
    expect(credentials).toMatchObject({ auth_mode: 'apikey', location: 'us-central1', tier_id: 'vertex' })
    expect(credentials).not.toHaveProperty('api_key')
    expect(credentials).not.toHaveProperty('project_id')
  })

  it('submits a rotated Vertex API key', async () => {
    const account = buildVertexAccount()
    account.credentials = { auth_mode: 'apikey', location: 'global', tier_id: 'vertex' }
    account.credentials_status = { has_api_key: true }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="edit-vertex-api-key-input"]').setValue(' rotated-key ')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.api_key).toBe('rotated-key')
  })

  it('blocks Vertex API key save when no key exists and none is entered', async () => {
    const account = buildVertexAccount()
    account.credentials = { auth_mode: 'apikey', location: 'global', tier_id: 'vertex' }
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })

    const wrapper = mountModal(account)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).not.toHaveBeenCalled()
  })

  it('loads and submits Antigravity configured project fallback', async () => {
    const account = buildAntigravityAccount('configured-project')
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const input = wrapper.get<HTMLInputElement>('[data-testid="antigravity-project-id-input"]')
    expect(input.element.value).toBe('configured-project')

    await input.setValue('  updated-project  ')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials?.antigravity_project_id).toBe(
      'updated-project'
    )
  })

  it('clears Antigravity configured project fallback when input is empty', async () => {
    const account = buildAntigravityAccount('configured-project')
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const input = wrapper.get<HTMLInputElement>('[data-testid="antigravity-project-id-input"]')

    await input.setValue('')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).not.toHaveProperty(
      'antigravity_project_id'
    )
  })
})

describe('EditAccountModal OpenAI 自动使用重置卡', () => {
  beforeEach(() => {
    authIsSimpleMode.value = true
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
  })

  it('仅对 OpenAI OAuth 母账号显示，默认关闭且阈值为 100/100', () => {
    const parent = mountModal(buildOpenAIOAuthParentAccount())
    expect(parent.find('[data-testid="auto-reset-credit-settings"]').exists()).toBe(true)
    expect((parent.get('[data-testid="auto-reset-credit-5h-threshold"]').element as HTMLInputElement).value).toBe('100')
    expect((parent.get('[data-testid="auto-reset-credit-7d-threshold"]').element as HTMLInputElement).value).toBe('100')
    expect(parent.get('[data-testid="auto-reset-credit-5h-threshold"]').attributes('disabled')).toBeDefined()
    parent.unmount()

    for (const account of [buildAccount(), buildOpenAISetupTokenAccount(), buildOpenAISparkShadowAccount()]) {
      const wrapper = mountModal(account)
      expect(wrapper.find('[data-testid="auto-reset-credit-settings"]').exists()).toBe(false)
      wrapper.unmount()
    }
  })

  it('独立保存两个阈值，并禁止把运行态回写到管理请求', async () => {
    const account = buildOpenAIOAuthParentAccount()
    account.extra = {
      codex_auto_reset_credit_state: {
        status: 'success',
        trigger_window: '5h',
        available_count: 1
      }
    }
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)

    await wrapper.get('[data-testid="auto-reset-credit-enabled"]').trigger('click')
    await wrapper.get('[data-testid="auto-reset-credit-5h-threshold"]').setValue('75.5')
    await wrapper.get('[data-testid="auto-reset-credit-7d-threshold"]').setValue('92')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const extra = updateAccountMock.mock.calls[0]?.[1]?.extra
    expect(extra).toMatchObject({
      auto_reset_credit_enabled: true,
      auto_reset_credit_5h_threshold: 0.755,
      auto_reset_credit_7d_threshold: 0.92
    })
    expect(extra).not.toHaveProperty('codex_auto_reset_credit_state')
    wrapper.unmount()
  })

  it('只选择 7d 时保存触发条件并禁用 5h 阈值', async () => {
    const account = buildOpenAIOAuthParentAccount()
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="auto-reset-credit-enabled"]').trigger('click')
    await wrapper.get('[data-testid="auto-reset-credit-5h-condition"]').setValue(false)
    expect(wrapper.get('[data-testid="auto-reset-credit-5h-threshold"]').attributes('disabled')).toBeDefined()
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).toMatchObject({
      auto_reset_credit_enabled: true,
      auto_reset_credit_5h_disabled: true,
      auto_reset_credit_7d_disabled: false,
      auto_reset_credit_7d_threshold: 1
    })
    wrapper.unmount()
  })

  it('开启后不能取消所有触发条件', async () => {
    const wrapper = mountModal(buildOpenAIOAuthParentAccount())
    await wrapper.get('[data-testid="auto-reset-credit-enabled"]').trigger('click')
    await wrapper.get('[data-testid="auto-reset-credit-5h-condition"]').setValue(false)
    await wrapper.get('[data-testid="auto-reset-credit-7d-condition"]').setValue(false)
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('开启后拒绝超出 0–100 范围的任一阈值', async () => {
    const wrapper = mountModal(buildOpenAIOAuthParentAccount())
    await wrapper.get('[data-testid="auto-reset-credit-enabled"]').trigger('click')
    await wrapper.get('[data-testid="auto-reset-credit-5h-threshold"]').setValue('-0.1')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('非 OpenAI OAuth 母账号即使残留历史自动用卡脏字段也不阻塞提交且剥离脏键', async () => {
    for (const account of [buildAccount(), buildOpenAISparkShadowAccount()]) {
      updateAccountMock.mockReset().mockResolvedValue(account)
      account.extra = {
        ...account.extra,
        auto_reset_credit_enabled: true,
        auto_reset_credit_5h_disabled: true,
        auto_reset_credit_7d_disabled: true,
        auto_reset_credit_5h_threshold: 0.8,
        auto_reset_credit_7d_threshold: 0.9,
        codex_auto_reset_credit_state: { status: 'available', available_count: 1 }
      }
      const wrapper = mountModal(account)
      await wrapper.get('form#edit-account-form').trigger('submit.prevent')
      expect(updateAccountMock).toHaveBeenCalledTimes(1)
      const submittedExtra = updateAccountMock.mock.calls[0]?.[1]?.extra
      expect(submittedExtra).not.toHaveProperty('auto_reset_credit_enabled')
      expect(submittedExtra).not.toHaveProperty('auto_reset_credit_5h_disabled')
      expect(submittedExtra).not.toHaveProperty('auto_reset_credit_7d_disabled')
      expect(submittedExtra).not.toHaveProperty('auto_reset_credit_5h_threshold')
      expect(submittedExtra).not.toHaveProperty('auto_reset_credit_7d_threshold')
      expect(submittedExtra).not.toHaveProperty('codex_auto_reset_credit_state')
      wrapper.unmount()
    }
  })

  it('允许零阈值表示仅余额耗尽时重置', async () => {
    const account = buildOpenAIOAuthParentAccount()
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)
    await wrapper.get('[data-testid="auto-reset-credit-enabled"]').trigger('click')
    await wrapper.get('[data-testid="auto-reset-credit-5h-threshold"]').setValue('0')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra?.auto_reset_credit_5h_threshold).toBe(0)
    wrapper.unmount()
  })
})

describe('EditAccountModal ollama_cloud regressions', () => {
  beforeEach(() => {
    resetPlatformCatalog()
    authIsSimpleMode.value = true
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
  })

  it('defaults missing api_protocol to adaptive and loads extra.allowed_models whitelist', async () => {
    const account = {
      ...buildAccount(),
      platform: 'ollama_cloud',
      type: 'apikey',
      credentials: {
        api_key: 'sk-ollama',
        account_mode: 'ollama_legacy'
      },
      extra: {
        allowed_models: ['qwen3.5:397b', 'gpt-oss:120b']
      }
    } as any
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)

    expect(wrapper.get('[data-testid="model-whitelist-value"]').text()).toBe('qwen3.5:397b,gpt-oss:120b')

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const payload = updateAccountMock.mock.calls[0]?.[1]
    const submitted = payload?.credentials
    expect(submitted).toMatchObject({
      account_mode: 'ollama_legacy',
      api_protocol: 'adaptive',
      base_url: 'https://ollama.com/v1',
      model_mapping: {
        'qwen3.5:397b': 'qwen3.5:397b',
        'gpt-oss:120b': 'gpt-oss:120b'
      },
      api_base_urls: {
        chat_completions: 'https://ollama.com/v1',
        responses: 'https://ollama.com/v1',
        anthropic: 'https://ollama.com'
      }
    })
    expect(payload?.extra?.allowed_models).toBeUndefined()
    wrapper.unmount()
  })

  it('preserves custom base_url in chat_completions protocol and clears threshold override when switching to credits', async () => {
    const account = {
      ...buildAccount(),
      platform: 'ollama_cloud',
      type: 'apikey',
      credentials: {
        api_key: 'sk-ollama',
        account_mode: 'ollama_legacy',
        api_protocol: 'chat_completions',
        base_url: 'https://ollama-relay.internal/v1',
        account_scheduling_threshold: 85,
        model_mapping: { 'qwen3.5:397b': 'qwen3.5:397b' }
      },
      extra: {}
    } as any
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)

    const creditsBtn = wrapper
      .get('[data-testid="edit-generic-account-mode"]')
      .findAll('button')
      .find((btn) => btn.text().includes('admin.accounts.ollamaCloud.accountMode.credits'))
    expect(creditsBtn).toBeDefined()
    await creditsBtn!.trigger('click')
    await flushPromises()

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    const submitted = updateAccountMock.mock.calls[0]?.[1]?.credentials
    expect(submitted).toMatchObject({
      account_mode: 'ollama_credits',
      api_protocol: 'chat_completions',
      base_url: 'https://ollama-relay.internal/v1',
      monthly_credit_usd: 60,
      account_scheduling_threshold: null
    })
    wrapper.unmount()
  })

  it('loads, toggles, and clears openai_ignore_default_service_tier_downgrade on OpenAI API key accounts', async () => {
    const account = {
      ...buildAccount(),
      platform: 'openai',
      type: 'apikey',
      credentials: {
        api_key: 'sk-relay',
        base_url: 'http://127.0.0.1:8080/v1'
      },
      extra: {
        openai_ignore_default_service_tier_downgrade: true
      }
    } as any
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(account)

    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('true')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-custom-base-url-hint"]').exists()
    ).toBe(false)

    await toggle.trigger('click')
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-custom-base-url-hint"]').exists()
    ).toBe(true)

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty(
      'openai_ignore_default_service_tier_downgrade'
    )
    wrapper.unmount()
  })

  it('enables openai_ignore_default_service_tier_downgrade and hides toggle on OpenAI OAuth', async () => {
    const apiKeyAccount = {
      ...buildAccount(),
      platform: 'openai',
      type: 'apikey',
      credentials: {
        api_key: 'sk-relay',
        base_url: 'https://codex-relay.example.com/v1'
      },
      extra: {}
    } as any
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset()
    checkMixedChannelRiskMock.mockResolvedValue({ has_risk: false })
    updateAccountMock.mockResolvedValue(apiKeyAccount)

    const wrapper = mountModal(apiKeyAccount)
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-custom-base-url-hint"]').exists()
    ).toBe(true)
    await wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')

    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(
      updateAccountMock.mock.calls[0]?.[1]?.extra?.openai_ignore_default_service_tier_downgrade
    ).toBe(true)
    wrapper.unmount()

    const oauthAccount = {
      ...buildAccount(),
      platform: 'openai',
      type: 'oauth',
      extra: {}
    } as any
    const oauthWrapper = mountModal(oauthAccount)
    expect(
      oauthWrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').exists()
    ).toBe(false)
    oauthWrapper.unmount()
  })

  it('切回官方地址时停用并清除中转档位设置', async () => {
    const account = {
      ...buildAccount(),
      platform: 'openai' as const,
      type: 'apikey' as const,
      credentials: { api_key: 'sk-test', base_url: 'https://relay.example/v1' },
      extra: { openai_ignore_default_service_tier_downgrade: true }
    }
    updateAccountMock.mockReset().mockResolvedValue(account)
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    const wrapper = mountModal(account)
    const toggle = wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('true')
    await wrapper.get('input[placeholder="https://api.openai.com"]').setValue('https://api.openai.com/v1')
    expect(toggle.attributes('disabled')).toBeDefined()
    expect(toggle.attributes('aria-checked')).toBe('false')
    await wrapper.get('input[placeholder="https://api.openai.com"]').setValue('https://another-relay.example/v1')
    expect(toggle.attributes('disabled')).toBeUndefined()
    expect(toggle.attributes('aria-checked')).toBe('false')
    await wrapper.get('input[placeholder="https://api.openai.com"]').setValue('https://api.openai.com/v1')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock).toHaveBeenCalledTimes(1)
    expect(updateAccountMock.mock.calls[0]?.[1]?.extra).not.toHaveProperty(
      'openai_ignore_default_service_tier_downgrade'
    )
    wrapper.unmount()
  })

  it('resyncs openai_ignore_default_service_tier_downgrade when switching account prop while mounted', async () => {
    const enabledAccount = {
      ...buildAccount(),
      id: 101,
      platform: 'openai',
      type: 'apikey',
      credentials: { api_key: 'sk-1', base_url: 'http://127.0.0.1:8080/v1' },
      extra: { openai_ignore_default_service_tier_downgrade: true }
    } as any
    const disabledAccount = {
      ...buildAccount(),
      id: 102,
      platform: 'openai',
      type: 'apikey',
      credentials: { api_key: 'sk-2', base_url: 'https://api.openai.com' },
      extra: {}
    } as any

    const wrapper = mountModal(enabledAccount)
    expect(
      wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').attributes('aria-checked')
    ).toBe('true')

    await wrapper.setProps({ account: disabledAccount })
    expect(
      wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').attributes('aria-checked')
    ).toBe('false')
    wrapper.unmount()
  })
})

describe('EditAccountModal gemini explicit cache upstream switch', () => {
  function buildGeminiApiKeyAccount(credentials: Record<string, unknown>) {
    return {
      id: 21,
      name: 'Gemini upstream gateway',
      notes: '',
      platform: 'gemini',
      type: 'apikey',
      credentials: { api_key: 'sk-upstream', ...credentials },
      credentials_status: { has_api_key: true },
      extra: {},
      proxy_id: null,
      concurrency: 1,
      priority: 1,
      rate_multiplier: 1,
      status: 'active',
      group_ids: [],
      expires_at: null,
      auto_pause_on_expired: false
    } as any
  }

  beforeEach(() => {
    authIsSimpleMode.value = true
    updateAccountMock.mockReset()
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
  })

  it('hides the switch for the official AI Studio address', () => {
    const wrapper = mountModal(buildGeminiApiKeyAccount({ base_url: 'https://generativelanguage.googleapis.com' }))
    expect(wrapper.find('[data-testid="explicit-cache-upstream-section"]').exists()).toBe(false)
  })

  it('loads and saves the switch and ttl limit for a custom upstream', async () => {
    const account = buildGeminiApiKeyAccount({
      base_url: 'https://upstream.example.com',
      explicit_cache_upstream: true,
      explicit_cache_upstream_max_ttl_seconds: 1800
    })
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)

    expect(wrapper.find('[data-testid="explicit-cache-upstream-section"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="explicit-cache-upstream-toggle"]').attributes('aria-checked')).toBe('true')
    const ttlInput = wrapper.get('[data-testid="explicit-cache-upstream-max-ttl"]')
    expect((ttlInput.element as HTMLInputElement).value).toBe('1800')

    await ttlInput.setValue('3600')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    expect(updateAccountMock.mock.calls[0]?.[1]?.credentials).toMatchObject({
      explicit_cache_upstream: true,
      explicit_cache_upstream_max_ttl_seconds: 3600
    })
  })

  it('removes both fields when the switch is turned off', async () => {
    const account = buildGeminiApiKeyAccount({
      base_url: 'https://upstream.example.com',
      explicit_cache_upstream: true,
      explicit_cache_upstream_max_ttl_seconds: 1800
    })
    updateAccountMock.mockResolvedValue(account)
    const wrapper = mountModal(account)

    await wrapper.get('[data-testid="explicit-cache-upstream-toggle"]').trigger('click')
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    const credentials = updateAccountMock.mock.calls[0]?.[1]?.credentials
    expect(credentials).not.toHaveProperty('explicit_cache_upstream')
    expect(credentials).not.toHaveProperty('explicit_cache_upstream_max_ttl_seconds')
  })
})
