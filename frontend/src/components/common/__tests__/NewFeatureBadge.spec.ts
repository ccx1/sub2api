import { createPinia } from 'pinia'
import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { defineComponent, h, nextTick, ref } from 'vue'
import NewFeatureBadge from '../NewFeatureBadge.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
import zhCommon from '@/i18n/locales/zh/common'
import enCommon from '@/i18n/locales/en/common'

const [noticeA, noticeB, noticeC] = Object.values(NEW_FEATURE_NOTICES)
const pinia = () => createPinia()
const i18n = (locale = 'zh') => createI18n({ legacy: false, locale, messages: { zh: zhCommon, en: enCommon } })
beforeEach(() => localStorage.clear())

describe('approved new feature badge', () => {
  it.each(Object.values(NEW_FEATURE_NOTICES))('synchronizes %s across entrances and persists remount dismissal', async noticeId => {
    const shared = pinia(), language = i18n()
    const render = () => mount(NewFeatureBadge, { props: { noticeId, userId: 41 }, global: { plugins: [shared, language] } })
    const first = render(), second = render()
    expect(first.get('button').text()).toBe('新功能')
    await first.get('button').trigger('click')
    expect(second.find('button').exists()).toBe(false)
    first.unmount(); second.unmount()
    const restored = mount(NewFeatureBadge, { props: { noticeId, userId: 41 }, global: { plugins: [pinia(), language] } })
    expect(restored.find('button').exists()).toBe(false)
    restored.unmount()
  })

  it('switches A → B → C feature IDs without inheriting another dismissal', async () => {
    const wrapper = mount(NewFeatureBadge, { props: { noticeId: noticeA, userId: 41 }, global: { plugins: [pinia(), i18n()] } })
    await wrapper.get('button').trigger('click')
    await wrapper.setProps({ noticeId: noticeB })
    expect(wrapper.get('button').attributes('data-notice-id')).toBe(noticeB)
    await wrapper.get('button').trigger('click')
    await wrapper.setProps({ noticeId: noticeC })
    expect(wrapper.find('button').exists()).toBe(true)
    await wrapper.setProps({ noticeId: noticeA })
    expect(wrapper.find('button').exists()).toBe(false)
    wrapper.unmount()
  })

  it('isolates A → B → C users and hides anonymous state without storage access', async () => {
    const read = vi.spyOn(localStorage, 'getItem')
    const wrapper = mount(NewFeatureBadge, { props: { noticeId: noticeA }, global: { plugins: [pinia(), i18n()] } })
    expect(wrapper.find('button').exists()).toBe(false)
    expect(read).not.toHaveBeenCalled()
    await wrapper.setProps({ userId: 41 }); await wrapper.get('button').trigger('click')
    await wrapper.setProps({ userId: 42 }); expect(wrapper.find('button').exists()).toBe(true)
    await wrapper.get('button').trigger('click')
    await wrapper.setProps({ userId: 43 }); expect(wrapper.find('button').exists()).toBe(true)
    await wrapper.setProps({ userId: null }); expect(wrapper.find('button').exists()).toBe(false)
    await wrapper.setProps({ userId: 41 }); expect(wrapper.find('button').exists()).toBe(false)
    wrapper.unmount(); read.mockRestore()
  })

  it.each(['Enter', ' ', 'click'])('dismisses by %s without submitting the parent form or toggling its setting', async key => {
    const submit = vi.fn(), change = vi.fn()
    const host = defineComponent({ setup: () => () => h('form', { onSubmit: submit }, [
      h('label', [h('input', { type: 'checkbox', onChange: change }), h(NewFeatureBadge, { noticeId: noticeA, userId: 41 })])
    ]) })
    const wrapper = mount(host, { global: { plugins: [pinia(), i18n()] } })
    expect(wrapper.get('button').attributes('type')).toBe('button')
    expect(wrapper.get('button').attributes('aria-label')).toBe('隐藏此功能的新功能提示')
    if (key === 'click') await wrapper.get('button').trigger('click')
    else await wrapper.get('button').trigger('keydown', { key })
    expect(wrapper.find('button').exists()).toBe(false)
    expect(submit).not.toHaveBeenCalled(); expect(change).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('stops clicks reaching parent actions and uses the real English translator', async () => {
    const action = vi.fn()
    const host = defineComponent({ setup: () => () => h('div', { onClick: action }, [h(NewFeatureBadge, { noticeId: noticeA, userId: 41 })]) })
    const wrapper = mount(host, { global: { plugins: [pinia(), i18n('en')] } })
    expect(wrapper.get('button').text()).toBe('New')
    expect(wrapper.get('button').attributes('title')).toBe('Dismiss this new feature notice')
    await wrapper.get('button').trigger('click')
    expect(action).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('stops identity watchers after unmount', async () => {
    const user = ref(41), shown = ref(true), read = vi.spyOn(localStorage, 'getItem')
    const host = defineComponent({ setup: () => () => shown.value ? h(NewFeatureBadge, { noticeId: noticeA, userId: user.value }) : null })
    const wrapper = mount(host, { global: { plugins: [pinia(), i18n()] } })
    shown.value = false; await nextTick(); read.mockClear()
    user.value = 99; await nextTick()
    expect(read).not.toHaveBeenCalled()
    wrapper.unmount()
    read.mockRestore()
  })
})
