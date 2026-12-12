import { defineComponent } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AccountExecutionSettings from '../AccountExecutionSettings.vue'
import OpenAIUploadTimeoutSettings from '../OpenAIUploadTimeoutSettings.vue'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
vi.mock('@/api/admin/vm2apiFeature', () => ({ getVM2APIFeatureSettings: vi.fn().mockResolvedValue({ enabled: true }) }))
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: { connections: vi.fn().mockResolvedValue([{ id: 'conn', name: 'VM', enabled: true }, { id: 'cps', name: 'CPS', provider: 'cps', enabled: true }]) } }))
import {
  BUILTIN_PLATFORM_CATALOG,
  resetPlatformCatalog,
  setPlatformCatalog,
} from '@/constants/platformCatalog'

enableAutoUnmount(afterEach)

const {
  createAccountMock,
  probeUpstreamBillingMock,
  previewUpstreamGroup,
  syncUpstreamModelsMock,
  showWarningMock,
  importCodexSessionMock,
  createOpenAICodexPATMock,
  refreshOpenAITokenMock,
  authIsSimpleMode,
  createTokenGuardV2AccountMock,
} = vi.hoisted(() => ({
  createAccountMock: vi.fn(),
  probeUpstreamBillingMock: vi.fn(),
  previewUpstreamGroup: vi.fn(),
  syncUpstreamModelsMock: vi.fn(),
  showWarningMock: vi.fn(),
  importCodexSessionMock: vi.fn(),
  createOpenAICodexPATMock: vi.fn(),
  refreshOpenAITokenMock: vi.fn(),
  authIsSimpleMode: { value: true },
  createTokenGuardV2AccountMock: vi.fn().mockResolvedValue({}),
}))

vi.mock('@/api/admin/accountTokenGuardV2', () => ({ createTokenGuardV2Account: createTokenGuardV2AccountMock }))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showWarning: showWarningMock,
  }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get isSimpleMode() {
      return authIsSimpleMode.value
    },
  }),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    proxies: { listGroups: vi.fn().mockResolvedValue([{ id: 7, name: 'Tokyo pool', proxy_count: 2, active_proxy_count: 1 }]) },
    accounts: {
      getManagementCapabilities: vi.fn().mockResolvedValue({ web_search_enabled: false, account_quota_notify_enabled: false }),
      create: createAccountMock,
      probeUpstreamBilling: probeUpstreamBillingMock,
      previewUpstreamGroup,
      syncUpstreamModels: syncUpstreamModelsMock,
      checkMixedChannelRisk: vi.fn().mockResolvedValue({ has_risk: false }),
      importCodexSession: importCodexSessionMock,
      createOpenAICodexPAT: createOpenAICodexPATMock,
      refreshOpenAIToken: refreshOpenAITokenMock,
    },
    antigravity: {
      refreshAntigravityToken: vi.fn().mockResolvedValue({ access_token: 'test-access-token' }),
    },
    settings: {
      getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false, providers: [] }),
      getSettings: vi.fn().mockResolvedValue({}),
    },
    tlsFingerprintProfiles: {
      list: vi.fn().mockResolvedValue([]),
    },
  },
}))

