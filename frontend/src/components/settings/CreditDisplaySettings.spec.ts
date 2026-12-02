import { afterEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/admin/settings'
import common from '@/i18n/locales/en/common'
import { defaultCreditDisplaySettings, getCreditDisplaySettings, setCreditDisplayAudience, setCreditDisplaySettings } from '@/utils/creditDisplay'
import CreditDisplaySettings from './CreditDisplaySettings.vue'

afterEach(() => { setCreditDisplaySettings(); setCreditDisplayAudience('user') })

describe('credit display settings', () => {
  it('previews the dropdown without applying unsaved changes globally', async () => {
    setCreditDisplayAudience('admin')
    const wrapper = mount(CreditDisplaySettings, { props: { modelValue: defaultCreditDisplaySettings() }, global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, admin: en } } })] } })
    await wrapper.get('[data-testid="credit-display-mode"]').setValue('diamond')
    expect(wrapper.get('[data-testid="credit-display-preview-balance"]').text()).toBe('💎100.00')
    expect(wrapper.get('[data-testid="credit-display-preview-admin"]').text()).toBe('$100.00')
    expect(wrapper.get<HTMLSelectElement>('[data-testid="credit-display-scope"]').element.value).toBe('users')
    await wrapper.get('[data-testid="credit-display-scope"]').setValue('all')
    expect(wrapper.get('[data-testid="credit-display-preview-admin"]').text()).toBe('💎100.00')
    expect(wrapper.emitted('update:modelValue')?.at(-1)?.[0]).toMatchObject({ mode: 'diamond', scope: 'all', symbol: '💎' })
    expect(getCreditDisplaySettings().mode).toBe('usd')
    wrapper.unmount()
  })

  it('validates custom names and previews suffix values as text', async () => {
    const wrapper = mount(CreditDisplaySettings, { global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, admin: en } } })] } })
    await wrapper.get('[data-testid="credit-display-mode"]').setValue('custom')
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    await wrapper.get('[data-testid="credit-display-name"]').setValue('Stars')
    await wrapper.get('[data-testid="credit-display-symbol"]').setValue('<★>')
    await wrapper.get('[data-testid="credit-display-position"]').setValue('suffix')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="credit-display-preview-balance"]').text()).toBe('100.00 <★>')
    expect(wrapper.html()).toContain('&lt;★&gt;')
    wrapper.unmount()
  })
})
