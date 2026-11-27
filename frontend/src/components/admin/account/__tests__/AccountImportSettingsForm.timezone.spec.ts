import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AccountImportSettingsForm from '../AccountImportSettingsForm.vue'
import OpenAIUploadTimeoutSettings from '@/components/account/OpenAIUploadTimeoutSettings.vue'
import { defaultAccountImportSettings } from '@/api/admin/accountImportSettings'
vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
describe('account import timezone', () => {
  it('saves and restores the Anthropic default without altering other defaults', async () => {
    const settings = defaultAccountImportSettings()
    settings.extra = { anthropic_strip_claude_code_identity: true, retained: 'value' }
    const wrapper = mount(AccountImportSettingsForm, { props: { modelValue: settings, proxies: [] }, global: { stubs: { Toggle: true, CPSProfileSettings: true, ProxySelector: true, RandomProxySettings: true, AccountProxyRegionSettings: true, CodexTicketProxySettings: true, ExcelBPSOptionsFields: true, PrismBrowserOptionsFields: true } } })
    expect(wrapper.get('[data-testid="import-strip-identity"]').element).toHaveProperty('checked', true)
    await wrapper.get('[data-testid="import-strip-identity"]').setValue(false)
    expect(settings.extra).toEqual({ anthropic_strip_claude_code_identity: false, retained: 'value' })
    wrapper.unmount()
  })
  it('retains zero and null upload timeout overrides without replacing unrelated defaults', async () => {
    const settings = defaultAccountImportSettings()
    settings.extra = { retained: 'value' }
    const wrapper = mount(AccountImportSettingsForm, { props: { modelValue: settings, proxies: [] }, global: { stubs: { Toggle: true, CPSProfileSettings: true, ProxySelector: true, RandomProxySettings: true, AccountProxyRegionSettings: true, CodexTicketProxySettings: true, ExcelBPSOptionsFields: true, PrismBrowserOptionsFields: true } } })
    for (const value of [0, 1800, null]) {
      wrapper.getComponent(OpenAIUploadTimeoutSettings).vm.$emit('update:modelValue', value)
      await flushPromises()
      expect(settings.extra).toEqual(value === null ? { retained: 'value' } : { retained: 'value', openai_upload_timeout_seconds: value })
      expect(wrapper.emitted('update:validationError')?.at(-1)?.[0] ?? null).toBeNull()
    }
    wrapper.unmount()
  })
  it('writes only the timezone extra key and reports invalid IANA zones', async () => {
    const settings = defaultAccountImportSettings()
    settings.extra = { retained: 'value' }
    const wrapper = mount(AccountImportSettingsForm, { props: { modelValue: settings, proxies: [] }, global: { stubs: { Toggle: true, CPSProfileSettings: true, ProxySelector: true, RandomProxySettings: true, AccountProxyRegionSettings: true, CodexTicketProxySettings: true, ExcelBPSOptionsFields: true, PrismBrowserOptionsFields: true } } })
    await wrapper.get('[data-testid="import-request-timezone"]').setValue('Asia/Shanghai')
    expect(settings.extra).toEqual({ retained: 'value', openai_request_timezone: 'Asia/Shanghai' })
    await wrapper.get('[data-testid="import-request-timezone"]').setValue('Invalid/Zone')
    await flushPromises()
    expect(wrapper.emitted('update:validationError')?.at(-1)).toEqual(['admin.accounts.requestTimezoneInvalid'])
    await wrapper.get('[data-testid="import-request-timezone"]').setValue('')
    await flushPromises()
    expect(settings.extra.openai_request_timezone).toBe('')
    expect(wrapper.emitted('update:validationError')?.at(-1)).toEqual([null])
    wrapper.unmount()
  })
})
