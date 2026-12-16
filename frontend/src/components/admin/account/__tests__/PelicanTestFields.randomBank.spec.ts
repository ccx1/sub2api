import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PelicanTestFields from '../PelicanTestFields.vue'
import type { PelicanTestConfig } from '@/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const select = { props: ['modelValue', 'options'], emits: ['update:modelValue'], template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><option v-for="option in options" :value="option.value">{{ option.label }}</option></select>' }
const initial: PelicanTestConfig = { question_kind: 'pelican', prompt: 'legacy fixed drawing', reasoning_effort: 'medium', parallel_count: 2 }
function open(value = initial) {
  return mount(PelicanTestFields, { props: { modelValue: value }, global: { stubs: { Select: select, Input: true, TextArea: { template: '<textarea />' } } } })
}

describe('SVG question source selector', () => {
  it('keeps old fixed prompts until random mode is explicitly selected', async () => {
    const wrapper = open()
    expect(wrapper.find('textarea').exists()).toBe(true)
    await wrapper.get('[data-test="pelican-prompt-mode"]').setValue('random')
    const emitted = wrapper.emitted('update:modelValue')![0]![0] as PelicanTestConfig
    expect(emitted).toMatchObject({ question_kind: 'pelican', prompt_mode: 'random', prompt: '', parallel_count: 2 })
    await wrapper.setProps({ modelValue: emitted })
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(wrapper.text()).toContain('pelicanQuestionBank.roundHint')
    expect(initial.prompt).toBe('legacy fixed drawing')
  })
  it('switching to candy clears SVG metadata and restores its fixed prompt', async () => {
    const wrapper = open({ ...initial, prompt_mode: 'random', pelican_question: { id: 'q', version: 'v1', round_id: 'round', source: 'test', prompt: 'draw', criteria: [] } })
    await wrapper.findAll('select')[0]!.setValue('candy')
    const emitted = wrapper.emitted('update:modelValue')![0]![0] as PelicanTestConfig
    expect(emitted.question_kind).toBe('candy')
    expect(emitted.prompt_mode).toBe('custom')
    expect(emitted.pelican_question).toBeUndefined()
    expect(emitted.prompt).toContain('糖果')
  })
})
