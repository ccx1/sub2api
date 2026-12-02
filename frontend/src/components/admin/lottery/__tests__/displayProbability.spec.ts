import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import PrizeDialog from '../PrizeDialog.vue'
import PrizePanel from '../PrizePanel.vue'
import { newPrize, normalizePrize, probabilityTotal, validateConfig, validatePrize } from '../form'
import type { Config, Prize } from '@/features/lottery/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
const BaseDialog = { props: ['show'], template: '<div v-if="show"><slot /></div>' }
enableAutoUnmount(afterEach)

const prize = (overrides: Partial<Prize> = {}): Prize => ({ id: 'cash', name: 'Cash prize', type: 'balance', amount: 1,
  group_id: null, group_name: '', days: 0, fragment_count: 0, description: '', probability: 100,
  stock: null, enabled: true, display_only: false, ...overrides })
const config = (prizes: Prize[]): Config => ({ version: 1, enabled: true, title: 'Lucky draw', starts_at: null,
  ends_at: null, recharge_basis: 'lifetime', threshold_cny: 50, rules: '', rules_locked: true,
  fragment_rule: { version: 1, enabled: false, required: 10, balance: 1 }, prizes })
const render = (value: Prize) => mount(PrizeDialog, { props: { prize: value, groups: [], fragmentTypes: [] }, global: { stubs: { BaseDialog } } })

describe('independent displayed prize probability', () => {
  it.each([undefined, null, 0, 0.01, 33.33, 100])('accepts the optional displayed value %s without copying draw weight', display => {
    expect(validatePrize(prize({ display_probability: display }))).toBe('')
    const value = normalizePrize(prize({ probability: 37.5, display_probability: display }))
    expect(value.display_probability).toBe(display)
    expect(value.probability).toBe(37.5)
  })

  it.each([-1, 100.01, 1.001, 0.000000001, NaN, Infinity])('rejects the invalid displayed value %s', display => {
    expect(validatePrize(prize({ display_probability: display }))).toBe('displayProbabilityInvalid')
  })

  it('counts only real draw weights regardless of displayed probability totals', () => {
    const prizes = [prize({ id: 'a', probability: 40, display_probability: 99 }),
      prize({ id: 'b', probability: 60, display_probability: 99 })]
    expect(probabilityTotal(prizes)).toBe(100)
    expect(validateConfig(config(prizes))).toBe('')
    prizes[0].probability = 20
    expect(validateConfig(config(prizes))).toBe('probabilityTotal')
    expect(newPrize().display_probability).toBeNull()
  })

  it('edits displayed probability independently, preserves zero, and explicitly clears to null', async () => {
    const wrapper = render(prize({ probability: 48, display_probability: 15 }))
    await wrapper.get('[data-testid="prize-display-probability"]').setValue(0)
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-probability"]').element.value).toBe('48')
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    const first = wrapper.emitted('save')![0][0] as Prize
    expect(first).toMatchObject({ probability: 48, display_probability: 0 })
    await wrapper.setProps({ prize: first })
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-display-probability"]').element.value).toBe('0')
    await wrapper.get('[data-testid="prize-probability"]').setValue(71)
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-display-probability"]').element.value).toBe('0')
    await wrapper.get('[data-testid="prize-display-probability"]').setValue('')
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    expect(wrapper.emitted('save')![1][0]).toMatchObject({ probability: 71, display_probability: null })
  })

  it('preserves displayed probability across hidden, display-only, and reward type changes', async () => {
    const wrapper = render(prize({ display_probability: 12.34 }))
    await wrapper.get('[data-testid="prize-hide-from-pool"]').setValue(true)
    await wrapper.get('[data-testid="prize-display-only"]').setValue(true)
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-probability"]').element.value).toBe('0')
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-display-probability"]').element.value).toBe('12.34')
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-display-probability"]').element.disabled).toBe(false)
    await wrapper.get('[data-testid="prize-hide-from-pool"]').setValue(true)
    await wrapper.get('[data-testid="prize-type"]').setValue('none')
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    expect(wrapper.emitted('save')![0][0]).toMatchObject({ display_probability: 12.34, hide_from_pool: true, display_only: false })
  })

  it('shows separate row labels for configured values, keeps missing values absent, and reopens saved edits', async () => {
    const model = config([prize({ display_probability: 0 }), prize({ id: 'legacy', probability: 0 })])
    const wrapper = mount(PrizePanel, { props: { modelValue: model, groups: [] }, global: { stubs: { BaseDialog } } })
    expect(wrapper.get('[data-testid="prize-actual-probability-cash"]').text()).toBe('100%')
    expect(wrapper.get('[data-testid="prize-display-probability-cash"]').text()).toBe('lottery.admin.displayProbability: 0%')
    expect(wrapper.find('[data-testid="prize-display-probability-legacy"]').exists()).toBe(false)
    await wrapper.get('[data-testid="prize-edit-cash"]').trigger('click')
    await wrapper.get('[data-testid="prize-display-probability"]').setValue(23.45)
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    expect(model.prizes[0]).toMatchObject({ probability: 100, display_probability: 23.45 })
    await wrapper.get('[data-testid="prize-edit-cash"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-display-probability"]').element.value).toBe('23.45')
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-probability"]').element.value).toBe('100')
  })
})
