import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import ProbePenaltySettings from '../ProbePenaltySettings.vue'
import QwenVideoSettings from '../QwenVideoSettings.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('media billing settings', () => {
  it('requires an explicit minimum and clears it when disabled', async () => {
    const wrapper = mount(ProbePenaltySettings, { props: { modelValue: { enabled: false, minimum_charge: 0 } } })
    expect(wrapper.find('[data-testid="probe-penalty-minimum"]').exists()).toBe(false)
    await wrapper.get('input[type="checkbox"]').setValue(true)
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([{ enabled: true, minimum_charge: 0.001 }])
    await wrapper.setProps({ modelValue: { enabled: true, minimum_charge: 0.001 } })
    await wrapper.get('input[type="number"]').setValue('0.04')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([{ enabled: true, minimum_charge: 0.04 }])
    await wrapper.get('input[type="checkbox"]').setValue(false)
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([{ enabled: false, minimum_charge: 0 }])
    wrapper.unmount()
  })

  it('does not silently turn an empty minimum into zero or allow edits while disabled', async () => {
    const wrapper = mount(ProbePenaltySettings, { props: { modelValue: { enabled: true, minimum_charge: 0.001 } } })
    await wrapper.get('input[type="number"]').setValue('')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([{ enabled: true, minimum_charge: Number.NaN }])
    await wrapper.setProps({ disabled: true })
    const count = wrapper.emitted('update:modelValue')?.length
    await wrapper.get('input[type="number"]').setValue('0.1')
    expect(wrapper.emitted('update:modelValue')?.length).toBe(count)
    wrapper.unmount()
  })

  it('keeps supplier protocol explicit and explains fixed-duration restrictions', async () => {
    const wrapper = mount(QwenVideoSettings)
    expect(wrapper.get('select').element.value).toBe('openai')
    await wrapper.get('select').setValue('dashscope')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['dashscope'])
    await wrapper.setProps({ modelValue: 'fixed_duration' })
    expect(wrapper.text()).toContain('admin.accounts.qwenVideo.fixedDurationHint')
    await wrapper.setProps({ disabled: true })
    const count = wrapper.emitted('update:modelValue')?.length
    await wrapper.get('select').setValue('openai')
    expect(wrapper.emitted('update:modelValue')?.length).toBe(count)
    wrapper.unmount()
  })
})
