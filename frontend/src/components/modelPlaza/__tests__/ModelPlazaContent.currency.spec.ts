import { defaultPlazaCurrencySettings } from '@/utils/plazaCurrency'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import ModelPlazaContent from '../ModelPlazaContent.vue'
import PlazaGroupSection from '../PlazaGroupSection.vue'
import type { ModelPlazaResponse } from '@/api/modelPlaza'
import zh from '@/i18n/locales/zh/dashboard'
import en from '@/i18n/locales/en/dashboard'
import zhSettings from '@/i18n/locales/zh/admin/settings'
import enSettings from '@/i18n/locales/en/admin/settings'
import { setCreditDisplayLocale, setCreditDisplaySettings } from '@/utils/creditDisplay'

afterEach(() => { setCreditDisplaySettings(); setCreditDisplayLocale('en') })

vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAuthenticated: false }) }))

const response: ModelPlazaResponse = {
  description: '', usd_to_cny_rate: 7, currency: defaultPlazaCurrencySettings(),
  groups: [{ id: 1, name: 'Demo', description: '', platform: 'deepseek', subscription_type: 'standard', rate_multiplier: 0.5,
    peak_rate_enabled: false, peak_start: '', peak_end: '', peak_rate_multiplier: 1, is_exclusive: false,
    image_rate_independent: false, image_rate_multiplier: 1, video_rate_independent: false, video_rate_multiplier: 1,
    long_context_pricing_enabled: false, models: [] }]
}

function render(data = response, locale = 'zh') {
  return mount(ModelPlazaContent, { props: { response: data, loading: false }, global: {
    plugins: [createI18n({ legacy: false, locale, messages: { zh: { ...zh, admin: zhSettings }, en: { ...en, admin: enSettings } } })],
    stubs: { PlazaGroupSection: true, PlazaFilterBar: true, Icon: true }
  } })
}

describe('ModelPlazaContent currency selection', () => {
  it('labels the customer unit as diamonds while preserving the official FX reference', () => {
    setCreditDisplayLocale('zh')
    setCreditDisplaySettings({ mode: 'diamond' })
    const wrapper = render({ ...response, currency: { ...defaultPlazaCurrencySettings(), customer_currency: 'CNY' } })
    expect(wrapper.text()).toContain('客户参考价：钻石（折后）')
    expect(wrapper.text()).toContain('官方参考价保留原币种')
    expect(wrapper.text()).toContain('1 USD = 7.00 CNY')
    expect(wrapper.text()).not.toContain('客户参考价：CNY')
    wrapper.unmount()
  })
  it.each(['zh', 'en'])('applies site settings to all groups and exposes the basis in %s', async locale => {
    const wrapper = render(response, locale)
    expect(wrapper.text()).toContain('1 USD = 7.00 CNY')
    expect(wrapper.findComponent(PlazaGroupSection).props('priceDisplay')).toEqual({ usdToCny: 7, settings: response.currency })
    const settings = { ...defaultPlazaCurrencySettings(), customer_currency: 'CNY' as const, wallet_currency: 'CNY' as const }
    await wrapper.setProps({ response: { ...response, usd_to_cny_rate: 7.2, currency: settings } })
    expect(wrapper.findComponent(PlazaGroupSection).props('priceDisplay')).toEqual({ usdToCny: 7.2, settings })
    expect(wrapper.text()).toContain('CNY')
    wrapper.unmount()
  })
  it('keeps an old backend in explicitly labelled native units', () => {
    const wrapper = render({ ...response, usd_to_cny_rate: undefined, currency: undefined })
    expect(wrapper.find('[data-currency]').exists()).toBe(false)
    expect(wrapper.text()).toContain('客户价显示站内额度')
    expect(wrapper.findComponent(PlazaGroupSection).props('priceDisplay')).toBeUndefined()
    wrapper.unmount()
  })
})
