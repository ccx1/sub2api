import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SharedAccountDialog from '../SharedAccountDialog.vue'
import SharedCredentialsForm from '../SharedCredentialsForm.vue'
import DailyCooldownSettings from '@/components/account/DailyCooldownSettings.vue'
import AccountExecutionSettings from '@/components/account/AccountExecutionSettings.vue'
import type { SharedAccount } from '@/api/sharedPool'

const { create, update } = vi.hoisted(() => ({ create: vi.fn(), update: vi.fn() }))
vi.mock('@/api/sharedPool', () => ({ sharedPoolAPI: { create, update } }))
vi.mock('@/api/admin', () => ({ adminAPI: { grok: { getCapabilities: vi.fn() } } }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copied: false, copyToClipboard: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/account/ModelWhitelistSelector.vue', () => ({ default: { name: 'ModelWhitelistSelector', props: ['modelValue'], emits: ['update:modelValue'], template: '<div />' } }))

const config = { platforms: ['openai'] as const, max_concurrency: 10, platform_rate_bps: 2000, proxy_rate_bps: 100, settlement_multiplier: 1 }
const account = { id: 7, name: 'Owner account', platform: 'openai', type: 'oauth', concurrency: 2, enabled: true, protection_enabled: true, proxy_mode: 'custom' } as SharedAccount
const unchangedFields = { name: account.name, platform: 'openai', type: 'oauth', enabled: true, protection_enabled: true }
function render(editing = false, overrides: Partial<SharedAccount> = {}) {
  return mount(SharedAccountDialog, {
    props: { show: true, config: { ...config, platforms: [...config.platforms] }, account: editing ? { ...account, ...overrides } : null },
    global: { stubs: {
      BaseDialog: { name: 'BaseDialog', props: ['width'], template: '<div><slot /><slot name="footer" /></div>' }, SharedCredentialsForm: true, SharedRevenueSplit: true
    } }
  })
}

describe('shared account creation and edit boundaries', () => {
  it('creates, restores and clears image models without exposing raw reasoning or replacing credentials', async () => {
    const wrapper = render()
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'synthetic' })
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('[data-testid="model-image-models"]').setValue('Vision,vision')
    expect(wrapper.find('[data-testid="model-reasoning-content"]').exists()).toBe(false)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create.mock.lastCall?.[0].image_input_models).toEqual(['Vision'])
    wrapper.unmount()
    const edit = render(true, { image_input_models: ['Vision'] })
    expect((edit.get('[data-testid="model-image-models"]').element as HTMLTextAreaElement).value).toBe('Vision')
    await edit.get('[data-testid="model-image-models"]').setValue('')
    await edit.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1].image_input_models).toEqual([])
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('credentials')
    edit.unmount()
  })
  it('edits the native OpenAI RPM ceiling without replacing credentials', async () => {
    const wrapper = render(true, { openai_rpm_limit: 12 })
    expect((wrapper.get('[data-testid="openai-rpm-limit"]').element as HTMLInputElement).value).toBe('12')
    await wrapper.get('[data-testid="openai-rpm-limit"]').setValue('0')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toMatchObject({ openai_rpm_limit: 0 })
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('credentials')
    wrapper.unmount()
  })
  it('edits the API key search mode without replacing credentials', async () => {
    const wrapper = render(true, { type: 'apikey', web_search_emulation: 'enabled' })
    expect((wrapper.get('[data-testid="gateway-search-mode"]').element as HTMLSelectElement).value).toBe('enabled')
    await wrapper.get('[data-testid="gateway-search-mode"]').setValue('disabled')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toMatchObject({ web_search_emulation: 'disabled' })
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('credentials')
    expect(wrapper.find('[data-testid="gateway-cache-mode"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it('inherits VM import rules without exposing or submitting an execution choice', async () => {
    const wrapper = render()
    await wrapper.setProps({ config: { ...config, platforms: [...config.platforms], exclusive_hosting_enabled: true,
      import_defaults: { execution_mode: 'vm2api', vm2api_connection_id: 'conn', protection_enabled: true, codex_ticket_enabled: true, excel_bps_enabled: true, excel_bps_options: {} } } })
    await wrapper.get('#shared-name').setValue('VM account')
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    expect(wrapper.findComponent(AccountExecutionSettings).exists()).toBe(false)
    await wrapper.get('[data-test="exclusive-choice"]').trigger('click')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ exclusive: true, protection_enabled: false, excel_bps_enabled: false, prism_browser_enabled: false, proxy_url: '' }))
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('execution_mode')
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('vm2api_connection_id')
    wrapper.unmount()
  })
  it.each(['vm2api', 'cps'] as const)('keeps an existing %s binding when saving unrelated account fields', async provider => {
    const wrapper = render(true, { execution_mode: 'vm2api', vm2api_connection_id: 'conn', protection_enabled: false, vm2api: { provider } })
    expect(wrapper.findComponent(AccountExecutionSettings).exists()).toBe(false)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ name: account.name }))
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('execution_mode')
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('vm2api_connection_id')
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('codex_ticket_enabled')
    wrapper.unmount()
  })
  it('updates or clears a bound request timezone without changing credentials', async () => {
    const wrapper = render(true, { openai_request_timezone: 'Asia/Shanghai' } as Partial<SharedAccount>)
    expect((wrapper.get('[data-testid="shared-request-timezone"]').element as HTMLInputElement).value).toBe('Asia/Shanghai')
    await wrapper.get('[data-testid="shared-request-timezone"]').setValue('')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ openai_request_timezone: '' }))
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('credentials')
    wrapper.unmount()
  })
  beforeEach(() => { vi.clearAllMocks(); create.mockResolvedValue({}); update.mockResolvedValue({}) })

  it('keeps sharing as default and requires an explicit exclusive choice', async () => {
    const wrapper = render()
    await wrapper.setProps({ config: { ...config, platforms: [...config.platforms], exclusive_hosting_enabled: true, settlement_multiplier: undefined } })
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.get('[data-test="exclusive-choice"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ exclusive: true, enabled: false, dispatch_consent: false }))
    expect(wrapper.text()).toContain('sharedPool.exclusive.pendingHint')
  })

  it('requires credentials for new accounts and sends only contributor fields', async () => {
    const wrapper = render()
    await wrapper.get('#shared-name').setValue(' My account ')
    await wrapper.get('form').trigger('submit')
    expect(create).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('sharedPool.credentialsRequired')
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledWith({ name: 'My account', platform: 'openai', type: 'oauth', concurrency: 1, proxy_url: '', protection_enabled: true, enabled: true, dispatch_consent: true, credentials: { access_token: 'fixture-token' }, confirm_disable: false, excel_bps_enabled: false, prism_browser_enabled: false, prism_browser_models: [] })
    expect(Object.keys(create.mock.calls[0][0])).not.toContain('group_ids')
    expect(Object.keys(create.mock.calls[0][0])).not.toContain('rate_multiplier')
  })

  it('preserves private proxy and credentials when editing without replacement', async () => {
    const wrapper = render(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(7, { ...unchangedFields, concurrency: 2 })
  })

  it('accepts zero settlement and prevents authorization when settlement is unavailable', async () => {
    const wrapper = render()
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.setProps({ config: { ...config, platforms: [...config.platforms], settlement_multiplier: 0 } })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ enabled: true, dispatch_consent: true }))
    create.mockClear()
    await wrapper.setProps({ config: { ...config, platforms: [...config.platforms], settlement_multiplier: undefined } })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toBe('sharedPool.settlementRequired')
    expect(wrapper.text()).toContain('sharedPool.settlementUnconfigured')
    await wrapper.setProps({ config: { ...config, platforms: [...config.platforms] } })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ enabled: true, dispatch_consent: true }))
  })

  it('preserves disabled scheduling when editing an existing account', async () => {
    const wrapper = render(true, { enabled: false, dispatch_consent: false })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update).toHaveBeenCalledWith(7, { ...unchangedFields, enabled: false, concurrency: 2 })
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('dispatch_consent')
  })

  it('exposes name, concurrency, proxy and cooldown without platform or authorization changes when editing', async () => {
    const wrapper = render(true)
    expect(wrapper.findComponent({ name: 'BaseDialog' }).props('width')).toBe('normal')
    expect(wrapper.text()).toContain(account.name)
    expect(wrapper.get<HTMLInputElement>('#shared-name').element.value).toBe(account.name)
    expect(wrapper.find('[data-platform]').exists()).toBe(false)
    expect(wrapper.find('[data-account-type]').exists()).toBe(false)
    expect(wrapper.findComponent(SharedCredentialsForm).exists()).toBe(false)
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    const compression = wrapper.get<HTMLInputElement>('[data-testid="shared-codex-compression"]')
    expect(compression.element.checked).toBe(false)
    expect((wrapper.get('[data-testid="cost-guard-config-enable"]').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.get('[data-testid="cost-guard-settings"]').attributes('disabled')).toBeDefined()
    expect((wrapper.get('[data-testid="model-image-participate"]').element as HTMLInputElement).checked).toBe(false)
    expect(wrapper.findComponent(DailyCooldownSettings).exists()).toBe(true)
    await wrapper.get('#shared-concurrency').setValue(5)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(7, { ...unchangedFields, concurrency: 5 })
    await compression.setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenLastCalledWith(7, { ...unchangedFields, concurrency: 5, codex_request_compression: true })
  })

  it('renames an imported account with the trimmed custom name', async () => {
    const wrapper = render(true, { name: 'imported-account@example.com' })
    expect(wrapper.get<HTMLInputElement>('#shared-name').element.value).toBe('imported-account@example.com')
    await wrapper.get('#shared-name').setValue('  我的 Codex 账号  ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(7, { ...unchangedFields, name: '我的 Codex 账号', concurrency: 2 })
    expect(wrapper.emitted('saved')).toHaveLength(1)
    wrapper.unmount()
  })

  it.each(['', '   '])('rejects an empty custom name when editing: %j', async name => {
    const wrapper = render(true)
    await wrapper.get('#shared-name').setValue(name)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.accounts.enterAccountName')
    expect(wrapper.emitted('saved')).toBeUndefined()
    wrapper.unmount()
  })

  it('only sends proxy_url when replacement is selected, including an empty random-pool replacement', async () => {
    const wrapper = render(true)
    await wrapper.get('input[type="checkbox"]').setValue(true)
    await wrapper.get('#shared-proxy').setValue('http://fixture.example:8080')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenLastCalledWith(7, { ...unchangedFields, concurrency: 2, proxy_url: 'http://fixture.example:8080' })
    await wrapper.get('#shared-proxy').setValue('')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenLastCalledWith(7, { ...unchangedFields, concurrency: 2, proxy_url: '' })
    await wrapper.get('input[type="checkbox"]').setValue(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenLastCalledWith(7, { ...unchangedFields, concurrency: 2 })
  })

  it('automatically enables scheduling without a switch and still allows choosing protection', async () => {
    const wrapper = render()
    await wrapper.get('#shared-name').setValue('New shared account')
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    expect(wrapper.find('[role="switch"][aria-label="sharedPool.sharing"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('sharedPool.autoDispatchHint')
    await wrapper.get('input[type="checkbox"]').setValue(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ enabled: true, dispatch_consent: true, protection_enabled: false }))
  })

  it('does not allow invalid JSON credentials when creating an account', async () => {
    const wrapper = render()
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('valid', false)
    await wrapper.get('form').trigger('submit')
    expect(create).not.toHaveBeenCalled()
  })

  it('uses the original wide layout and carries current settings into account import', async () => {
    const wrapper = render()
    expect(wrapper.findComponent({ name: 'BaseDialog' }).props('width')).toBe('wide')
    await wrapper.get('#shared-name').setValue('Imported account')
    await wrapper.get('#shared-concurrency').setValue(3)
    await wrapper.get('#shared-proxy').setValue('http://fixture.example:8080')
    await wrapper.findAll('button').find(button => button.text() === 'sharedPool.importAccounts')!.trigger('click')
    expect(wrapper.emitted('import')?.[0]).toEqual([{ name: 'Imported account', platform: 'openai', type: 'oauth', concurrency: 3, proxy_url: 'http://fixture.example:8080', enabled: true, dispatch_consent: true, protection_enabled: true, excel_bps_enabled: false, prism_browser_enabled: false, prism_browser_models: [] }])
    expect(wrapper.find('[data-testid="execution-mode"]').exists()).toBe(false)
  })

  it('blocks save while authorization is running and prevents duplicate saves', async () => {
    const wrapper = render()
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('busy', true)
    await wrapper.get('form').trigger('submit')
    expect(create).not.toHaveBeenCalled()
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('busy', false)
    let resolve!: () => void
    create.mockReturnValueOnce(new Promise<void>(done => { resolve = done }))
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(create).toHaveBeenCalledTimes(1)
    expect(wrapper.get('fieldset').attributes('disabled')).toBeDefined()
    resolve()
    await flushPromises()
    expect(wrapper.emitted('saved')).toHaveLength(1)
  })

  it('offers only OAuth for Antigravity and resets the selected API-key type', async () => {
    const wrapper = render()
    await wrapper.setProps({ config: { ...config, platforms: ['openai', 'antigravity'] } })
    await wrapper.get('[data-account-type="apikey"]').trigger('click')
    await wrapper.get('[data-platform="antigravity"]').trigger('click')
    expect(wrapper.find('[data-account-type="apikey"]').exists()).toBe(false)
    expect(wrapper.findComponent(SharedCredentialsForm).props('type')).toBe('oauth')
  })

  it('omits user ticket configuration for creation and import', async () => {
    const wrapper = render()
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('codex_ticket_enabled')
    await wrapper.findAll('button').find(button => button.text() === 'sharedPool.importAccounts')!.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).not.toHaveProperty('codex_ticket_enabled')
  })

  it.each(['pro', 'chatgpt_pro', 'prolite'])('leaves tickets to server policy for OpenAI OAuth %s credentials', async planType => {
    const wrapper = render()
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token', plan_type: planType })
    await wrapper.vm.$nextTick()
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('sharedPool.codexTicketRequiredHint')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('codex_ticket_enabled')
    wrapper.unmount()
  })

  it('does not force tickets for Business Premium despite its prolite suffix', async () => {
    const wrapper = render()
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token', plan_type: 'self_serve_business_prolite' })
    await wrapper.vm.$nextTick()
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('codex_ticket_enabled')
    wrapper.unmount()
  })

  it('sends Excel / BPS for creation and import and hides the ticket switch while enabled', async () => {
    const wrapper = render()
    expect(wrapper.get('#shared-excel-bps').attributes('aria-checked')).toBe('false')
    await wrapper.get('#shared-excel-bps').trigger('click')
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ excel_bps_enabled: true }))
    await wrapper.findAll('button').find(button => button.text() === 'sharedPool.importAccounts')!.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toEqual(expect.objectContaining({ excel_bps_enabled: true }))
  })

  it('sends Excel / BPS sub-options without exposing ticket controls for scoped models', async () => {
    const wrapper = render()
    await wrapper.get('#shared-excel-bps').trigger('click')
    expect((wrapper.get('[data-testid="shared-excel-bps-all-models"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('[data-testid="shared-excel-bps-all-models"]').setValue(false)
    expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
    await wrapper.get('[data-testid="shared-excel-bps-auto-disable-on-403"]').setValue(true)
    await wrapper.get('[data-testid="shared-excel-bps-cache-creation-as-input"]').setValue(true)
    await wrapper.get('[data-testid="shared-excel-bps-ignore-encrypted-content"]').setValue(true)
    await wrapper.get('[data-testid="shared-excel-bps-omit-unsupported-tools"]').setValue(true)
    wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const options = { models: ['gpt-6-astra'], auto_disable_on_403: true, cache_creation_as_input: true, ignore_images: false, ignore_encrypted_content: true, omit_unsupported_tools: true, auto_move_on_403: false, target_group_id: null }
    expect(create).toHaveBeenCalledWith(expect.objectContaining({ excel_bps_enabled: true, excel_bps_options: options }))
    await wrapper.findAll('button').find(button => button.text() === 'sharedPool.importAccounts')!.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toEqual(expect.objectContaining({ excel_bps_enabled: true, excel_bps_options: options }))
  })

  it('edits Excel / BPS only when the saved configuration changes', async () => {
    const saved = { models: ['gpt-6-astra'], auto_disable_on_403: true, cache_creation_as_input: false, ignore_images: false, ignore_encrypted_content: true, omit_unsupported_tools: true, auto_move_on_403: false, target_group_id: null }
    const wrapper = render(true, { excel_bps_enabled: true, excel_bps_options: saved })
    expect(wrapper.get('#shared-excel-bps').attributes('aria-checked')).toBe('true')
    expect((wrapper.get('[data-testid="shared-excel-bps-auto-disable-on-403"]').element as HTMLInputElement).checked).toBe(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('excel_bps_enabled')
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('excel_bps_options')

    await wrapper.get('[data-testid="shared-excel-bps-cache-creation-as-input"]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update.mock.lastCall?.[1]).toMatchObject({ excel_bps_enabled: true, excel_bps_options: { ...saved, cache_creation_as_input: true } })

    await wrapper.get('#shared-excel-bps').trigger('click')
    expect(wrapper.find('[data-testid="shared-excel-bps-all-models"]').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update.mock.lastCall?.[1]).toMatchObject({ excel_bps_enabled: false })
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('excel_bps_options')
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('codex_ticket_enabled')
  })

  it('hides Excel / BPS when editing accounts that do not support it', async () => {
    const wrapper = render(true)
    expect(wrapper.find('#shared-excel-bps').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('excel_bps_enabled')
  })

  it('omits ticket configuration for API-key and other platform accounts', async () => {
    const wrapper = render()
    await wrapper.setProps({ config: { ...config, platforms: ['openai', 'gemini'] } })
    for (const selector of ['[data-account-type="apikey"]', '[data-platform="gemini"]']) {
      await wrapper.get(selector).trigger('click')
      expect(wrapper.find('#shared-codex-ticket').exists()).toBe(false)
      expect(wrapper.find('#shared-excel-bps').exists()).toBe(false)
      wrapper.findComponent(SharedCredentialsForm).vm.$emit('change', { api_key: 'fixture-key' })
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(create.mock.lastCall?.[0]).not.toHaveProperty('codex_ticket_enabled')
      expect(create.mock.lastCall?.[0]).not.toHaveProperty('excel_bps_enabled')
    }
  })

  it('creates and hands off import with the configured cooldown using only its dedicated field', async () => {
    const wrapper = render()
    const cooldown = { enabled: true, start: '23:30', end: '07:15', timezone: 'Asia/Shanghai' }
    wrapper.getComponent(DailyCooldownSettings).vm.$emit('update:modelValue', cooldown)
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create.mock.lastCall?.[0].daily_cooldown).toEqual(cooldown)
    expect(create.mock.lastCall?.[0]).not.toHaveProperty('extra')
    await wrapper.findAll('button').find(button => button.text() === 'sharedPool.importAccounts')!.trigger('click')
    expect(wrapper.emitted('import')?.[0]?.[0]).toEqual(expect.objectContaining({ daily_cooldown: cooldown }))
    wrapper.unmount()
  })

  it('fills existing cooldown during edit and sends a minimal explicit disable', async () => {
    const cooldown = { enabled: true, start: '01:00', end: '03:00', timezone: 'UTC' }
    const wrapper = render(true, { daily_cooldown: cooldown })
    expect(wrapper.getComponent(DailyCooldownSettings).props('modelValue')).toEqual(cooldown)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1]).toEqual({ ...unchangedFields, concurrency: 2, daily_cooldown: cooldown })
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1].daily_cooldown).toEqual({ enabled: false })
    expect(update.mock.lastCall?.[1]).not.toHaveProperty('extra')
    wrapper.unmount()
  })

  it('sends an explicit disabled cooldown after toggling it off during creation', async () => {
    const wrapper = render()
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    await wrapper.get('[data-testid="daily-cooldown-enabled"]').trigger('click')
    wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(create.mock.lastCall?.[0].daily_cooldown).toEqual({ enabled: false })
    wrapper.unmount()
  })

  it.each([
    { start: '08:00', end: '08:00', timezone: 'UTC', error: 'equalTimes' },
    { start: '25:00', end: '08:00', timezone: 'UTC', error: 'invalidTime' },
    { start: '23:00', end: '08:00', timezone: 'Invalid/Zone', error: 'invalidTimezone' }
  ])('blocks create, edit and import handoff for $error', async ({ error, ...schedule }) => {
    for (const editing of [false, true]) {
      const wrapper = render(editing)
      wrapper.getComponent(DailyCooldownSettings).vm.$emit('update:modelValue', { enabled: true, ...schedule })
      if (!editing) wrapper.getComponent(SharedCredentialsForm).vm.$emit('change', { access_token: 'fixture-token' })
      await wrapper.get('form').trigger('submit'); await flushPromises()
      expect(create).not.toHaveBeenCalled()
      expect(update).not.toHaveBeenCalled()
      expect(wrapper.text()).toContain(`admin.accounts.dailyCooldown.${error}`)
      if (!editing) {
        await wrapper.findAll('button').find(button => button.text() === 'sharedPool.importAccounts')!.trigger('click')
        expect(wrapper.emitted('import')).toBeUndefined()
      }
      wrapper.unmount()
    }
  })
})
