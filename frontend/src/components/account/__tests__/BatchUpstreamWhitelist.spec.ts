import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import BatchUpstreamWhitelist from '../BatchUpstreamWhitelist.vue'
import BatchUpstreamWhitelistStatus from '../BatchUpstreamWhitelistStatus.vue'
import zh from '@/i18n/locales/zh/batchUpstreamWhitelist'
import en from '@/i18n/locales/en/batchUpstreamWhitelist'
import type { WhitelistRow } from '@/composables/useBatchUpstreamWhitelist'

enableAutoUnmount(afterEach)
function global(locale = 'zh') {
  return { plugins: [createI18n({ legacy: false, locale, messages: {
    zh: { batchUpstreamWhitelist: zh, common: { close: '关闭' } },
    en: { batchUpstreamWhitelist: en, common: { close: 'Close' } }
  } })], stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' } } }
}

describe('batch synchronization controls', () => {
  it('opens an independent dialog and keeps close separate from stopping', async () => {
    const wrapper = mount(BatchUpstreamWhitelist, { props: { show: true, accountIds: [1, 2], rows: [], canStart: true, busy: false, disabled: false }, global: global() })
    await wrapper.get('[data-testid="batch-upstream-start"]').trigger('click')
    expect(wrapper.emitted('run')).toEqual([[false]])
    await wrapper.findAll('button').find(button => button.text() === '关闭')!.trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(wrapper.emitted('stop')).toBeUndefined()
    await wrapper.setProps({ busy: true, canStart: false, rows: [{ id: 1, state: 'submitted' }, { id: 2, state: 'pending' }] })
    expect(wrapper.get('[data-testid="batch-upstream-start"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="batch-upstream-stop"]').trigger('click')
    expect(wrapper.emitted('stop')).toHaveLength(1)
  })

  it.each(['zh', 'en'])('renders every result and failure detail through the real %s translator', locale => {
    const rows: WhitelistRow[] = [
      { id: 1, state: 'pending' }, { id: 2, state: 'submitted' }, { id: 3, state: 'saved' },
      { id: 4, state: 'unchanged' }, { id: 5, state: 'stopped' },
      ...(['empty', 'account_policy', 'account_changed', 'unverified_catalog', 'unknown'] as const).map((detail, index) => ({ id: 10 + index, state: 'failed' as const, detail }))
    ]
    const wrapper = mount(BatchUpstreamWhitelistStatus, { props: { rows, busy: false, disabled: false }, global: global(locale) })
    expect(wrapper.findAll('[data-sync-account]')).toHaveLength(10)
    expect(wrapper.text()).not.toContain('batchUpstreamWhitelist.')
    expect(wrapper.text()).toContain(locale === 'zh' ? '本批账号保持固定' : 'Batch accounts remain fixed')
    expect(wrapper.get('[role="status"]').text()).toContain('10')
  })

  it('retains failed results for a page-level retry and prevents retry while a dialog owns the controls', async () => {
    const wrapper = mount(BatchUpstreamWhitelistStatus, { props: { rows: [{ id: 7, state: 'failed' }], busy: false, disabled: false }, global: global() })
    await wrapper.get('[data-testid="batch-upstream-status-retry"]').trigger('click')
    expect(wrapper.emitted('retry')).toHaveLength(1)
    await wrapper.setProps({ disabled: true })
    expect(wrapper.get('[data-testid="batch-upstream-status-retry"]').attributes('disabled')).toBeDefined()
    await wrapper.setProps({ busy: true })
    expect(wrapper.find('[data-testid="batch-upstream-status-retry"]').exists()).toBe(false)
    expect(wrapper.get('[data-sync-account="7"]').text()).toContain('失败')
  })
})
