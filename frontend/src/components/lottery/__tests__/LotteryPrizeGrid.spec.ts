import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import LotteryPrizeGrid from '../LotteryPrizeGrid.vue'
import type { PublicPrize } from '@/features/lottery/types'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => params ? `${key} ${JSON.stringify(params)}` : key }) }))
enableAutoUnmount(afterEach)
const prize = (overrides: Partial<PublicPrize> = {}): PublicPrize => ({
  id: 'gift', name: 'Gift', type: 'balance', amount: 1, group_id: null, group_name: '', days: 0,
  fragment_count: 0, description: '', stock: null, ...overrides
})

describe('public prize display probability', () => {
  it.each([0, 8.75, 100])('shows explicitly configured %s percent', value => {
    const wrapper = mount(LotteryPrizeGrid, { props: { prizes: [prize({ display_probability: value })] } })
    expect(wrapper.get('[data-test="prize-display-probability"]').text()).toBe(`lottery.user.displayProbability {"value":${value}}`)
  })
  it('omits the label for missing or null display values', () => {
    const wrapper = mount(LotteryPrizeGrid, { props: { prizes: [prize(), prize({ id: 'unset', display_probability: null })] } })
    expect(wrapper.find('[data-test="prize-display-probability"]').exists()).toBe(false)
  })
  it('reads only the public display field even if an unexpected actual probability is present', () => {
    const publicPrize = prize({ display_probability: 75 })
    Object.defineProperty(publicPrize, 'probability', { get() { throw new Error('actual probability must remain private') } })
    const wrapper = mount(LotteryPrizeGrid, { props: { prizes: [publicPrize] } })
    expect(wrapper.get('[data-test="prize-display-probability"]').text()).toContain('"value":75')
    expect(wrapper.text()).not.toContain('admin.probability')
  })
  it('does not infer a display value from a legacy actual probability', () => {
    const legacyPrize = { ...prize(), probability: 83.25 }
    const wrapper = mount(LotteryPrizeGrid, { props: { prizes: [legacyPrize] } })
    expect(wrapper.find('[data-test="prize-display-probability"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('83.25')
  })
  it('updates and clears the displayed probability after a refreshed configuration', async () => {
    const wrapper = mount(LotteryPrizeGrid, { props: { prizes: [prize({ display_probability: 5 })] } })
    await wrapper.setProps({ prizes: [prize({ display_probability: 0 })] })
    expect(wrapper.get('[data-test="prize-display-probability"]').text()).toContain('"value":0')
    await wrapper.setProps({ prizes: [prize({ display_probability: null })] })
    expect(wrapper.find('[data-test="prize-display-probability"]').exists()).toBe(false)
  })
})