vi.mock('@/api/admin/accounts', () => ({
  getAntigravityDefaultModelMapping: vi.fn().mockResolvedValue([]),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

import CreateAccountModal from '../CreateAccountModal.vue'
import AccountAdoptedOptions from '../AccountAdoptedOptions.vue'
import CodexTicketProxySettings from '../CodexTicketProxySettings.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'

const BaseDialogStub = defineComponent({
  name: 'BaseDialog',
  props: { show: { type: Boolean, default: false } },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
})

const OAuthAuthorizationFlowStub = defineComponent({
  name: 'OAuthAuthorizationFlow',
  props: {
    showManualOption: Boolean,
    showCodexSessionImportOption: Boolean,
    showAgentIdentityOption: Boolean,
    showCodexPatOption: Boolean,
    initialInputMethod: String,
  },
  data: () => ({ inputMethod: 'manual' }),
  emits: ['import-codex-session', 'import-codex-pat', 'validate-refresh-token'],
  template: `
    <div>
      <button data-testid="import-codex-session" @click="$emit('import-codex-session', 'session-json')">session</button>
      <button data-testid="import-codex-pat" @click="$emit('import-codex-pat', 'pat-token')">pat</button>
    </div>
  `,
})

const GroupSelectorStub = defineComponent({
  name: 'GroupSelector',
  props: {
    modelValue: {
      type: Array,
      default: () => [],
    },
  },
  emits: ['update:modelValue'],
  template: `
    <button
      type="button"
      data-testid="select-pricing-groups"
      @click="$emit('update:modelValue', [1, 2])"
    >
      groups
    </button>
  `,
})

const ModelWhitelistSelectorStub = defineComponent({
  name: 'ModelWhitelistSelector',
  props: {
    modelValue: {
      type: Array,
      default: () => [],
    },
    platform: String,
    syncCredentials: Object,
  },
  emits: ['update:modelValue', 'upstream-synced'],
  template: `<button
    type="button"
    data-testid="model-whitelist-selector"
    @click="$emit('update:modelValue', ['public-glm']); $emit('upstream-synced')"
  >models</button>`,
})

function mountModal(groups: any[] = []) {
  return mount(CreateAccountModal, {
    props: { show: true, proxies: [], groups },
    global: {
      stubs: {
        BaseDialog: BaseDialogStub,
        OAuthAuthorizationFlow: OAuthAuthorizationFlowStub,
        ConfirmDialog: true,
        Select: true,
        Icon: true,
        PlatformIcon: true,
        ProxySelector: true,
        ProxyAdBanner: true,
        GroupSelector: GroupSelectorStub,
        ModelWhitelistSelector: ModelWhitelistSelectorStub,
        QuotaLimitCard: true,
        OpenAITwoFAImport: { name: 'OpenAITwoFAImport', props: ['importCredential'], template: '<div data-testid="first-2fa-import" />' },
      },
    },
  })
}

async function selectButtonByText(wrapper: ReturnType<typeof mountModal>, text: string) {
  const button = wrapper.findAll('button').find((candidate) => candidate.text().includes(text))
  expect(button).toBeDefined()
  await button?.trigger('click')
  await flushPromises()
}

async function submitApiKeyAccount(
  platform: 'openai' | 'anthropic',
  enableLongContextBilling = false,
  disableUpstreamBillingProbe = false
) {
  const wrapper = mountModal()
  await selectButtonByText(wrapper, platform === 'openai' ? 'OpenAI' : 'admin.accounts.claudeConsole')
  if (platform === 'openai') {
    await selectButtonByText(wrapper, 'API Key')
  }
  await wrapper.get('form#create-account-form input[type="text"]').setValue(`${platform} account`)
  await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
  if (enableLongContextBilling) {
    await wrapper.get('[data-testid="openai-long-context-billing-toggle"]').trigger('click')
  }
  if (disableUpstreamBillingProbe) {
    await wrapper.get('[data-testid="upstream-billing-auto-probe"]').trigger('click')
  }
  await wrapper.get('form#create-account-form').trigger('submit.prevent')
  await flushPromises()
  return wrapper
}

async function openCodexImportStep(toggleClicks = 0, bpsToggleClicks = 0) {
  const wrapper = mountModal()
  await selectButtonByText(wrapper, 'OpenAI')
  for (let click = 0; click < toggleClicks; click += 1) {
    await wrapper.get('[data-testid="openai-long-context-billing-toggle"]').trigger('click')
  }
  for (let click = 0; click < bpsToggleClicks; click += 1) {
    await wrapper.get('[data-testid="create-excel-bps-toggle"]').trigger('click')
  }
  await wrapper.get('form#create-account-form input[type="text"]').setValue('Codex import')
  await wrapper.get('form#create-account-form').trigger('submit.prevent')
  return wrapper
}

describe('CreateAccountModal OpenAI long-context billing', () => {
  it('creates an OpenAI account with explicit video path and pool error guard', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI'); await selectButtonByText(wrapper, 'API Key')
    wrapper.getComponent(AccountAdoptedOptions).vm.$emit('update:modelValue', { videos: true, videos_modified: true,
      openai_video_create_path: '/v1/videos/generations', openai_video_create_path_modified: true,
      pool_error_guard: { enabled: true, threshold_percent: 70, window_minutes: 3, min_samples: 10 }, pool_error_guard_modified: true })
    const pool = wrapper.findAll('button').find(button => button.element.parentElement?.querySelector('label')?.textContent?.trim() === 'admin.accounts.poolMode')!
    await pool.trigger('click')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('guard video')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('fixture')
    await wrapper.get('form#create-account-form').trigger('submit.prevent'); await flushPromises()
    expect(createAccountMock.mock.lastCall?.[0].credentials).toMatchObject({ pool_mode: true,
      pool_error_guard: { enabled: true, threshold_percent: 70, window_minutes: 3, min_samples: 10 }, openai_video_create_path: '/v1/videos/generations' })
    wrapper.unmount()
  })
  it.each(['image', 'video'] as const)('preselects a %s account while preserving local concurrency', async mediaKind => {
    const wrapper = mountModal()
    await wrapper.setProps({ mediaKind }); await flushPromises()
    await wrapper.get('form#create-account-form input[type="text"]').setValue('media fixture')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('fixture-key')
    await wrapper.get('form#create-account-form').trigger('submit.prevent'); await flushPromises()
    const payload = createAccountMock.mock.lastCall?.[0]
    expect(payload).toMatchObject({ platform: 'openai', type: 'apikey', extra: { media_generation_kind: mediaKind } })
    expect(payload.concurrency).toBeGreaterThan(0); expect(payload.concurrency).not.toBe(1000)
    if (mediaKind === 'video') expect(payload.credentials.openai_capabilities).toContain('videos')
  })
  it.each(['unchanged', 'direct', 'fixed', 'random'])('describes manual API Key proxy settings and preserves the %s payload', async proxyMode => {
    const wrapper = mountModal()
    await wrapper.setProps({ proxies: [{ id: 7, name: 'Proxy 7', host: 'proxy.example.test', port: 8080, protocol: 'http' }] as any })
    await selectButtonByText(wrapper, 'OpenAI')
    expect(wrapper.text()).toContain('admin.accountImportSettings.proxyInheritHint')
    await selectButtonByText(wrapper, 'API Key')
    expect(wrapper.text()).toContain('admin.accountImportSettings.manualApiKeyProxyHint')
    expect(wrapper.text()).not.toContain('admin.accountImportSettings.proxyInheritHint')
    if (proxyMode === 'direct' || proxyMode === 'fixed') {
      wrapper.getComponent(ProxySelector).vm.$emit('update:modelValue', proxyMode === 'fixed' ? 7 : null)
    } else if (proxyMode === 'random') {
      await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(true)
    }
    await wrapper.get('form#create-account-form input[type="text"]').setValue('manual key')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('synthetic-api-key')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    const payload = createAccountMock.mock.lastCall?.[0]
    expect(payload.type).toBe('apikey')
    expect(payload.proxy_id).toBe(proxyMode === 'fixed' ? 7 : proxyMode === 'direct' ? 0 : null)
    expect(payload).not.toHaveProperty('use_import_defaults')
    if (proxyMode === 'random') expect(payload.extra).toMatchObject({ proxy_mode: 'random', random_proxy_pool_scope: 'all' })
    else expect(payload.extra ?? {}).not.toHaveProperty('proxy_mode')
    wrapper.unmount()
  })
  it('retains the inherited proxy hint for OAuth imports and other manual account types', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    expect(wrapper.text()).toContain('admin.accountImportSettings.proxyInheritHint')
    expect(wrapper.text()).not.toContain('admin.accountImportSettings.manualApiKeyProxyHint')
    await selectButtonByText(wrapper, 'Anthropic')
    await selectButtonByText(wrapper, 'admin.accounts.claudeConsole')
    expect(wrapper.text()).toContain('admin.accountImportSettings.manualApiKeyProxyHint')
    await selectButtonByText(wrapper, 'admin.accounts.bedrockLabel')
    expect(wrapper.text()).toContain('admin.accountImportSettings.proxyInheritHint')
    expect(wrapper.text()).not.toContain('admin.accountImportSettings.manualApiKeyProxyHint')
    wrapper.unmount()
  })
  it('creates an OpenAI API key with explicitly selected image models and raw reasoning output', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('[data-testid="model-image-models"]').setValue(' Vision-Model,vision-model\nsecond-model ')
    await wrapper.get('[data-testid="model-reasoning-content"]').setValue('enabled')
    await wrapper.get('[data-testid="model-chat-session-id"]').setValue('enabled')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Capabilities')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('synthetic')
    await wrapper.get('form').trigger('submit.prevent'); await flushPromises()
    expect(createAccountMock.mock.lastCall?.[0]).toMatchObject({ extra: {
      image_input_models: ['Vision-Model', 'second-model'], openai_chat_reasoning_content: true, openai_chat_session_id: true
    } })
    wrapper.unmount()
  })
  it('passes image declarations to an actual Codex session import without API-key-only reasoning', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    expect(wrapper.find('[data-testid="model-reasoning-content"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="model-chat-session-id"]').exists()).toBe(false)
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('[data-testid="model-image-models"]').setValue('vision-model')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Codex import')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click'); await flushPromises()
    expect(importCodexSessionMock.mock.lastCall?.[0].extra.image_input_models).toEqual(['vision-model'])
    expect(importCodexSessionMock.mock.lastCall?.[0].extra).not.toHaveProperty('openai_chat_reasoning_content')
    wrapper.unmount()
  })
  it('creates an Anthropic API key with explicitly requested cache TTL billing', async () => {
    const wrapper=mountModal();await selectButtonByText(wrapper,'admin.accounts.claudeConsole')
    await wrapper.get('[data-testid="request-cache-ttl"]').setValue(true)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('TTL account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('synthetic')
    await wrapper.get('form#create-account-form').trigger('submit.prevent');await flushPromises()
    expect(createAccountMock.mock.lastCall?.[0]).toMatchObject({platform:'anthropic',type:'apikey',extra:{cache_ttl_billing_from_request:true}})
    wrapper.unmount()
  })
  it('passes an explicit OpenAI RPM ceiling through Codex import', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="openai-rpm-limit"]').setValue('12')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('RPM import')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click'); await flushPromises()
    expect(importCodexSessionMock.mock.lastCall?.[0].extra.base_rpm).toBe(12)
  })
  it('creates Qwen API keys with independent opt-in cache and affinity switches', async () => {
    const wrapper = mountModal()
    await wrapper.get('[data-testid="platform-button-qwen"]').trigger('click')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Qwen fixture')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('fixture-key')
    expect((wrapper.get('[data-testid="qwen-session-cache"]').element as HTMLSelectElement).value).toBe('disabled')
    await wrapper.get('[data-testid="qwen-session-cache"]').setValue('enabled')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.lastCall?.[0]).toMatchObject({ platform: 'qwen', type: 'apikey', credentials: { qwen_session_cache_enabled: true, qwen_strict_session_affinity: false } })
  })
  it.each(['conn', 'cps'])('imports a Codex account with external connection %s and no active local policy', async connectionId => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    wrapper.getComponent(AccountExecutionSettings).vm.$emit('update:modelValue', { mode: 'vm2api', connectionId })
    await wrapper.vm.$nextTick()
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('[data-testid="model-image-models"]').setValue('vm-vision')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('VM import')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click'); await flushPromises()
    expect(importCodexSessionMock.mock.lastCall?.[0]).toMatchObject({ proxy_id: 0, codex_ticket_enabled: false, extra: { execution_mode: 'vm2api', vm2api_connection_id: connectionId, openai_excel_bps: false, openai_codex_ticket_enabled: false } })
    expect(importCodexSessionMock.mock.lastCall?.[0].extra).not.toHaveProperty('vm2api_provider')
    expect(importCodexSessionMock.mock.lastCall?.[0].extra.image_input_models).toEqual(['vm-vision'])
  })
  it('saves the request timezone and blocks draft model synchronization through a random pool', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI'); await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('timezone account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue(' api-key ')
    await wrapper.get('[data-testid="create-request-timezone"]').setValue('Asia/Shanghai')
    await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(true)
    expect(wrapper.findAllComponents(ModelWhitelistSelectorStub).every(selector => !selector.props('syncCredentials'))).toBe(true)
    expect(wrapper.find('[data-testid="random-proxy-preview-blocked"]').exists()).toBe(true)
    await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(false)
    await wrapper.get('form#create-account-form').trigger('submit.prevent'); await flushPromises()
    expect(createAccountMock.mock.lastCall?.[0].extra.openai_request_timezone).toBe('Asia/Shanghai')
  })

  it('passes an explicit upload limit through the actual import payload', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    wrapper.getComponent(OpenAIUploadTimeoutSettings).vm.$emit('update:modelValue', 0)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Upload disabled')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click'); await flushPromises()
    expect(importCodexSessionMock.mock.lastCall?.[0].extra.openai_upload_timeout_seconds).toBe(0)
  })
  it('imports through the ordinary account path without retired mode controls or fields', async () => {
    const wrapper = await openCodexImportStep()
    expect(wrapper.find('[data-testid="create-openai-cps-mode-toggle"]').exists()).toBe(false)
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(Object.keys(importCodexSessionMock.mock.lastCall?.[0].extra ?? {}).some(key => key.startsWith('openai_cps_'))).toBe(false)
  })







  it('preserves omitted Prism defaults and submits an explicit model scope', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="create-prism-toggle"]').setValue(true)
    await wrapper.get('[data-testid="create-prism-model-gpt-6-luna"]').setValue(false)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Prism import')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock.mock.lastCall?.[0].extra).toMatchObject({ openai_prism_browser: true })
    expect(importCodexSessionMock.mock.lastCall?.[0].extra.openai_prism_browser_models).not.toContain('gpt-6-luna')
    wrapper.unmount()
    const untouched = await openCodexImportStep()
    await untouched.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock.mock.lastCall?.[0].extra).not.toHaveProperty('openai_prism_browser')
    untouched.unmount()
  })
  it('submits explicit Prism disablement with an empty scope after toggling off', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="create-prism-toggle"]').setValue(true)
    await wrapper.get('[data-testid="create-prism-toggle"]').setValue(false)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Disabled Prism import')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock.mock.lastCall?.[0].extra).toMatchObject({ openai_prism_browser: false, openai_prism_browser_models: [] })
    wrapper.unmount()
  })
  it.each(['session', 'pat'])('keeps billing region matching through Codex %s import without requiring known billing evidence', async method => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('billing')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Region test')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get(`[data-testid="import-codex-${method}"]`).trigger('click')
    await flushPromises()
    const mock = method === 'session' ? importCodexSessionMock : createOpenAICodexPATMock
    expect(mock).toHaveBeenCalledWith(expect.objectContaining({ extra: expect.objectContaining({ proxy_region_mode: 'billing', proxy_region_country: '' }) }))
    wrapper.unmount()
  })

  it('preserves a manual proxy region on each refresh token account', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="proxy-region-mode"]').setValue('manual')
    await wrapper.get('[data-testid="proxy-region-country"]').setValue('PH')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Region RT')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    wrapper.getComponent(OAuthAuthorizationFlowStub).vm.$emit('validate-refresh-token', 'rt-first\nrt-second')
    await flushPromises()
    expect(createAccountMock).toHaveBeenCalledTimes(2)
    for (const [payload] of createAccountMock.mock.calls) expect(payload.extra).toEqual(expect.objectContaining({ proxy_region_mode: 'manual', proxy_region_country: 'PH' }))
    wrapper.unmount()
  })

  it('inherits ticket proxy defaults and retains explicit group selection on import', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    expect(wrapper.find('[data-testid="codex-ticket-proxy-account"]').exists()).toBe(false)
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('group')
    await flushPromises()
    await settings.get('[data-testid="random-proxy-group"]').setValue('7')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Account proxy tickets')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock).toHaveBeenCalledWith(expect.objectContaining({
      proxy_id: null,
      extra: expect.objectContaining({
        proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7
      })
    }))
    expect(importCodexSessionMock.mock.calls[0][0].extra.codex_ticket_proxy_mode).toBeUndefined()
    wrapper.unmount()
  })

  it('preserves independent ticket proxy settings on each account in a refresh-token batch', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="codex-ticket-proxy-override"]').setValue(true)
    await wrapper.get('[data-testid="codex-ticket-proxy-random"]').setValue(true)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('RT tickets')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    wrapper.getComponent(OAuthAuthorizationFlowStub).vm.$emit('validate-refresh-token', 'rt-first\nrt-second')
    await flushPromises()
    expect(createAccountMock).toHaveBeenCalledTimes(2)
    for (const [payload] of createAccountMock.mock.calls) {
      expect(payload.extra).toEqual(expect.objectContaining({ codex_ticket_proxy_mode: 'random', codex_ticket_proxy_id: 0 }))
      expect(payload.proxy_id).toBeNull()
      expect(payload.extra.proxy_mode).toBeUndefined()
    }
    wrapper.unmount()
  })

  it.each(['session', 'pat'])('keeps a fixed ticket proxy separate in Codex %s imports', async (method) => {
    const wrapper = mountModal()
    await wrapper.setProps({ proxies: [{ id: 7, name: 'Ticket', protocol: 'http', host: 'ticket.example', port: 8080, status: 'active' }] as any })
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="codex-ticket-proxy-override"]').setValue(true)
    wrapper.getComponent(CodexTicketProxySettings).vm.$emit('update:modelValue', { mode: 'fixed', proxyId: 7 })
    await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(true)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Ticket test')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get(`[data-testid="import-codex-${method}"]`).trigger('click')
    await flushPromises()
    const mock = method === 'session' ? importCodexSessionMock : createOpenAICodexPATMock
    expect(mock).toHaveBeenCalledWith(expect.objectContaining({
      proxy_id: null,
      extra: expect.objectContaining({ codex_ticket_proxy_mode: 'fixed', codex_ticket_proxy_id: 7, proxy_mode: 'random' })
    }))
    wrapper.unmount()
  })

  it('prevents entering OAuth import with an empty fixed ticket proxy', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="codex-ticket-proxy-override"]').setValue(true)
    await wrapper.get('[data-testid="codex-ticket-proxy-fixed"]').setValue(true)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Ticket test')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    expect(wrapper.find('[data-testid="import-codex-session"]').exists()).toBe(false)
    expect(importCodexSessionMock).not.toHaveBeenCalled()
    expect(createOpenAICodexPATMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each(['session', 'pat'])('lets Codex %s inherit defaults while allowing explicit direct routing', async (method) => {
    for (const direct of [false, true]) {
      const wrapper = mountModal()
      await selectButtonByText(wrapper, 'OpenAI')
      if (direct) wrapper.getComponent(ProxySelector).vm.$emit('update:modelValue', null)
      await wrapper.get('form#create-account-form input[type="text"]').setValue('Import defaults')
      await wrapper.get('form#create-account-form').trigger('submit.prevent')
      await wrapper.get(`[data-testid="import-codex-${method}"]`).trigger('click')
      await flushPromises()
      const mock = method === 'session' ? importCodexSessionMock : createOpenAICodexPATMock
      const payload = mock.mock.calls.at(-1)![0]
      expect(payload.proxy_id).toBe(direct ? 0 : null)
      expect(payload.extra).not.toHaveProperty('codex_ticket_proxy_mode')
      expect(payload).not.toHaveProperty('protection_enabled')
      expect(payload).not.toHaveProperty('codex_ticket_enabled')
      wrapper.unmount()
    }
  })

  beforeEach(() => {
    authIsSimpleMode.value = true
    createAccountMock.mockReset().mockResolvedValue({ id: 42, platform: 'openai', type: 'apikey' })
    probeUpstreamBillingMock.mockReset().mockResolvedValue({})
    syncUpstreamModelsMock.mockReset().mockResolvedValue({ models: [], metadata: {} })
    showWarningMock.mockReset()
    importCodexSessionMock.mockReset().mockResolvedValue({
      created: 1,
      updated: 0,
      skipped: 0,
      failed: 0,
      errors: [],
      warnings: [],
    })
    createOpenAICodexPATMock.mockReset().mockResolvedValue({})
    refreshOpenAITokenMock.mockReset().mockResolvedValue({ access_token: 'test-access', refresh_token: 'test-refresh' })
  })

  afterEach(() => vi.useRealTimers())

  it('imports first 2FA credentials locally and enrolls the resolved account in encrypted operations', async () => {
    importCodexSessionMock.mockResolvedValueOnce({ created: 1, updated: 0, skipped: 0, failed: 0, items: [{ action: 'created', account_id: 417 }] })
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="execution-mode"]').setValue('vm2api')
    await wrapper.get('[data-testid="openai-two-fa"]').trigger('click')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    const importer = wrapper.getComponent({ name: 'OpenAITwoFAImport' }).props('importCredential')
    await importer({ access_token: 'synthetic-at', refresh_token: 'synthetic-rt' }, 'fixture@example.invalid', { email: 'fixture@example.invalid', password: 'synthetic-password', mfa_secret: 'synthetic-totp' })
    expect(importCodexSessionMock).toHaveBeenCalledWith(expect.objectContaining({ update_existing: false, skip_existing: true, extra: expect.objectContaining({ execution_mode: 'local' }) }))
    expect(createTokenGuardV2AccountMock).toHaveBeenCalledWith(expect.objectContaining({ account_id: 417, credential_mode: 'password_totp', proxy_source: 'account', password: 'synthetic-password', totp_secret: 'synthetic-totp' }))
  })

  it('fills the name and notes from the unsaved API key and its adaptive Chat URL', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Kimi')
    await wrapper.get('[data-testid="cn-adaptive-base-url-chat_completions"]').setValue('https://relay.example/v1')
    await wrapper.get('form input[type="password"]').setValue('test-key')
    previewUpstreamGroup.mockResolvedValue({ name: '标准组', notes: '共享账号' })

    await selectButtonByText(wrapper, 'admin.accounts.upstreamBilling.syncGroup')
    await flushPromises()

    expect(previewUpstreamGroup).toHaveBeenCalledWith({
      platform: 'kimi', base_url: 'https://relay.example/v1', api_key: 'test-key', proxy_id: null
    }, expect.anything())
    expect(wrapper.get<HTMLInputElement>('[data-tour="account-form-name"]').element.value).toBe('标准组')
    expect(wrapper.get<HTMLTextAreaElement>('textarea').element.value).toBe('共享账号')
    expect(createAccountMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('creates an API key account with group sync only after opt-in', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('[data-tour="account-form-name"]').setValue('local')
    await wrapper.get('form input[type="password"]').setValue('synthetic-key')
    const group = wrapper.get('[data-testid="upstream-billing-group-sync"]')
    const probe = wrapper.get('[data-testid="upstream-billing-auto-probe"]')
    expect(group.attributes('aria-checked')).toBe('false')
    await probe.trigger('click')
    await group.trigger('click')
    expect(probe.attributes('aria-checked')).toBe('true')
    await wrapper.get('#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]).toMatchObject({
      upstream_billing_group_sync_enabled: true, upstream_billing_probe_enabled: true
    })
    wrapper.unmount()
  })

  it('can create a passthrough account with model filtering enabled', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('filtered passthrough')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('synthetic-key')
    await wrapper.get('[data-testid="create-openai-passthrough-toggle"]').trigger('click')
    await wrapper.get('[data-testid="create-openai-passthrough-model-filter"]').setValue(true)
    wrapper.getComponent(ModelWhitelistSelectorStub).vm.$emit('update:modelValue', ['qwen3.8-max'])
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    const payload = createAccountMock.mock.calls[0]?.[0]
    expect(payload.extra.openai_passthrough).toBe(true)
    expect(payload.extra.openai_passthrough_model_filter).toBe(true)
    expect(payload.credentials.model_mapping).toEqual({ 'qwen3.8-max': 'qwen3.8-max' })
    wrapper.unmount()
  })

  it('creates a daily cooldown together with reusable random proxy settings and other extra', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('scheduled account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('[data-testid="random-proxy-settings"] input[type="checkbox"]').setValue(true)
    expect(wrapper.find('[data-testid="random-proxy-reuse-minutes"]').exists()).toBe(false)
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]?.extra).toMatchObject({
      daily_cooldown: { enabled: true, start: '23:00', end: '08:00', timezone: 'Asia/Shanghai' },
      proxy_mode: 'random', random_proxy_max_reuse_minutes: 0,
      openai_long_context_billing_enabled: false
    })
    wrapper.unmount()
  })

  it('rejects equal daily cooldown times before creating an account', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('invalid schedule')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    wrapper.getComponent('[data-testid="daily-cooldown-end"]').vm.$emit('update:modelValue', '23:00')
    await flushPromises()
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    expect(createAccountMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('creates an account with only the selected random proxies', async () => {
    const wrapper = mountModal()
    await wrapper.setProps({ proxies: [{ id: 7, name: 'Proxy 7', host: 'proxy.example.com', port: 8080, protocol: 'http' }] as any })
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('random account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('selected')
    await settings.get('input[value="7"]').setValue(true)
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]).toMatchObject({
      proxy_id: null,
      extra: { proxy_mode: 'random', random_proxy_pool_scope: 'selected', random_proxy_pool_ids: [7], random_proxy_empty_pool_policy: 'reject' }
    })
    wrapper.unmount()
  })

  it('requires a group and creates an account using its dynamic membership', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('group account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('group')
    await flushPromises()
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    expect(createAccountMock).not.toHaveBeenCalled()
    await settings.get('[data-testid="random-proxy-group"]').setValue('7')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]).toMatchObject({
      proxy_id: null,
      extra: { proxy_mode: 'random', random_proxy_pool_scope: 'group', random_proxy_group_id: 7, random_proxy_pool_ids: [] }
    })
    wrapper.unmount()
  })

  it('omits transient group settings when random mode is disabled before creation', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('direct account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    const settings = wrapper.get('[data-testid="random-proxy-settings"]')
    await settings.get('input[type="checkbox"]').setValue(true)
    await settings.get('[data-testid="random-proxy-scope"]').setValue('group')
    await flushPromises()
    await settings.get('[data-testid="random-proxy-group"]').setValue('7')
    await settings.get('input[type="checkbox"]').setValue(false)
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    const payload = createAccountMock.mock.calls[0]?.[0]
    expect(payload.proxy_id).toBe(0)
    expect(payload.extra || {}).not.toHaveProperty('random_proxy_group_id')
    expect(payload.extra || {}).not.toHaveProperty('proxy_mode')
    wrapper.unmount()
  })

  it('sets month and year expiry presets without submitting the account form', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-01-31T12:34:00'))
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('expiry account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    const input = wrapper.get<HTMLInputElement>('input[type="datetime-local"]')

    for (const [label, expected] of [
      ['payment.oneMonth', '2026-02-28T12:34'],
      ['payment.oneYear', '2027-01-31T12:34'],
    ]) {
      const button = wrapper.findAll('button').find((candidate) => candidate.text() === label)!
      expect(button.attributes('type')).toBe('button')
      await button.trigger('click')
      expect(input.element.value).toBe(expected)
      expect(createAccountMock).not.toHaveBeenCalled()
    }

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]?.expires_at).toBe(new Date('2027-01-31T12:34:00').getTime() / 1000)
    wrapper.unmount()
  })

  it('allows a manually entered expiry to override a preset before account creation', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('custom expiry account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await selectButtonByText(wrapper, 'payment.oneMonth')
    await wrapper.get('input[type="datetime-local"]').setValue('2030-04-15T09:20')

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]?.expires_at).toBe(new Date('2030-04-15T09:20:00').getTime() / 1000)
    wrapper.unmount()
  })

  it('hides only the redundant account toggle when every selected group enables tier pricing', async () => {
    authIsSimpleMode.value = false
    const wrapper = mountModal([
      { id: 1, long_context_pricing_enabled: true },
      { id: 2, long_context_pricing_enabled: true },
    ])

    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="select-pricing-groups"]').trigger('click')

    expect(wrapper.find('[data-testid="openai-long-context-billing-toggle"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="create-openai-ws-mode"]').exists()).toBe(true)
  })

  it('keeps the account toggle when any selected group disables tier pricing', async () => {
    authIsSimpleMode.value = false
    const wrapper = mountModal([
      { id: 1, long_context_pricing_enabled: true },
      { id: 2, long_context_pricing_enabled: false },
    ])

    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="select-pricing-groups"]').trigger('click')

    expect(wrapper.find('[data-testid="openai-long-context-billing-toggle"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="create-openai-ws-mode"]').exists()).toBe(true)
  })

  it('persists Copilot SDK mode for an API key account', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('copilot sidecar')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sidecar-key')
    await wrapper.get('[data-testid="copilot-sdk-toggle"]').setValue(true)
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]?.extra?.openai_copilot_sdk).toBe(true)
  })

  it('sends false explicitly for normal OpenAI account creation by default', async () => {
    await submitApiKeyAccount('openai')

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBe(false)
  })

  it('omits the upstream request id header from extra when left empty', async () => {
    await submitApiKeyAccount('openai')

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra).not.toHaveProperty('upstream_request_id_header')
  })

  it('sends the trimmed upstream request id header in extra when filled', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('openai account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('  X-Oneapi-Request-Id  ')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra?.upstream_request_id_header).toBe('X-Oneapi-Request-Id')
  })

  it('omits images_url_to_b64_json from extra by default', async () => {
    await submitApiKeyAccount('openai')

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra).not.toHaveProperty('images_url_to_b64_json')
  })

  it('sends images_url_to_b64_json in extra when the toggle is enabled', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('openai account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="openai-images-url-to-b64-json-toggle"]').trigger('click')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra?.images_url_to_b64_json).toBe(true)
  })

  it('omits image size tiers by default and sends restricted tiers when set', async () => {
    await submitApiKeyAccount('openai')
    expect(createAccountMock.mock.calls[0]?.[0]?.extra).not.toHaveProperty('openai_image_size_tiers')

    createAccountMock.mockClear()
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('openai account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="openai-image-size-tier-1K"]').setValue(false)
    await wrapper.get('[data-testid="openai-image-size-tier-2K"]').setValue(false)
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra?.openai_image_size_tiers).toEqual(['4K'])
  })

  it('persists upstream model metadata after creating an account from preview', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('OpenCode account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="model-whitelist-selector"]').trigger('click')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledOnce()
    expect(syncUpstreamModelsMock).toHaveBeenCalledWith(42)
  })

  it('includes the current concrete model mapping in preview credentials', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="model-whitelist-selector"]').trigger('click')
    await flushPromises()

    expect(wrapper.getComponent(ModelWhitelistSelectorStub).props('syncCredentials')).toMatchObject({
      model_mapping: { 'public-glm': 'public-glm' }
    })
  })

  it('runs formal capability sync after creating an account with explicit mappings', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Mapped account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await selectButtonByText(wrapper, 'admin.accounts.modelMapping')
    await selectButtonByText(wrapper, 'admin.accounts.addMapping')
    await wrapper.get('input[placeholder="admin.accounts.requestModel"]').setValue('public-glm')
    await wrapper.get('input[placeholder="admin.accounts.actualModel"]').setValue('glm-5.3')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock.mock.calls[0]?.[0]?.credentials?.model_mapping).toEqual({
      'public-glm': 'glm-5.3'
    })
    expect(syncUpstreamModelsMock).toHaveBeenCalledWith(42)
  })

  it('warns when post-create capability metadata remains incomplete', async () => {
    syncUpstreamModelsMock.mockResolvedValue({
      models: ['x-preview-f-free'],
      warnings: [{ code: 'upstream_model_metadata_incomplete', message: 'metadata incomplete' }],
    })
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('OpenCode account')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
    await wrapper.get('[data-testid="model-whitelist-selector"]').trigger('click')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(showWarningMock).toHaveBeenCalledWith(
      'admin.accounts.syncUpstreamModelsMetadataIncomplete'
    )
  })

  // namespace 摊平是仅 OAuth 的兼容开关：API Key 走 chat completions 回退桥时由桥自行摊平
  it('shows the Codex namespace flatten toggle only for OpenAI OAuth accounts', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')

    expect(wrapper.find('[data-testid="create-openai-flatten-namespaces-toggle"]').exists()).toBe(
      true
    )

    await selectButtonByText(wrapper, 'API Key')
    expect(wrapper.find('[data-testid="create-openai-flatten-namespaces-toggle"]').exists()).toBe(
      false
    )
  })

  it('shows the Codex request compression toggle only for OpenAI OAuth accounts', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')

    expect(wrapper.find('[data-testid="create-codex-request-compression-toggle"]').exists()).toBe(
      true
    )

    await selectButtonByText(wrapper, 'API Key')
    expect(wrapper.find('[data-testid="create-codex-request-compression-toggle"]').exists()).toBe(
      false
    )
  })

  it('sends Codex request compression only after the toggle is enabled', async () => {
    const untouched = await openCodexImportStep()
    await untouched.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra).not.toHaveProperty(
      'codex_request_compression'
    )

    importCodexSessionMock.mockClear()
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="create-codex-request-compression-toggle"]').trigger('click')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Codex import')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()

    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra?.codex_request_compression).toBe(true)
  })

  it('enables upstream billing probes by default for new OpenAI API key accounts', async () => {
    await submitApiKeyAccount('openai')

    expect(createAccountMock.mock.calls[0]?.[0]?.upstream_billing_probe_enabled).toBe(true)
  })

  it('waits for the initial upstream billing probe before refreshing the account list', async () => {
    let resolveProbe: (() => void) | undefined
    probeUpstreamBillingMock.mockImplementationOnce(
      () => new Promise<void>((resolve) => {
        resolveProbe = resolve
      })
    )

    const wrapper = await submitApiKeyAccount('openai')

    expect(probeUpstreamBillingMock).toHaveBeenCalledWith(42)
    expect(wrapper.emitted('created')).toBeUndefined()

    resolveProbe?.()
    await flushPromises()

    expect(wrapper.emitted('created')).toHaveLength(1)
  })

  it('sends an explicit disabled state when the create toggle is turned off', async () => {
    await submitApiKeyAccount('openai', false, true)

    expect(createAccountMock.mock.calls[0]?.[0]?.upstream_billing_probe_enabled).toBe(false)
    expect(probeUpstreamBillingMock).not.toHaveBeenCalled()
  })

  describe('account scheduling threshold override', () => {
    const toggleSelector = '[data-testid="create-account-scheduling-threshold"]'
    const enabledSelector = '[data-testid="create-account-scheduling-threshold-enabled"]'
    const valueSelector = '[data-testid="create-account-scheduling-threshold-value"]'

    it('is hidden for OAuth-based creation, which never writes the threshold', async () => {
      const wrapper = mountModal()
      await selectButtonByText(wrapper, 'OpenAI')
      expect(wrapper.find(toggleSelector).exists()).toBe(false)

      await selectButtonByText(wrapper, 'API Key')
      expect(wrapper.find(toggleSelector).exists()).toBe(true)
      expect(wrapper.getComponent(NewFeatureBadge).props('noticeId')).toBe(NEW_FEATURE_NOTICES.accountSchedulingThresholds)
    })

    it('writes the threshold into credentials for API key accounts', async () => {
      const wrapper = mountModal()
      await selectButtonByText(wrapper, 'OpenAI')
      await selectButtonByText(wrapper, 'API Key')
      await wrapper.get(enabledSelector).setValue(true)
      await wrapper.get(valueSelector).setValue(80)
      await wrapper.get('form#create-account-form input[type="text"]').setValue('threshold account')
      await wrapper.get('form#create-account-form input[type="password"]').setValue('test-api-key')
      await wrapper.get('form#create-account-form').trigger('submit.prevent')
      await flushPromises()

      expect(createAccountMock).toHaveBeenCalledTimes(1)
      expect(createAccountMock.mock.calls[0]?.[0]?.credentials?.account_scheduling_threshold).toBe(80)
    })

    it('does not carry the previous value over to the next created account', async () => {
      const wrapper = mountModal()
      await selectButtonByText(wrapper, 'OpenAI')
      await selectButtonByText(wrapper, 'API Key')
      await wrapper.get(enabledSelector).setValue(true)
      await wrapper.get(valueSelector).setValue(80)

      await wrapper.setProps({ show: false })
      await wrapper.setProps({ show: true })
      await selectButtonByText(wrapper, 'OpenAI')
      await selectButtonByText(wrapper, 'API Key')

      expect((wrapper.get(enabledSelector).element as HTMLInputElement).checked).toBe(false)
      await wrapper.get(enabledSelector).setValue(true)
      expect((wrapper.get(valueSelector).element as HTMLInputElement).value).toBe('100')
    })
  })

  it('submits OpenCode Zen default protocol rules with adaptive endpoints', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenCode')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('oc')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-opencode-zen')

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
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
        { pattern: 'qwen3.8-max', protocol: 'chat_completions' },
        { pattern: 'qwen*', protocol: 'anthropic' }
      ]
    })
  })

  it('submits OpenCode GO endpoints after switching account type', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenCode')
    await selectButtonByText(wrapper, 'admin.accounts.opencodeGo.accountMode.go')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('oc-go')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-opencode-go')

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
      account_mode: 'go',
      api_protocol: 'adaptive',
      base_url: 'https://opencode.ai/zen/go/v1',
      api_base_urls: {
        chat_completions: 'https://opencode.ai/zen/go/v1',
        anthropic: 'https://opencode.ai/zen/go',
        responses: 'https://opencode.ai/zen/go/v1'
      },
      protocol_rules: [
        { pattern: 'grok-*', protocol: 'responses' },
        { pattern: 'gpt-*', protocol: 'responses' },
        { pattern: 'muse-spark-*', protocol: 'responses' },
        { pattern: 'minimax-*', protocol: 'anthropic' },
        { pattern: 'qwen*', protocol: 'anthropic' }
      ]
    })
  })

  describe('providers using the generic form', () => {
    const serverOnlyProviders = {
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
                  anthropic: 'https://api.acme-router.example/provider',
                },
                protocol_rules: [{ pattern: 'claude-*', protocol: 'anthropic' }],
              },
              {
                mode: 'team',
                base_urls: {
                  chat_completions: 'https://team.acme-router.example/provider/v1',
                  anthropic: 'https://team.acme-router.example/provider',
                },
                protocol_rules: [{ pattern: 'sonnet-*', protocol: 'anthropic' }],
              },
            ],
          },
        },
        {
          id: 'acme_chat',
          display_name: 'Acme Chat',
          gateway: 'openai',
          cn_provider: false,
          multi_protocol: {
            default_mode: 'pass',
            routing: 'by_inbound',
            modes: [{ mode: 'pass', base_urls: { chat_completions: 'https://api.acme-chat.example/v1' } }],
          },
        },
      ],
      composite_precedence: [...BUILTIN_PLATFORM_CATALOG.composite_precedence, 'acme_router', 'acme_chat'],
    }

    beforeEach(() => {
      setPlatformCatalog(serverOnlyProviders)
    })

    afterEach(() => {
      resetPlatformCatalog()
    })

    it('creates a by-model provider account from its profile defaults', async () => {
      const wrapper = mountModal()
      await wrapper.get('[data-testid="platform-button-acme_router"]').trigger('click')
      await wrapper.get('form#create-account-form input[type="text"]').setValue('cc')
      await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-cc')

      await wrapper.get('form#create-account-form').trigger('submit.prevent')
      await flushPromises()

      expect(createAccountMock).toHaveBeenCalledTimes(1)
      const payload = createAccountMock.mock.calls[0]?.[0]
      expect(payload?.platform).toBe('acme_router')
      expect(payload?.type).toBe('apikey')
      expect(payload?.credentials).toMatchObject({
        api_key: 'sk-cc',
        account_mode: 'standard',
        api_protocol: 'adaptive',
        base_url: 'https://api.acme-router.example/provider/v1',
        api_base_urls: {
          chat_completions: 'https://api.acme-router.example/provider/v1',
          anthropic: 'https://api.acme-router.example/provider',
        },
        protocol_rules: [{ pattern: 'claude-*', protocol: 'anthropic' }],
      })
      // 该供应商没有原生 Responses 端点，不下发 responses 基址。
      expect(payload?.credentials?.api_base_urls).not.toHaveProperty('responses')
      // 没有内置模型列表时不预填白名单，新账号不限制模型。
      expect(payload?.credentials).not.toHaveProperty('model_mapping')
    })

    it('switches endpoints and default rules with the provider mode', async () => {
      const wrapper = mountModal()
      await wrapper.get('[data-testid="platform-button-acme_router"]').trigger('click')
      await wrapper.get('[data-testid="generic-account-mode"]').findAll('button')[1].trigger('click')
      await wrapper.get('form#create-account-form input[type="text"]').setValue('cc-team')
      await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-cc')

      await wrapper.get('form#create-account-form').trigger('submit.prevent')
      await flushPromises()

      expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
        account_mode: 'team',
        base_url: 'https://team.acme-router.example/provider/v1',
        api_base_urls: {
          chat_completions: 'https://team.acme-router.example/provider/v1',
          anthropic: 'https://team.acme-router.example/provider',
        },
        protocol_rules: [{ pattern: 'sonnet-*', protocol: 'anthropic' }],
      })
    })

    it('creates a by-inbound provider account without protocol rules', async () => {
      const wrapper = mountModal()
      await wrapper.get('[data-testid="platform-button-acme_chat"]').trigger('click')
      // 单一接入模式时不显示模式选择。
      expect(wrapper.find('[data-testid="generic-account-mode"]').exists()).toBe(false)
      await wrapper.get('form#create-account-form input[type="text"]').setValue('acme-chat')
      await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-acme-chat')

      await wrapper.get('form#create-account-form').trigger('submit.prevent')
      await flushPromises()

      const credentials = createAccountMock.mock.calls[0]?.[0]?.credentials
      expect(credentials).toMatchObject({
        account_mode: 'pass',
        api_protocol: 'adaptive',
        base_url: 'https://api.acme-chat.example/v1',
        api_base_urls: { chat_completions: 'https://api.acme-chat.example/v1' },
      })
      expect(credentials).not.toHaveProperty('protocol_rules')
    })

    it('falls back to the Kimi default mode after a server-only provider', async () => {
      const wrapper = mountModal()
      await wrapper.get('[data-testid="platform-button-acme_router"]').trigger('click')
      await selectButtonByText(wrapper, 'Kimi')
      await wrapper.get('form#create-account-form input[type="text"]').setValue('kimi')
      await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-kimi')

      await wrapper.get('form#create-account-form').trigger('submit.prevent')
      await flushPromises()

      expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
        account_mode: 'payg',
        base_url: 'https://api.moonshot.cn/v1',
      })
      expect(createAccountMock.mock.calls[0]?.[0]?.credentials).not.toHaveProperty('protocol_rules')
    })
  })

  it('groups the aggregators on their own row below the CN providers', () => {
    const wrapper = mountModal()
    const labels = (testid: string) =>
      wrapper.get(`[data-testid="${testid}"]`).findAll('button').map(button => button.text().trim())
    expect(labels('platform-row-cn')).toEqual(['Kimi', 'Zhipu GLM', 'DeepSeek', 'MiniMax'])
    expect(labels('platform-row-aggregators')).toEqual(['OpenCode', 'Command Code', 'Cline', 'Mistral', '千问 Qwen', 'MiMo', 'Doubao', 'Hunyuan', 'Ollama'])
  })

  it('creates a Cline account without an account type and with only the Chat Completions endpoint', async () => {
    const wrapper = mountModal()
    await wrapper.get('[data-testid="platform-button-cline"]').trigger('click')
    // 积分与 ClinePass 共用同一个 Key，按模型计费，不需要选择账号类型。
    expect(wrapper.find('[data-testid="generic-account-mode"]').exists()).toBe(false)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('cline')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-cline')

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    const payload = createAccountMock.mock.calls[0]?.[0]
    expect(payload?.platform).toBe('cline')
    expect(payload?.credentials).toMatchObject({
      account_mode: 'payg',
      api_protocol: 'adaptive',
      base_url: 'https://api.cline.bot/api/v1',
      api_base_urls: { chat_completions: 'https://api.cline.bot/api/v1' },
    })
    expect(payload?.credentials).not.toHaveProperty('protocol_rules')
    expect(payload?.credentials?.api_base_urls).not.toHaveProperty('responses')
    expect(payload?.credentials?.api_base_urls).not.toHaveProperty('anthropic')
  })

  it('creates Qwen with an independent platform and Chat Completions credentials', async () => {
    const wrapper = mountModal()
    await wrapper.get('[data-testid="platform-button-qwen"]').trigger('click')
    expect(wrapper.find('[data-testid="generic-account-mode"]').exists()).toBe(false)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Qwen fixture')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('fixture-qwen-key')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]).toMatchObject({
      platform: 'qwen', type: 'apikey',
      credentials: {
        api_key: 'fixture-qwen-key', account_mode: 'payg', api_protocol: 'adaptive',
        base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
        api_base_urls: { chat_completions: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
      },
    })
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials.api_base_urls).not.toHaveProperty('responses')
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).not.toHaveProperty('model_mapping')
  })

  it('creates Mistral through the catalog with API key and only its native Chat endpoint', async () => {
    const wrapper = mountModal()
    await wrapper.get('[data-testid="platform-button-mistral"]').trigger('click')
    expect(wrapper.get('[data-testid="platform-button-mistral"]').classes()).toContain('text-orange-600')
    expect(wrapper.find('button.border-orange-500').exists()).toBe(true)
    expect(wrapper.find('button.border-orange-500 .bg-orange-500').exists()).toBe(true)
    expect(wrapper.find('[data-testid="generic-account-mode"]').exists()).toBe(false)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Mistral')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('fixture-mistral-key')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]).toMatchObject({
      platform: 'mistral',
      type: 'apikey',
      credentials: {
        api_key: 'fixture-mistral-key',
        account_mode: 'payg',
        api_protocol: 'adaptive',
        base_url: 'https://api.mistral.ai/v1',
        api_base_urls: { chat_completions: 'https://api.mistral.ai/v1' },
      },
    })
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials.api_base_urls).toEqual({
      chat_completions: 'https://api.mistral.ai/v1',
    })
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials.model_mapping).toHaveProperty('zai-glm-5-3', 'zai-glm-5-3')
  })

  it('submits adaptive Kimi protocol endpoints', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Kimi')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Kimi adaptive')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-kimi')

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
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

  it('submits adaptive Kimi Coding Plan Responses endpoint', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Kimi')
    await selectButtonByText(wrapper, 'admin.accounts.cnProviders.accountMode.coding')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Kimi coding')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-kimi-coding')

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
      account_mode: 'coding',
      api_protocol: 'adaptive',
      base_url: 'https://api.kimi.com/coding/v1',
      api_base_urls: {
        chat_completions: 'https://api.kimi.com/coding/v1',
        anthropic: 'https://api.kimi.com/coding',
        responses: 'https://api.kimi.com/coding/v1'
      }
    })
  })

  it('submits adaptive MiniMax protocol endpoints', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'MiniMax')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('MiniMax adaptive')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-minimax')

    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
      account_mode: 'payg',
      api_protocol: 'adaptive',
      base_url: 'https://api.minimaxi.com/v1',
      api_base_urls: {
        chat_completions: 'https://api.minimaxi.com/v1',
        anthropic: 'https://api.minimaxi.com/anthropic',
        responses: 'https://api.minimaxi.com/v1'
      }
    })
  })

  it('uses the edited adaptive Chat endpoint when previewing upstream models', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Kimi')
    await wrapper
      .get('[data-testid="cn-adaptive-base-url-chat_completions"]')
      .setValue('https://relay.example.com/v1')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-relay')

    expect(wrapper.getComponent(ModelWhitelistSelectorStub).props('syncCredentials')).toMatchObject({
      platform: 'kimi',
      type: 'apikey',
      base_url: 'https://relay.example.com/v1',
      api_key: 'sk-relay'
    })
  })

  it('exposes Agent Identity in the OpenAI authorization methods', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('OpenAI account')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')

    const flow = wrapper.getComponent(OAuthAuthorizationFlowStub)
    expect(flow.props('showManualOption')).toBe(true)
    expect(flow.props('showCodexSessionImportOption')).toBe(true)
    expect(flow.props('showAgentIdentityOption')).toBe(true)
    expect(flow.props('showCodexPatOption')).toBe(true)
    expect(flow.props('initialInputMethod')).toBe('manual')
  })

  it.each([
    ['camelCase', { authMode: 'agentIdentity', agentIdentity: { agentRuntimeId: 'runtime' } }],
    ['nested identity without auth_mode', { agent_identity: { agent_runtime_id: 'runtime' } }],
  ])('accepts backend-compatible %s Agent Identity imports', async (_name, content) => {
    const wrapper = await openCodexImportStep()
    const flow = wrapper.getComponent(OAuthAuthorizationFlowStub)
    flow.vm.inputMethod = 'agent_identity'

    flow.vm.$emit('import-codex-session', JSON.stringify(content))
    await flushPromises()

    expect(importCodexSessionMock).toHaveBeenCalledTimes(1)
  })

  it('sends true explicitly when OpenAI long-context billing is enabled', async () => {
    await submitApiKeyAccount('openai', true)

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBe(true)
  })

  it('omits the OpenAI setting for non-OpenAI account creation', async () => {
    await submitApiKeyAccount('anthropic')

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBeUndefined()
    // 上游倍率探测已放宽到全部 API-key 平台：非 OpenAI 平台与 OpenAI 一致，默认开启。
    expect(createAccountMock.mock.calls[0]?.[0]?.upstream_billing_probe_enabled).toBe(true)
  })

  it('sends an explicit disabled state when the non-OpenAI create toggle is turned off', async () => {
    await submitApiKeyAccount('anthropic', false, true)

    expect(createAccountMock.mock.calls[0]?.[0]?.upstream_billing_probe_enabled).toBe(false)
  })

  it('preserves Antigravity account options for every refresh token imported', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Antigravity')
    await wrapper.get('[data-tour="account-form-name"]').setValue('Antigravity import')
    for (const option of ['mixedScheduling', 'allowOverages']) {
      const label = wrapper.findAll('label').find(label => label.text() === `admin.accounts.${option}`)
      if (!label) throw new Error(`Missing ${option} checkbox`)
      await label.get('input').setValue(true)
    }
    await wrapper.get('[data-testid="upstream-request-id-header"]').setValue('x-trace-id')
    await wrapper.get('#create-account-form').trigger('submit.prevent')
    await flushPromises()
    wrapper.getComponent(OAuthAuthorizationFlowStub).vm.$emit('validate-refresh-token', 'test-one\ntest-two')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(2)
    for (const [payload] of createAccountMock.mock.calls) {
      expect(payload.extra).toEqual({
        mixed_scheduling: true,
        allow_overages: true,
        upstream_request_id_header: 'x-trace-id',
      })
    }
    wrapper.unmount()
  })

  it('antigravity upstream 创建默认携带上游倍率探测开关', async () => {
    // antigravity upstream 走独立创建 helper，
    // 也必须与其余 API-key 平台一样默认开启探测并传递开关。
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Antigravity')
    await selectButtonByText(wrapper, 'admin.accounts.types.antigravityApikey')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('antigravity relay')
    const baseInput = wrapper
      .findAll('input')
      .find((candidate) => candidate.attributes('placeholder') === 'https://cloudcode-pa.googleapis.com')
    expect(baseInput).toBeDefined()
    await baseInput?.setValue('https://relay.example')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-upstream')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    const payload = createAccountMock.mock.calls[0]?.[0]
    expect(payload?.platform).toBe('antigravity')
    expect(payload?.type).toBe('apikey')
    expect(payload?.upstream_billing_probe_enabled).toBe(true)
    // 创建成功后前端立即发起一次首探（与其他 apikey 平台一致）。
    expect(probeUpstreamBillingMock).toHaveBeenCalledWith(42)
  })

  it('leaves Codex session import billing ownership to the backend', async () => {
    const wrapper = await openCodexImportStep()
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()

    expect(importCodexSessionMock).toHaveBeenCalledTimes(1)
    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBeUndefined()
  })

  it('leaves Codex PAT import billing ownership to the backend', async () => {
    const wrapper = await openCodexImportStep()
    await wrapper.get('[data-testid="import-codex-pat"]').trigger('click')
    await flushPromises()

    expect(createOpenAICodexPATMock).toHaveBeenCalledTimes(1)
    expect(createOpenAICodexPATMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBeUndefined()
  })

  it('sends explicit true for Codex session import after the toggle is enabled', async () => {
    const wrapper = await openCodexImportStep(1)
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()

    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBe(true)
  })

  it('sends explicit false for Codex session import after the toggle is changed back', async () => {
    const wrapper = await openCodexImportStep(2)
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()

    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBe(false)
  })

  it('sends explicit true for Codex PAT import after the toggle is enabled', async () => {
    const wrapper = await openCodexImportStep(1)
    await wrapper.get('[data-testid="import-codex-pat"]').trigger('click')
    await flushPromises()

    expect(createOpenAICodexPATMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBe(true)
  })

  it('sends explicit false for Codex PAT import after the toggle is changed back', async () => {
    const wrapper = await openCodexImportStep(2)
    await wrapper.get('[data-testid="import-codex-pat"]').trigger('click')
    await flushPromises()

    expect(createOpenAICodexPATMock.mock.calls[0]?.[0]?.extra?.openai_long_context_billing_enabled).toBe(false)
  })

  it('keeps BPS off by default and excludes it from API Key creation', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    expect(wrapper.get('[data-testid="create-excel-bps-toggle"]').attributes('aria-checked')).toBe('false')
    await selectButtonByText(wrapper, 'API Key')
    expect(wrapper.find('[data-testid="create-excel-bps-toggle"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('sends BPS model scope and suboptions for a refresh-token account', async () => {
    const wrapper = mountModal([{ id: 7, name: 'OpenAI paid', platform: 'openai' }] as any)
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="create-excel-bps-toggle"]').trigger('click')
    await wrapper.get('[data-testid="create-excel-bps-all-models"]').setValue(false)
    await wrapper.get('[data-testid="create-excel-bps-ignore-images"]').setValue(true)
    await wrapper.get('[data-testid="create-excel-bps-cache-creation-as-input"]').setValue(true)
    await wrapper.get('[data-testid="create-excel-bps-auto-move-on-403"]').setValue(true)
    await wrapper.get('[data-testid="create-excel-bps-target-group"]').setValue('7')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('BPS RT')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    wrapper.getComponent(OAuthAuthorizationFlowStub).vm.$emit('validate-refresh-token', 'rt-1')
    await flushPromises()
    expect(createAccountMock.mock.calls[0]?.[0]?.extra).toMatchObject({
      openai_excel_bps: true,
      openai_excel_bps_models: ['gpt-6-astra'],
      openai_excel_bps_ignore_images: true,
      openai_excel_bps_cache_creation_as_input: true,
      openai_excel_bps_auto_move_on_403: true,
      openai_excel_bps_403_target_group_id: 7
    })
  })

  it('rejects a BPS 403 action without a target before starting an import', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="create-excel-bps-toggle"]').trigger('click')
    await wrapper.get('[data-testid="create-excel-bps-auto-move-on-403"]').setValue(true)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('No target')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    expect(wrapper.find('[data-testid="import-codex-session"]').exists()).toBe(false)
  })

  it('rejects a known Free refresh token when BPS is enabled', async () => {
    refreshOpenAITokenMock.mockResolvedValue({ access_token: 'free', refresh_token: 'rt', plan_type: 'free' })
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="create-excel-bps-toggle"]').trigger('click')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Free')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    wrapper.getComponent(OAuthAuthorizationFlowStub).vm.$emit('validate-refresh-token', 'rt-free')
    await flushPromises()
    expect(createAccountMock).not.toHaveBeenCalled()
  })

  it('sends explicit BPS choices to session import but omits them for PAT and Agent Identity', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await wrapper.get('[data-testid="create-excel-bps-toggle"]').trigger('click')
    await wrapper.get('[data-testid="create-excel-bps-ignore-encrypted-content"]').setValue(true)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('BPS import')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra).toMatchObject({
      openai_excel_bps: true,
      openai_excel_bps_ignore_encrypted_content: true
    })
    await wrapper.get('[data-testid="import-codex-pat"]').trigger('click')
    await flushPromises()
    expect(createOpenAICodexPATMock.mock.calls[0]?.[0]?.extra?.openai_excel_bps).toBeUndefined()
  })

  it('keeps import defaults when untouched and explicitly disables BPS after toggling off', async () => {
    const wrapper = await openCodexImportStep()
    await wrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra?.openai_excel_bps).toBeUndefined()
    const disabledWrapper = await openCodexImportStep(0, 2)
    await disabledWrapper.get('[data-testid="import-codex-session"]').trigger('click')
    await flushPromises()
    expect(importCodexSessionMock.mock.calls[1]?.[0]?.extra?.openai_excel_bps).toBe(false)
  })

  it.each(['agent_identity', 'codex_session'])('omits BPS for an Agent Identity import through %s', async inputMethod => {
    const wrapper = await openCodexImportStep(0, 1)
    const flow = wrapper.getComponent(OAuthAuthorizationFlowStub)
    flow.vm.inputMethod = inputMethod
    flow.vm.$emit('import-codex-session', JSON.stringify({ authMode: 'agentIdentity', agentIdentity: { agentRuntimeId: 'runtime' } }))
    await flushPromises()
    expect(importCodexSessionMock.mock.calls[0]?.[0]?.extra?.openai_excel_bps).toBeUndefined()
    wrapper.unmount()
  })
})

