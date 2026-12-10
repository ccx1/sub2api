import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { Group } from '@/types'
import KeyAdditionalGroups from '../KeyAdditionalGroups.vue'

vi.mock('vue-i18n', async (original) => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

const groups = [
  { id: 1, name: 'Primary', platform: 'openai', rate_multiplier: 1 },
  { id: 2, name: 'Claude', platform: 'anthropic', rate_multiplier: 0.2 },
  { id: 3, name: 'GPT', platform: 'openai', rate_multiplier: 0.1 },
  { id: 4, name: 'Personal free', platform: 'openai', rate_multiplier: 3 },
  { id: 5, name: 'Equal rate', platform: 'openai', rate_multiplier: 0.1 },
] as Group[]
const setup = (overrides = {}) => mount(KeyAdditionalGroups, {
  props: { groups, modelValue: [2], primaryGroupId: 1, userRates: { 4: 0 }, ...overrides },
  global: { stubs: { GroupBadge: { name: 'GroupBadge', props: ['name', 'peakRateEnabled', 'peakStart', 'peakEnd', 'peakRateMultiplier'], template: '<span>{{ name }}</span>' } } },
})
const ids = (wrapper: ReturnType<typeof setup>) => wrapper.findAll('input[type="checkbox"]').map(input => Number(input.attributes('value')))

describe('Additional key groups', () => {
  it('sorts by personal base rate, including zero, without mutating the catalog', async () => {
    const wrapper = setup()
    expect(ids(wrapper)).toEqual([2, 3, 4, 5])
    await wrapper.get('[data-testid="group-rate-sort"]').setValue('asc')
    expect(ids(wrapper)).toEqual([4, 3, 5, 2])
    await wrapper.get('[data-testid="group-rate-sort"]').setValue('desc')
    expect(ids(wrapper)).toEqual([2, 3, 5, 4])
    await wrapper.get('[data-testid="group-rate-sort"]').setValue('default')
    expect(ids(wrapper)).toEqual([2, 3, 4, 5])
    expect(groups.map(group => group.id)).toEqual([1, 2, 3, 4, 5])
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('preserves filtered selections and resets a platform filter invalidated by the primary', async () => {
    const wrapper = setup()
    await wrapper.get('[data-testid="group-platform-filter"]').setValue('openai')
    expect(ids(wrapper)).toEqual([3, 4, 5])
    await wrapper.get('input[value="3"]').setValue(true)
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([[2, 3]])
    await wrapper.setProps({ modelValue: [2, 3] })
    await wrapper.get('[data-testid="group-platform-filter"]').setValue('anthropic')
    expect(wrapper.get<HTMLInputElement>('input[value="2"]').element.checked).toBe(true)
    await wrapper.setProps({ primaryGroupId: 2 })
    expect(ids(wrapper)).toEqual([1, 3, 4, 5])
    expect(wrapper.get<HTMLSelectElement>('select').element.value).toBe('')
  })

  it('counts the primary, hidden and unavailable selections while permitting removal', async () => {
    const wrapper = setup({ modelValue: [2, 99], maxGroups: 3 })
    await wrapper.get('[data-testid="group-platform-filter"]').setValue('openai')
    expect(wrapper.get<HTMLInputElement>('input[value="3"]').element.disabled).toBe(true)
    expect(wrapper.text()).toContain('keys.unavailableAdditionalGroups')
    await wrapper.get('[data-testid="group-platform-filter"]').setValue('anthropic')
    expect(wrapper.get<HTMLInputElement>('input[value="2"]').element.disabled).toBe(false)
    await wrapper.get('input[value="2"]').setValue(false)
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([[99]])
    await wrapper.get('[data-testid="clear-additional-groups"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual([[]])
  })

  it('masks owner-private names and retains peak pricing fields for normal groups', () => {
    const peak = { ...groups[2], peak_rate_enabled: true, peak_start: '18:00', peak_end: '23:00', peak_rate_multiplier: 1.4 }
    const wrapper = setup({ groups: [groups[0], peak, { ...groups[3], name: 'internal-owner-name', exclusive_owner_user_id: 7 }] })
    expect(wrapper.text()).not.toContain('internal-owner-name')
    expect(wrapper.text()).toContain('sharedPool.exclusive.ownerAccess')
    expect(wrapper.findComponent({ name: 'GroupBadge' }).props()).toMatchObject({ peakRateEnabled: true, peakStart: '18:00', peakEnd: '23:00', peakRateMultiplier: 1.4 })
  })

  it('locks every editing control while a save or catalog refresh is pending', async () => {
    const wrapper = setup({ disabled: true })
    expect(wrapper.findAll('select,input,button').every(control => control.attributes('disabled') !== undefined)).toBe(true)
    await wrapper.get('[data-testid="clear-additional-groups"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('enforces the real twenty-group cap across a filtered platform while allowing deselection', async () => {
    const catalog = Array.from({ length: 21 }, (_, index) => ({
      ...groups[0], id: index + 1, platform: index === 1 ? 'anthropic' : 'openai', name: `Group ${index + 1}`,
    })) as Group[]
    const selected = Array.from({ length: 19 }, (_, index) => index + 2)
    const wrapper = setup({ groups: catalog, modelValue: selected })
    await wrapper.get('[data-testid="group-platform-filter"]').setValue('openai')
    expect(wrapper.get<HTMLInputElement>('input[value="21"]').element.disabled).toBe(true)
    expect(wrapper.get<HTMLInputElement>('input[value="3"]').element.disabled).toBe(false)
    await wrapper.get('input[value="3"]').setValue(false)
    await wrapper.setProps({ modelValue: selected.filter(id => id !== 3) })
    expect(wrapper.get<HTMLInputElement>('input[value="21"]').element.disabled).toBe(false)
  })
})
