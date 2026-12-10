import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SharedAccountDialog from '../SharedAccountDialog.vue'
import SharedAccountImportDialog from '../SharedAccountImportDialog.vue'
import SharedCredentialsForm from '../SharedCredentialsForm.vue'
import ExcelBPSOptionsFields from '@/components/account/ExcelBPSOptionsFields.vue'
import PrismBrowserOptionsFields from '@/components/account/PrismBrowserOptionsFields.vue'
import type { SharedAccount, SharedConfig, SharedImportDefaults } from '@/api/sharedPool'
import { defaultExcelBPSOptions, type ExcelBPSOptions } from '@/utils/excelBPSOptions'
import { defaultCostGuardConfig } from '@/utils/upstreamCostGuard'
import type { CostGuardConfig } from '@/api/admin/costGuard'

const { create, update, importAccounts } = vi.hoisted(() => ({ create: vi.fn(), update: vi.fn(), importAccounts: vi.fn() }))
vi.mock('@/api/sharedPool', () => ({ sharedPoolAPI: { create, update, importAccounts } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showWarning: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin', () => ({ adminAPI: { grok: { getCapabilities: vi.fn() } } }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copied: false, copyToClipboard: vi.fn() }) }))
vi.mock('@/components/account/ModelWhitelistSelector.vue', () => ({ default: { props: ['modelValue'], emits: ['update:modelValue'], template: '<div />' } }))

type GlobalDefaults = { upstream_cost_guard?: CostGuardConfig; openai_chat_session_id?: boolean; account_scheduling_threshold?: number | null; protection_enabled: boolean; codex_ticket_enabled: boolean; excel_bps_enabled: boolean; excel_bps_options: ExcelBPSOptions; prism_browser_enabled?: boolean; prism_browser_models?: string[] }
const configured: GlobalDefaults = {
  protection_enabled: false, codex_ticket_enabled: false, excel_bps_enabled: true,
  excel_bps_options: {
    ...defaultExcelBPSOptions(), models: ['gpt-6-astra'], auto_disable_on_403: true,
    cache_creation_as_input: true, ignore_images: true, ignore_encrypted_content: true,
    omit_unsupported_tools: true
  }
}
const editableConfigured = {
  protection_enabled: configured.protection_enabled, excel_bps_enabled: configured.excel_bps_enabled,
  excel_bps_options: configured.excel_bps_options
}
function config(importDefaults?: GlobalDefaults): SharedConfig & { import_defaults?: GlobalDefaults } {
  return { platforms: ['openai', 'anthropic'], max_concurrency: 9, platform_rate_bps: 2000, proxy_rate_bps: 100, settlement_multiplier: 1, import_defaults: importDefaults }
}
const stubs = { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' }, SharedCredentialsForm: true, SharedRevenueSplit: true }
const wrappers: Array<{ unmount: () => void }> = []
function creation(importDefaults?: GlobalDefaults, account?: SharedAccount) {
  const wrapper = mount(SharedAccountDialog, { props: { show: true, config: config(importDefaults), account }, global: { stubs } })
  wrappers.push(wrapper)
  return wrapper
}
function importing(importDefaults?: GlobalDefaults, initialDefaults?: SharedImportDefaults) {
  const wrapper = mount(SharedAccountImportDialog, { props: { show: true, config: config(importDefaults), initialDefaults }, global: { stubs } })
  wrappers.push(wrapper)
  return wrapper
}
async function saveCreation(wrapper: ReturnType<typeof creation>, planType = 'plus') {
  wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token', plan_type: planType })
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  return create.mock.lastCall?.[0]
}
async function saveImport(wrapper: ReturnType<typeof importing>) {
  await wrapper.get('textarea').setValue('[{"platform":"openai","type":"oauth"}]')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  return importAccounts.mock.lastCall?.[0].defaults
}

describe('shared account global import defaults', () => {
  it('inherits Codex compression and keeps an explicit false when importing or editing', async () => {
    const seeded = { ...configured, codex_request_compression: true }
    expect(await saveCreation(creation(seeded))).toHaveProperty('codex_request_compression', true)
    const importer = importing(seeded)
    await importer.get('[data-testid="shared-codex-compression"]').setValue(false)
    expect(await saveImport(importer)).toHaveProperty('codex_request_compression', false)
    const wrapper = creation(seeded)
    await wrapper.get('[data-account-type="apikey"]').trigger('click')
    expect(wrapper.find('[data-testid="shared-codex-compression"]').exists()).toBe(false)
  })
  it('keeps guard disabled and omitted unless configured, and protects edited settings with the original revision', async () => {
    const wrapper = creation()
    expect(await saveCreation(wrapper)).not.toHaveProperty('upstream_cost_guard')
    const guard = { ...defaultCostGuardConfig(), enabled: true, max_rate_multiplier: 2 }
    const seeded = creation({ ...configured, upstream_cost_guard: guard })
    expect(await saveCreation(seeded)).toHaveProperty('upstream_cost_guard', guard)
    const importer = importing({ ...configured, upstream_cost_guard: guard })
    expect(await saveImport(importer)).toHaveProperty('upstream_cost_guard', guard)
    const account = { id: 7, name: 'Existing', platform: 'openai', type: 'apikey', concurrency: 1, enabled: true,
      protection_enabled: true, upstream_cost_guard: guard, upstream_cost_guard_revision: 'account-version-1' } as SharedAccount
    const edit = creation(configured, account)
    await edit.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('upstream_cost_guard')
    await edit.get('[data-testid="cost-guard-config-rate"]').setValue('3')
    await edit.setProps({ account: { ...account, upstream_cost_guard_revision: 'newer-account-version' } })
    await edit.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toMatchObject({ upstream_cost_guard: { ...guard, max_rate_multiplier: 3 }, upstream_cost_guard_revision: 'account-version-1' })
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('upstream_cost_guard_state')
  })
  it('rejects invalid shared guard values before any write', async () => {
    const wrapper = creation()
    await wrapper.get('[data-testid="cost-guard-config-enable"]').setValue(true)
    await wrapper.get('[data-testid="cost-guard-config-rate"]').setValue('0')
    await saveCreation(wrapper)
    expect(create).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.accounts.costGuard.invalid')
  })
  it('keeps session IDs disabled by default and round-trips explicit API-key choices without changing OAuth settings', async () => {
    const wrapper = creation({ ...configured, openai_chat_session_id: true })
    expect(wrapper.find('[data-testid="model-chat-session-id"]').exists()).toBe(false)
    expect(await saveCreation(wrapper)).not.toHaveProperty('openai_chat_session_id')
    await wrapper.get('[data-account-type="apikey"]').trigger('click')
    expect((wrapper.get('[data-testid="model-chat-session-id"]').element as HTMLSelectElement).value).toBe('enabled')
    await wrapper.get('[data-testid="model-chat-session-id"]').setValue('disabled')
    expect(await saveCreation(wrapper)).toHaveProperty('openai_chat_session_id', false)
    const importer = importing({ ...configured, openai_chat_session_id: true }, { concurrency: 1, enabled: true, protection_enabled: true, openai_chat_session_id: false })
    expect(await saveImport(importer)).toHaveProperty('openai_chat_session_id', false)
    await importer.get('[data-testid="model-chat-session-id"]').setValue('preserve')
    expect(await saveImport(importer)).not.toHaveProperty('openai_chat_session_id')
    const account = { id: 7, name: 'Existing', platform: 'openai', type: 'apikey', concurrency: 1, enabled: true,
      protection_enabled: true, openai_chat_session_id: true } as SharedAccount
    const edit = creation(configured, account)
    await edit.get('[data-testid="model-chat-session-id"]').setValue('disabled')
    await edit.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toHaveProperty('openai_chat_session_id', false)
  })
  it('inherits thresholds for creation/import and preserves explicit clearing and unsupported platforms', async () => {
    const global = { ...configured, account_scheduling_threshold: 82 }
    const wrapper = creation(global)
    expect((wrapper.get('[data-testid="scheduling-threshold-value"]').element as HTMLInputElement).value).toBe('82')
    expect(await saveCreation(wrapper)).toMatchObject({ account_scheduling_threshold: 82 })
    const importer = importing(global)
    expect(await saveImport(importer)).toMatchObject({ account_scheduling_threshold: 82 })
    const cleared = importing(global, { concurrency: 1, enabled: true, protection_enabled: true, account_scheduling_threshold: null })
    expect(await saveImport(cleared)).toHaveProperty('account_scheduling_threshold', null)
    await cleared.get('[data-testid="scheduling-threshold-mode"]').setValue('preserve')
    expect(await saveImport(cleared)).not.toHaveProperty('account_scheduling_threshold')
    await wrapper.setProps({ config: { ...config(global), platforms: ['gemini'] } })
    await wrapper.get('[data-platform="gemini"]').trigger('click')
    expect(wrapper.find('[data-testid="scheduling-threshold-fields"]').exists()).toBe(false)
    expect(await saveCreation(wrapper)).not.toHaveProperty('account_scheduling_threshold')
  })

  it('sends a shared account threshold only after an edit, including clearing to the platform default', async () => {
    const account = { id: 7, name: 'Existing', platform: 'openai', type: 'oauth', concurrency: 4, enabled: false,
      protection_enabled: true, account_scheduling_threshold: 71 } as SharedAccount
    const wrapper = creation(configured, account)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('account_scheduling_threshold')
    await wrapper.get('[data-testid="scheduling-threshold-mode"]').setValue('system')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toHaveProperty('account_scheduling_threshold', null)
  })
  beforeEach(() => {
    vi.clearAllMocks()
    create.mockResolvedValue({})
    update.mockResolvedValue({})
    importAccounts.mockResolvedValue({ total: 1, created: 1, failed: 0, items: [], warnings: [] })
  })
  afterEach(() => { for (const wrapper of wrappers.splice(0)) wrapper.unmount() })

  it('creates and imports with an explicit Prism scope ahead of global defaults', async () => {
    const global = { ...configured, prism_browser_enabled: true, prism_browser_models: ['gpt-6.1-sol'] }
    const wrapper = creation(global)
    expect(wrapper.getComponent(PrismBrowserOptionsFields).props('modelValue')).toEqual({ models: ['gpt-6.1-sol'] })
    expect(await saveCreation(wrapper)).toMatchObject({ prism_browser_enabled: true, prism_browser_models: ['gpt-6.1-sol'] })
    const scoped = importing(global, { concurrency: 1, enabled: true, protection_enabled: true, prism_browser_enabled: true, prism_browser_models: [] })
    expect(await saveImport(scoped)).toMatchObject({ prism_browser_enabled: true, prism_browser_models: [] })
    const disabled = importing(global, { concurrency: 1, enabled: true, protection_enabled: true, prism_browser_enabled: false })
    expect(await saveImport(disabled)).toMatchObject({ prism_browser_enabled: false, prism_browser_models: [] })
  })

  it('edits Prism only after a local change and clears its scope when disabled', async () => {
    const account = { id: 7, name: 'Existing', platform: 'openai', type: 'oauth', concurrency: 4, enabled: false, protection_enabled: true,
      prism_browser_enabled: true, prism_browser_models: ['gpt-5.6-sol'] } as SharedAccount
    const wrapper = creation({ ...configured, prism_browser_enabled: true, prism_browser_models: ['gpt-6.1-sol'] }, account)
    expect(wrapper.getComponent(PrismBrowserOptionsFields).props('modelValue')).toEqual({ models: ['gpt-5.6-sol'] })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('prism_browser_enabled')
    await wrapper.get('[data-testid="shared-prism-model-gpt-6-luna"]').setValue(true)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toMatchObject({ prism_browser_enabled: true, prism_browser_models: ['gpt-5.6-sol', 'gpt-6-luna'] })
    await wrapper.get('#shared-prism').trigger('click')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toMatchObject({ prism_browser_enabled: false, prism_browser_models: [] })
  })

  it('omits Prism for API-key and other platform account creation', async () => {
    const wrapper = creation({ ...configured, prism_browser_enabled: true, prism_browser_models: ['gpt-6.1-sol'] })
    for (const selector of ['[data-account-type="apikey"]', '[data-platform="anthropic"]']) {
      await wrapper.get(selector).trigger('click')
      expect(wrapper.find('#shared-prism').exists()).toBe(false)
      const payload = await saveCreation(wrapper)
      expect(payload).not.toHaveProperty('prism_browser_enabled')
      expect(payload).not.toHaveProperty('prism_browser_models')
    }
  })

  it('seeds creation with only the approved global fields and retains shared rules', async () => {
    const wrapper = creation(configured)
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    expect(wrapper.getComponent(ExcelBPSOptionsFields).props('modelValue')).toEqual(configured.excel_bps_options)
    const payload = await saveCreation(wrapper)
    expect(payload).toMatchObject({ ...editableConfigured, enabled: true, dispatch_consent: true, concurrency: 1, proxy_url: '' })
    for (const key of ['codex_ticket_enabled', 'group_ids', 'priority', 'extra', 'daily_cooldown', 'proxy_id', 'proxy_mode']) expect(payload).not.toHaveProperty(key)
  })

  it('preserves global false values for every selectable flag', async () => {
    const defaults = { ...configured, excel_bps_enabled: false }
    const wrapper = creation(defaults)
    expect(await saveCreation(wrapper)).toMatchObject({ protection_enabled: false, excel_bps_enabled: false })
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('codex_ticket_enabled')
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('excel_bps_options')
  })

  it('keeps legacy creation and import defaults when global configuration is absent', async () => {
    const expected = { protection_enabled: true, excel_bps_enabled: false }
    expect(await saveCreation(creation())).toMatchObject(expected)
    expect(await saveImport(importing())).toMatchObject(expected)
  })

  it.each(['pro', 'chatgpt_pro', 'prolite'])('leaves globally configured tickets to server policy for %s credentials', async planType => {
    const wrapper = creation({ ...configured, excel_bps_enabled: false })
    expect(await saveCreation(wrapper, planType)).not.toHaveProperty('codex_ticket_enabled')
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('sharedPool.codexTicketRequiredHint')
  })

  it('omits global BPS and ticket flags for non-OpenAI and API-key creation', async () => {
    const wrapper = creation(configured)
    for (const selector of ['[data-account-type="apikey"]', '[data-platform="anthropic"]']) {
      await wrapper.get(selector).trigger('click')
      expect(wrapper.find('#shared-excel-bps').exists()).toBe(false)
      const payload = await saveCreation(wrapper)
      expect(payload).not.toHaveProperty('excel_bps_enabled')
      expect(payload).not.toHaveProperty('excel_bps_options')
      expect(payload).not.toHaveProperty('codex_ticket_enabled')
    }
  })

  it.each([false, true])('does not apply global defaults when editing existing BPS %s', async enabled => {
    const savedOptions = { ...defaultExcelBPSOptions(), ignore_images: true }
    const account = { id: 7, name: 'Existing', platform: 'openai', type: 'oauth', concurrency: 4, enabled: false, protection_enabled: true, excel_bps_enabled: enabled, excel_bps_options: savedOptions } as SharedAccount
    const wrapper = creation({ ...configured, excel_bps_enabled: !enabled }, account)
    expect(wrapper.get('#shared-excel-bps').attributes('aria-checked')).toBe(String(enabled))
    if (enabled) expect(wrapper.getComponent(ExcelBPSOptionsFields).props('modelValue')).toEqual(savedOptions)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update).toHaveBeenCalledWith(7, { name: 'Existing', platform: 'openai', type: 'oauth', concurrency: 4, enabled: false, protection_enabled: true })
  })

  it('carries the current creation form into import ahead of changed global defaults', async () => {
    const wrapper = creation({ ...configured, excel_bps_enabled: false })
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { plan_type: 'pro' })
    await wrapper.get('#shared-concurrency').setValue(3)
    await wrapper.findAll('button').find(button => button.text() === 'sharedPool.importAccounts')!.trigger('click')
    const current = wrapper.emitted('import')?.[0]?.[0] as SharedImportDefaults
    expect(current).toMatchObject({ protection_enabled: false, excel_bps_enabled: false, concurrency: 3 })
    expect(current).not.toHaveProperty('codex_ticket_enabled')
    const imported = await saveImport(importing({ ...configured, protection_enabled: true, codex_ticket_enabled: true }, current))
    expect(imported).toMatchObject(current)
    expect(imported).not.toHaveProperty('excel_bps_options')
  })

  it('seeds direct import with global false values and BPS sub-options', async () => {
    const wrapper = importing(configured)
    expect(wrapper.find('#shared-import-codex-ticket').exists()).toBe(false)
    expect(wrapper.getComponent(ExcelBPSOptionsFields).props('modelValue')).toEqual(configured.excel_bps_options)
    expect(await saveImport(wrapper)).toMatchObject({ ...editableConfigured, concurrency: 1, proxy_url: '', enabled: true, dispatch_consent: true })
    expect(importAccounts.mock.lastCall?.[0].defaults).not.toHaveProperty('codex_ticket_enabled')
    expect(wrapper.text()).not.toContain('sharedPool.codexTicketRequiredHint')
  })

  it('keeps explicit import false values ahead of global true values', async () => {
    const initial = { concurrency: 2, enabled: true, protection_enabled: false, codex_ticket_enabled: false, excel_bps_enabled: false }
    const wrapper = importing({ ...configured, protection_enabled: true, codex_ticket_enabled: true }, initial)
    expect(await saveImport(wrapper)).toMatchObject({ concurrency: 2, enabled: true, protection_enabled: false, excel_bps_enabled: false })
    expect(importAccounts.mock.lastCall?.[0].defaults).not.toHaveProperty('codex_ticket_enabled')
    expect(importAccounts.mock.lastCall?.[0].defaults).not.toHaveProperty('excel_bps_options')
  })

  it.each([false, true])('does not mix global BPS options into an explicit %s import toggle', async enabled => {
    const wrapper = importing(configured, { concurrency: 1, enabled: true, protection_enabled: true, excel_bps_enabled: enabled })
    if (!enabled) await wrapper.get('#shared-import-excel-bps').trigger('click')
    expect(wrapper.getComponent(ExcelBPSOptionsFields).props('modelValue')).toEqual(defaultExcelBPSOptions())
    expect(wrapper.find('#shared-import-codex-ticket').exists()).toBe(false)
    expect(await saveImport(wrapper)).toMatchObject({ excel_bps_enabled: true, excel_bps_options: defaultExcelBPSOptions() })
    expect(importAccounts.mock.lastCall?.[0].defaults).not.toHaveProperty('codex_ticket_enabled')
  })

  it('keeps explicit import BPS options as one configuration family', async () => {
    const options = { ...defaultExcelBPSOptions(), models: [], ignore_encrypted_content: true }
    const wrapper = importing(configured, { concurrency: 1, enabled: true, protection_enabled: true, excel_bps_enabled: true, excel_bps_options: options })
    expect(await saveImport(wrapper)).toMatchObject({ excel_bps_enabled: true, excel_bps_options: options })
    expect(importAccounts.mock.lastCall?.[0].defaults).not.toHaveProperty('codex_ticket_enabled')
  })
})
