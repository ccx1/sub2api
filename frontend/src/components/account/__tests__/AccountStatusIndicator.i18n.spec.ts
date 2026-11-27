import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AccountStatusIndicator from '../AccountStatusIndicator.vue'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { Account } from '@/types'

enableAutoUnmount(afterEach)

describe('AccountStatusIndicator translations', () => {
  it.each([
    ['zh', '已禁用'],
    ['en', 'Disabled'],
  ])('renders disabled accounts in %s without exposing the translation key', (locale, expected) => {
    const i18n = createI18n({ legacy: false, locale, messages: { en, zh } })
    // 后端的代理保护链路会返回 disabled，复现真实响应而非仅依赖前端状态枚举。
    const account = {
      platform: 'openai',
      type: 'oauth',
      status: 'disabled',
      schedulable: false,
    } as unknown as Account
    const wrapper = mount(AccountStatusIndicator, {
      props: { account },
      global: { plugins: [i18n] },
    })

    expect(wrapper.get('.badge-gray').text()).toBe(expected)
    expect(wrapper.text()).not.toContain('admin.accounts.status.')
  })
})
