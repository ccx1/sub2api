import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import OpenAIUploadTimeoutSettings from '../OpenAIUploadTimeoutSettings.vue'
import { openAIUploadTimeoutError } from '@/utils/openaiHTTPBudget'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('OpenAI upload timeout', () => {
  it('distinguishes inheritance, disabled and custom values', async () => {
    const wrapper = mount(OpenAIUploadTimeoutSettings, { props: { modelValue: null } })
    expect(wrapper.get('select').element.value).toBe('inherit')
    await wrapper.get('select').setValue('disabled')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([0])
    await wrapper.setProps({ modelValue: 0 })
    await wrapper.get('select').setValue('custom')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([60])
    await wrapper.setProps({ modelValue: 120 })
    await wrapper.get('input').setValue('1800')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([1800])
    await wrapper.get('select').setValue('inherit')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([null])
    wrapper.unmount()
  })
  it('rejects invalid seconds without treating zero as missing', () => {
    for (const value of [-1, 1801, 0.5, Number.NaN]) expect(openAIUploadTimeoutError(value)).toBeTruthy()
    for (const value of [null, 0, 1800]) expect(openAIUploadTimeoutError(value)).toBeNull()
  })
})