describe('CreateAccountModal Gemini quota source', () => {
  beforeEach(() => {
    authIsSimpleMode.value = true
    createAccountMock.mockReset().mockResolvedValue({ id: 42, platform: 'gemini', type: 'apikey' })
  })

  it.each(['us', 'eu'])('creates a Vertex account in %s with the displayed quota and explicit disabled dimensions', async (location) => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.vertexLabel')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Vertex quota fixture')
    const file = wrapper.get('input[type="file"]')
    Object.defineProperty(file.element, 'files', { configurable: true, value: [{ text: async () => JSON.stringify({ type: 'service_account', project_id: 'fixture', client_email: 'qa@example.invalid', private_key: 'fixture-only' }) }] })
    await file.trigger('change'); await flushPromises()
    const locationSelect = wrapper.findAll('select').find(select => select.find('option[value="us"]').exists())
    expect(locationSelect).toBeDefined()
    await locationSelect!.setValue(location)
    const card = wrapper.getComponent({ name: 'QuotaLimitCard' })
    card.vm.$emit('update:totalLimit', 120)
    card.vm.$emit('update:dailyLimit', 10)
    await wrapper.get('form#create-account-form').trigger('submit.prevent'); await flushPromises()
    expect(createAccountMock.mock.lastCall?.[0]).toMatchObject({ type: 'service_account', platform: 'gemini', credentials: { location }, extra: { quota_limit: 120, quota_daily_limit: 10, quota_weekly_limit: 0 } })
    wrapper.unmount()
  })

  it('only offers the AI Studio tier for the official base URL', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.gemini.accountType.apiKeyTitle')
    expect(wrapper.find('[data-testid="gemini-oauth-tier"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="gemini-apikey-note"]').exists()).toBe(true)
    await wrapper.get('[data-testid="gemini-apikey-tier"]').setValue('aistudio_paid')
    const baseUrlInput = wrapper.findAll('form#create-account-form input[type="text"]')
      .find(input => (input.element as HTMLInputElement).value === 'https://generativelanguage.googleapis.com')
    expect(baseUrlInput).toBeDefined()
    await baseUrlInput!.setValue('https://upstream.example.com')
    expect(wrapper.find('[data-testid="gemini-apikey-tier"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="gemini-apikey-note"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="gemini-oauth-tier"]').exists()).toBe(false)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Gemini relay')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('relay-key')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock).toHaveBeenCalledTimes(1)
    const credentials = createAccountMock.mock.calls[0]?.[0]?.credentials
    expect(credentials).toMatchObject({ base_url: 'https://upstream.example.com' })
    expect(credentials).not.toHaveProperty('tier_id')
    wrapper.unmount()
  })

  it('shows the OAuth tier fallback only on the OAuth form', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.gemini.accountType.oauthTitle')
    expect(wrapper.find('[data-testid="gemini-oauth-tier"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="gemini-apikey-note"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps the selected AI Studio tier for the official base URL', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.gemini.accountType.apiKeyTitle')
    await wrapper.get('[data-testid="gemini-apikey-tier"]').setValue('aistudio_paid')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('Gemini official')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('AQ.official-test-key')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()
    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
      base_url: 'https://generativelanguage.googleapis.com',
      tier_id: 'aistudio_paid'
    })
    wrapper.unmount()
  })
})

