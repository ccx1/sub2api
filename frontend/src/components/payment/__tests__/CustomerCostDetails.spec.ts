import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import CustomerCostDetails from '../CustomerCostDetails.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('captured customer costs', () => {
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
