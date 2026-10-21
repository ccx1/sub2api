import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AccountImportSettingsForm from '../AccountImportSettingsForm.vue'
import { defaultAccountImportSettings } from '@/api/admin/accountImportSettings'
vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
describe('account import timezone', () => {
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