describe('CreateAccountModal gemini explicit cache upstream switch', () => {
  beforeEach(() => {
    authIsSimpleMode.value = true
    createAccountMock.mockReset().mockResolvedValue({ id: 43, platform: 'gemini', type: 'apikey' })
    probeUpstreamBillingMock.mockReset().mockResolvedValue({})
    syncUpstreamModelsMock.mockReset().mockResolvedValue({ models: [], metadata: {} })
  })

  it('only offers the switch for a custom base url and sends it on create', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.gemini.accountType.apiKeyTitle')
    expect(wrapper.find('[data-testid="explicit-cache-upstream-section"]').exists()).toBe(false)

    const baseUrlInput = wrapper
      .findAll('form#create-account-form input[type="text"]')
      .find((input) => (input.element as HTMLInputElement).value === 'https://generativelanguage.googleapis.com')
    expect(baseUrlInput).toBeDefined()
    await baseUrlInput!.setValue('https://upstream.example.com')
    expect(wrapper.find('[data-testid="explicit-cache-upstream-section"]').exists()).toBe(true)

    await wrapper.get('[data-testid="explicit-cache-upstream-toggle"]').trigger('click')
    await wrapper.get('[data-testid="explicit-cache-upstream-max-ttl"]').setValue('1800')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('gemini upstream gateway')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-upstream')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
      base_url: 'https://upstream.example.com',
      explicit_cache_upstream: true,
      explicit_cache_upstream_max_ttl_seconds: 1800
    })
  })

  it('only offers the AI Studio tier for the official base url', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.gemini.accountType.apiKeyTitle')
    expect(wrapper.find('[data-testid="gemini-oauth-tier"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="gemini-apikey-note"]').exists()).toBe(true)
    await wrapper.get('[data-testid="gemini-apikey-tier"]').setValue('aistudio_paid')

    const baseUrlInput = wrapper
      .findAll('form#create-account-form input[type="text"]')
      .find((input) => (input.element as HTMLInputElement).value === 'https://generativelanguage.googleapis.com')
    expect(baseUrlInput).toBeDefined()
    await baseUrlInput!.setValue('https://upstream.example.com')
    expect(wrapper.find('[data-testid="gemini-apikey-tier"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="gemini-apikey-note"]').exists()).toBe(false)

    await wrapper.get('form#create-account-form input[type="text"]').setValue('gemini relay')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-upstream')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    const credentials = createAccountMock.mock.calls[0]?.[0]?.credentials
    expect(credentials).toMatchObject({ base_url: 'https://upstream.example.com' })
    expect(credentials).not.toHaveProperty('tier_id')
  })

  it('shows the OAuth tier fallback only on the OAuth form', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.gemini.accountType.oauthTitle')
    expect(wrapper.find('[data-testid="gemini-oauth-tier"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="gemini-apikey-note"]').exists()).toBe(false)
  })

  it('keeps the selected AI Studio tier for the official base url', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.gemini.accountType.apiKeyTitle')
    await wrapper.get('[data-testid="gemini-apikey-tier"]').setValue('aistudio_paid')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('gemini official')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('AIza-official')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
      base_url: 'https://generativelanguage.googleapis.com',
      tier_id: 'aistudio_paid'
    })
  })
})

