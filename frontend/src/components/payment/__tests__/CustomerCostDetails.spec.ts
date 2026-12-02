import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import CustomerCostDetails from '../CustomerCostDetails.vue'
import { formatCreditValue, setCreditDisplaySettings } from '@/utils/creditDisplay'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
afterEach(() => setCreditDisplaySettings())

describe('captured customer costs', () => {
  it.each([
    [{ mode: 'diamond' as const }, '💎0.17000000'],
    [{ mode: 'custom' as const, name: '宝石', symbol: '宝石', position: 'suffix' as const }, '0.17000000 宝石'],
  ])('formats customer deduction and standard cost breakdown in the chosen unit', (settings, expected) => {
    setCreditDisplaySettings(settings)
    const wrapper = mount(CustomerCostDetails, { props: { details: {
      version: 1, free_fast: false, free_ultrafast: false, input_cost: .1, output_cost: .2,
      image_input_cost: 0, image_output_cost: 0, cache_creation_cost: .03, cache_read_cost: .01,
      total_cost: .34, actual_cost: .17, multiplier: .5,
    } } })
    expect(wrapper.text()).toContain(expected)
    expect(wrapper.text()).toContain(formatCreditValue('0.10000000'))
    expect(wrapper.text()).toContain(formatCreditValue('0.03000000'))
    expect(wrapper.text()).not.toContain('$')
    wrapper.unmount()
  })

  it('keeps old unknown records empty and renders the captured Standard charge', async () => {
    const wrapper = mount(CustomerCostDetails)
    expect(wrapper.find('[data-testid="customer-cost-details"]').exists()).toBe(false)
    await wrapper.setProps({ details: { version: 1, free_fast: false, free_ultrafast: true, input_cost: .1, output_cost: .2, image_input_cost: 0, image_output_cost: 0, cache_creation_cost: .03, cache_read_cost: .01, total_cost: .34, actual_cost: .17, multiplier: .5 } })
    expect(wrapper.text()).toContain('UltraFast · Standard')
    expect(wrapper.text()).toContain('$0.17000000')
    expect(wrapper.text()).toContain('$0.03000000')
    wrapper.unmount()
  })
})
