import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import LotteryExchangeDialog from '../LotteryExchangeDialog.vue'
import LotteryDialog from '../LotteryDialog.vue'
import { vi } from 'vitest'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

describe('exchange mutation modal close lock', () => {
  it('blocks header Escape and emitted close while the exchange is in flight', async () => {
    const wrapper = mount(LotteryExchangeDialog, { props: { show: true, rule: { version: 1, enabled: true, required: 20, balance: 1 },
      busy: true, error: '', uncertain: false }, attachTo: document.body })
    expect(document.querySelector('.modal-header button')).toBeNull()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' })); wrapper.findComponent(LotteryDialog).vm.$emit('close')
    expect(wrapper.emitted('close')).toBeUndefined()
    await wrapper.setProps({ busy: false }); (document.querySelector('.modal-header button') as HTMLButtonElement).click()
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})