describe('CreateAccountModal Vertex API key auth', () => {
  beforeEach(() => {
    authIsSimpleMode.value = true
    createAccountMock.mockReset().mockResolvedValue({ id: 44, platform: 'gemini', type: 'service_account' })
    probeUpstreamBillingMock.mockReset().mockResolvedValue({})
    syncUpstreamModelsMock.mockReset().mockResolvedValue({ models: [], metadata: {} })
  })

  async function openGeminiVertexApiKeyForm() {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'Gemini')
    await selectButtonByText(wrapper, 'admin.accounts.vertexLabel')
    await wrapper.get('[data-testid="vertex-auth-mode-apikey"]').setValue(true)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('vertex api key account')
    await wrapper.get('[data-testid="vertex-api-key-input"]').setValue(' vertex-key ')
    return wrapper
  }

  it('creates a Gemini Vertex account with API key auth and no project for the express endpoint', async () => {
    const wrapper = await openGeminiVertexApiKeyForm()
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    const payload = createAccountMock.mock.calls[0]?.[0]
    expect(payload?.platform).toBe('gemini')
    expect(payload?.type).toBe('service_account')
    expect(payload?.credentials).toEqual({
      auth_mode: 'apikey',
      api_key: 'vertex-key',
      location: 'global',
      tier_id: 'vertex'
    })
  })

  it('sends the project id when an API key account targets a project endpoint', async () => {
    const wrapper = await openGeminiVertexApiKeyForm()
    await wrapper.get('[data-testid="vertex-api-key-project-id-input"]').setValue(' my-project ')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock.mock.calls[0]?.[0]?.credentials).toMatchObject({
      auth_mode: 'apikey',
      api_key: 'vertex-key',
      project_id: 'my-project',
      location: 'global'
    })
  })

  it('keeps Anthropic Vertex accounts on Service Account JSON only', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'admin.accounts.vertexLabel')
    expect(wrapper.find('[data-testid="vertex-auth-mode-apikey"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="vertex-api-key-input"]').exists()).toBe(false)
  })
})

