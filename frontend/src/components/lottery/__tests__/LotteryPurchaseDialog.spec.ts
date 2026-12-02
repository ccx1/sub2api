import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import LotteryPurchaseDialog from '../LotteryPurchaseDialog.vue'
import LotteryDialog from '../LotteryDialog.vue'
import { legacyPurchaseOptions } from '@/features/lottery/money'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => params ? `${key} ${JSON.stringify(params)}` : key }) }))
enableAutoUnmount(afterEach)
const base = { show: true, options: legacyPurchaseOptions(.2), balance: 50, enabled: true, busy: false, error: '', uncertain: false }
const dialog = { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }
const render = (props = {}) => mount(LotteryPurchaseDialog, { props: { ...base, ...props }, global: { stubs: { BaseDialog: dialog } } })

describe('balance chance exchange confirmation', () => {
  it.each([1, 5, 10, 20, 50, 100])('previews and submits the %s chance quantity', async count => {
    const wrapper = render()
    expect(wrapper.findAll('[data-test^="purchase-option-"]')).toHaveLength(6)
    await wrapper.get(`[data-test="purchase-option-legacy-${count}"]`).trigger('click')
    expect(wrapper.get('[data-test="purchase-total"]').text()).toContain(`"amount":"${count * .2}"`)
    await wrapper.get('[data-test="purchase-confirm"]').trigger('click')
    expect(wrapper.emitted('confirm')).toEqual([[{ id: `legacy-${count}`, count, cost: count * .2 }]])
  })
  it('disables confirmation for insufficient balance and allows a smaller quantity', async () => {
    const wrapper = render({ balance: 1 })
    await wrapper.get('[data-test="purchase-option-legacy-10"]').trigger('click')
    expect(wrapper.get('[data-test="purchase-confirm"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-test="purchase-insufficient"]').exists()).toBe(true)
    await wrapper.get('[data-test="purchase-option-legacy-5"]').trigger('click')
    expect(wrapper.get('[data-test="purchase-confirm"]').attributes('disabled')).toBeUndefined()
  })
  it('freezes an uncertain original quantity while allowing replay after disable or balance change', async () => {
    const wrapper = render({ balance: 0, enabled: false, uncertain: true, initialOptionId: 'legacy-20' })
    expect(wrapper.get('[data-test="purchase-option-legacy-20"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-test="purchase-option-legacy-1"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="purchase-confirm"]').attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-test="purchase-confirm"]').trigger('click')
    expect(wrapper.emitted('confirm')).toEqual([[{ id: 'legacy-20', count: 20, cost: 4 }]])
  })
  it('locks every action and ignores close while submitting', async () => {
    const wrapper = render({ busy: true })
    expect(wrapper.get('[data-test="purchase-confirm"]').attributes('disabled')).toBeDefined()
    wrapper.findComponent(LotteryDialog).vm.$emit('close')
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(wrapper.findAll('[data-test^="purchase-option-"]').every(button => button.attributes('disabled') !== undefined)).toBe(true)
  })
  it('disables a fresh exchange when the campaign or balance exchange is closed', () => {
    const wrapper = render({ enabled: false })
    expect(wrapper.get('[data-test="purchase-confirm"]').attributes('disabled')).toBeDefined()
  })
  it('renders exact configured small prices without recalculating them from quantity', async () => {
    const wrapper = render({ options: [{ id: 'small', count: 300, cost: .000001 }] })
    expect(wrapper.get('[data-test="purchase-total"]').text()).toContain('"amount":"0.000001"')
  })
  it('renders custom options by identity including equal quantities at different configured prices', async () => {
    const options = [{ id: 'regular', count: 35, cost: 8 }, { id: 'special', count: 35, cost: 1.23456789 }]
    const wrapper = render({ options })
    expect(wrapper.findAll('[data-test^="purchase-option-"]')).toHaveLength(2)
    await wrapper.get('[data-test="purchase-option-special"]').trigger('click')
    expect(wrapper.get('[data-test="purchase-total"]').text()).toContain('"amount":"1.23456789"')
    await wrapper.get('[data-test="purchase-confirm"]').trigger('click')
    expect(wrapper.emitted('confirm')).toEqual([[options[1]]])
  })
  it('blocks a stale option removed from the configuration instead of reusing its old selection', async () => {
    const wrapper = render({ options: [{ id: 'removed', count: 150, cost: 10 }] })
    await wrapper.setProps({ options: [] })
    expect(wrapper.get('[data-test="purchase-confirm"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-test="purchase-total"]').exists()).toBe(false)
  })
})
