import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { Account } from '@/types'
import zh from '@/i18n/locales/zh/admin/accounts'
import en from '@/i18n/locales/en/admin/accounts'
import AccountCapacityCell from '../AccountCapacityCell.vue'

const locales = { zh, en }
const row = (current: unknown, concurrency = 3) => ({
  id: 1, platform: 'openai', type: 'oauth', concurrency, current_concurrency: current,
}) as Account

describe('account concurrency observations', () => {
  it.each([null, undefined, -1, Number.NaN, Number.POSITIVE_INFINITY, 0.5, '0'])('shows unknown for %s', value => {
    const wrapper = mount(AccountCapacityCell, {
      props: { account: row(value) },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh: { admin: zh } } })] },
    })
    const badge = wrapper.get('[data-testid="account-concurrency"]')
    expect(badge.text()).toContain('—')
    expect(badge.attributes('title')).toBe('并发统计暂不可用')
    expect(badge.classes()).not.toContain('bg-red-100')
    wrapper.unmount()
  })

  it.each(['zh', 'en'] as const)('updates successful zero, busy, full and failed observations in %s', async locale => {
    const wrapper = mount(AccountCapacityCell, {
      props: { account: row(0) },
      global: { plugins: [createI18n({ legacy: false, locale, messages: { [locale]: { admin: locales[locale] } } })] },
    })
    const badge = () => wrapper.get('[data-testid="account-concurrency"]')
    expect(badge().text().replace(/\s/g, '')).toBe('0/3')
    expect(badge().attributes('title')).toBeUndefined()
    await wrapper.setProps({ account: row(2) })
    expect(badge().classes()).toContain('bg-yellow-100')
    await wrapper.setProps({ account: row(3) })
    expect(badge().classes()).toContain('bg-red-100')
    await wrapper.setProps({ account: row(null) })
    expect(badge().text().replace(/\s/g, '')).toBe('—/3')
    expect(badge().attributes('title')).toBe(locales[locale].accounts.capacity.concurrencyUnavailable)
    await wrapper.setProps({ account: row(0, 0) })
    expect(badge().text().replace(/\s/g, '')).toBe('0/0')
    expect(badge().classes()).not.toContain('bg-red-100')
    wrapper.unmount()
  })
})