describe('CreateAccountModal Ollama Cloud protocol and quota mode', () => {
  beforeEach(() => {
    createAccountMock.mockReset().mockResolvedValue({ id: 42, platform: 'ollama_cloud', type: 'apikey' })
  })

  afterEach(() => {
    vi.clearAllMocks()
  })

  async function selectOllamaCloudPlatform(wrapper: ReturnType<typeof mountModal>) {
    await selectButtonByText(wrapper, 'Ollama')
  }

  it('shows the protocol selector with adaptive defaults when Ollama Cloud is selected', async () => {
    const wrapper = mountModal()
    await selectOllamaCloudPlatform(wrapper)

    // 协议选择器出现且默认 adaptive（adaptive 区渲染三个原生端点输入框）
    expect(wrapper.findAll('button').some((b) => b.text().includes('admin.accounts.cnProviders.apiProtocol.adaptive'))).toBe(true)
    expect(wrapper.find('[data-testid="cn-adaptive-base-url-chat_completions"]').exists()).toBe(true)
    expect((wrapper.get('[data-testid="cn-adaptive-base-url-chat_completions"]').element as HTMLInputElement).value).toBe('https://ollama.com/v1')
    // anthropic 端点预设不带 /v1（/v1/v1 静默 404 坑）
    const anthropicUrl = (wrapper.get('[data-testid="cn-adaptive-base-url-anthropic"]').element as HTMLInputElement).value
    expect(anthropicUrl).toBe('https://ollama.com')
    expect(anthropicUrl.includes('/v1')).toBe(false)
    expect((wrapper.get('[data-testid="cn-adaptive-base-url-responses"]').element as HTMLInputElement).value).toBe('https://ollama.com/v1')
  })

  it('submits adaptive ollama_cloud credentials with api_protocol and api_base_urls', async () => {
    const wrapper = mountModal()
    await selectOllamaCloudPlatform(wrapper)
    await wrapper.get('form#create-account-form input[type="text"]').setValue('ollama cloud')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-ollama')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    const credentials = createAccountMock.mock.calls[0]?.[0]?.credentials
    expect(credentials).toMatchObject({
      account_mode: 'ollama_legacy',
      api_protocol: 'adaptive',
      base_url: 'https://ollama.com/v1',
      api_base_urls: {
        chat_completions: 'https://ollama.com/v1',
        anthropic: 'https://ollama.com',
        responses: 'https://ollama.com/v1'
      }
    })
    expect('monthly_credit_usd' in credentials).toBe(false)
    // 默认预填平台已定价模型白名单，对齐后端 validateOllamaCloudAccountModelPricingGate 门禁
    expect(credentials?.model_mapping).toBeDefined()
    expect(Object.keys(credentials?.model_mapping as Record<string, string>).length).toBeGreaterThan(0)
  })

  it('prefills the locked anthropic protocol endpoint without the /v1 suffix', async () => {
    const wrapper = mountModal()
    await selectOllamaCloudPlatform(wrapper)
    await selectButtonByText(wrapper, 'admin.accounts.cnProviders.apiProtocol.anthropic')

    const baseUrlInput = wrapper
      .findAll('form#create-account-form input[type="text"]')
      .map((input) => input.element as HTMLInputElement)
      .find((input) => input.value.startsWith('https://ollama.com'))
    expect(baseUrlInput).toBeDefined()
    expect(baseUrlInput?.value).toBe('https://ollama.com')
    expect(baseUrlInput?.value.includes('/v1')).toBe(false)
  })

  it('submits ollama_credits mode with the monthly credit amount', async () => {
    const wrapper = mountModal()
    await selectOllamaCloudPlatform(wrapper)
    await selectButtonByText(wrapper, 'admin.accounts.ollamaCloud.accountMode.credits')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('ollama credits')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-ollama')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    const credentials = createAccountMock.mock.calls[0]?.[0]?.credentials
    expect(credentials).toMatchObject({
      account_mode: 'ollama_credits',
      api_protocol: 'adaptive',
      monthly_credit_usd: 60
    })
  })

  it('rejects ollama_credits mode without a positive monthly credit', async () => {
    const wrapper = mountModal()
    await selectOllamaCloudPlatform(wrapper)
    await selectButtonByText(wrapper, 'admin.accounts.ollamaCloud.accountMode.credits')
    await wrapper.get('[data-testid="ollama-monthly-credit-usd"]').setValue('0')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('ollama credits')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-ollama')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).not.toHaveBeenCalled()
  })

  it('applies the 300 USD quick preset to the monthly credit input', async () => {
    const wrapper = mountModal()
    await selectOllamaCloudPlatform(wrapper)
    await selectButtonByText(wrapper, 'admin.accounts.ollamaCloud.accountMode.credits')
    await wrapper.get('[data-testid="ollama-credit-preset-300"]').trigger('click')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('ollama credits 300')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-ollama')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    const credentials = createAccountMock.mock.calls[0]?.[0]?.credentials
    expect(credentials).toMatchObject({
      account_mode: 'ollama_credits',
      monthly_credit_usd: 300
    })
  })

  it('submits a locked protocol with the legacy mode and no credit field', async () => {
    const wrapper = mountModal()
    await selectOllamaCloudPlatform(wrapper)
    await selectButtonByText(wrapper, 'admin.accounts.cnProviders.apiProtocol.chatCompletions')
    await wrapper.get('form#create-account-form input[type="text"]').setValue('ollama cc')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-ollama')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    const credentials = createAccountMock.mock.calls[0]?.[0]?.credentials
    expect(credentials).toMatchObject({
      account_mode: 'ollama_legacy',
      api_protocol: 'chat_completions',
      base_url: 'https://ollama.com/v1'
    })
    expect('monthly_credit_usd' in credentials).toBe(false)
    expect('api_base_urls' in credentials).toBe(false)
  })
})

describe('CreateAccountModal OpenAI ignore default service_tier downgrade', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    createAccountMock.mockResolvedValue({ id: 1 })
  })

  it('defaults OpenAI API key default-tier downgrade override to off and omits it from extra', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')

    const toggle = wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]')
    expect(toggle.attributes('disabled')).toBeDefined()
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-custom-base-url-hint"]').exists()
    ).toBe(false)

    await wrapper.get('form#create-account-form input[type="text"]').setValue('Official OpenAI')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-official')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra).not.toHaveProperty(
      'openai_ignore_default_service_tier_downgrade'
    )
  })

  it('shows custom Base URL hint and submits openai_ignore_default_service_tier_downgrade when enabled', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')

    await wrapper.get('input[placeholder="https://api.openai.com"]').setValue('http://127.0.0.1:8080/v1')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-custom-base-url-hint"]').exists()
    ).toBe(true)

    const toggle = wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]')
    await toggle.trigger('click')
    expect(toggle.attributes('aria-checked')).toBe('true')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-custom-base-url-hint"]').exists()
    ).toBe(false)

    await wrapper.get('form#create-account-form input[type="text"]').setValue('Codex Relay')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-relay')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(
      createAccountMock.mock.calls[0]?.[0]?.extra?.openai_ignore_default_service_tier_downgrade
    ).toBe(true)
  })

  it('hides default-tier downgrade override for OpenAI OAuth and non-OpenAI platforms and resets on platform switch', async () => {
    const anthropicWrapper = mountModal()
    expect(
      anthropicWrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').exists()
    ).toBe(false)
    anthropicWrapper.unmount()

    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').exists()
    ).toBe(false)

    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('input[placeholder="https://api.openai.com"]').setValue('https://relay.example/v1')
    await wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').trigger('click')
    expect(
      wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').attributes('aria-checked')
    ).toBe('true')

    await selectButtonByText(wrapper, 'Kimi')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').exists()
    ).toBe(false)

    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    expect(
      wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').attributes('aria-checked')
    ).toBe('false')
  })

  it('resets and omits default-tier downgrade override when switching from OpenAI API Key to OAuth', async () => {
    const wrapper = mountModal()
    await selectButtonByText(wrapper, 'OpenAI')
    await selectButtonByText(wrapper, 'API Key')
    await wrapper.get('input[placeholder="https://api.openai.com"]').setValue('https://relay.example/v1')
    await wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').trigger('click')
    expect(
      wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').attributes('aria-checked')
    ).toBe('true')

    await selectButtonByText(wrapper, 'OAuth')
    expect(
      wrapper.find('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').exists()
    ).toBe(false)

    await selectButtonByText(wrapper, 'API Key')
    expect(
      wrapper.get('[data-testid="openai-ignore-default-service-tier-downgrade-toggle"]').attributes('aria-checked')
    ).toBe('false')

    await wrapper.get('form#create-account-form input[type="text"]').setValue('Reset Check')
    await wrapper.get('form#create-account-form input[type="password"]').setValue('sk-reset')
    await wrapper.get('form#create-account-form').trigger('submit.prevent')
    await flushPromises()

    expect(createAccountMock).toHaveBeenCalledTimes(1)
    expect(createAccountMock.mock.calls[0]?.[0]?.extra).not.toHaveProperty(
      'openai_ignore_default_service_tier_downgrade'
    )
  })
})
