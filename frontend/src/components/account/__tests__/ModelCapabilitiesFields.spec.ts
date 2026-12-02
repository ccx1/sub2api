import { describe, expect, it, vi } from 'vitest'
import { defineComponent, ref } from 'vue'
import { mount } from '@vue/test-utils'
import ModelCapabilitiesFields from '../ModelCapabilitiesFields.vue'
import { applyModelCapabilitiesPatch, readModelCapabilities, type AccountModelCapabilitiesPatch } from '@/utils/accountModelCapabilities'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const mountFields = (initial: AccountModelCapabilitiesPatch = {}, options = {}) => mount(defineComponent({
  components: { ModelCapabilitiesFields },
  setup: () => ({ patch: ref(initial), options }),
  template: '<ModelCapabilitiesFields v-model="patch" v-bind="options" />'
}))

describe('model capability patches', () => {
  it('allows image model edits when only raw reasoning is inapplicable', async () => {
    const wrapper = mountFields({}, { reasoningDisabled: true })
    expect(wrapper.get('[data-testid="model-reasoning-content"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('textarea').setValue('vm-vision')
    expect(wrapper.vm.patch).toEqual({ image_input_models: ['vm-vision'] })
    expect(wrapper.text()).toContain('admin.accounts.modelCapabilities.reasoningVMHint')
    wrapper.unmount()
  })
  it('preserves old settings, deduplicates names, and clears only explicitly configured fields', async () => {
    const wrapper = mountFields()
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(wrapper.vm.patch).toEqual({})
    await wrapper.get('[data-testid="model-image-participate"]').setValue(true)
    await wrapper.get('textarea').setValue(' GPT-6.2-Sol\ngpt-6.2-sol, vision-pro ')
    expect(wrapper.vm.patch.image_input_models).toEqual(['GPT-6.2-Sol', 'vision-pro'])
    await wrapper.get('textarea').setValue('')
    expect(wrapper.vm.patch.image_input_models).toEqual([])
    await wrapper.get('[data-testid="model-reasoning-content"]').setValue('enabled')
    expect(wrapper.vm.patch.openai_chat_reasoning_content).toBe(true)
    await wrapper.get('[data-testid="model-reasoning-content"]').setValue('disabled')
    expect(wrapper.vm.patch.openai_chat_reasoning_content).toBe(false)
    await wrapper.get('[data-testid="model-reasoning-content"]').setValue('preserve')
    await wrapper.get('[data-testid="model-image-participate"]').setValue(false)
    expect(wrapper.vm.patch).toEqual({})
  })

  it('restores saved fields and hides unsupported controls', () => {
    const saved = readModelCapabilities({ image_input_models: ['image-model'], openai_chat_reasoning_content: false })
    const wrapper = mountFields(saved, { allowReasoning: false })
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('image-model')
    expect(wrapper.find('[data-testid="model-reasoning-content"]').exists()).toBe(false)
    expect(mountFields({}, { allowImage: false, allowReasoning: false }).find('fieldset').exists()).toBe(false)
  })

  it.each(['openai', 'deepseek', 'opencode_go', 'command_code'])('restricts %s patches to supported capabilities', platform => {
    const extra = { unrelated: 1, image_input_models: ['old'] } as Record<string, unknown>
    applyModelCapabilitiesPatch(platform, 'oauth', { image_input_models: [], openai_chat_reasoning_content: true }, extra)
    expect(extra).toEqual({ unrelated: 1, image_input_models: [] })
    applyModelCapabilitiesPatch(platform, 'apikey', { openai_chat_reasoning_content: false }, extra)
    expect(extra.openai_chat_reasoning_content).toBe(platform === 'openai' ? false : undefined)
    expect(readModelCapabilities({})).toEqual({})
  })

  it('keeps unsupported accounts and omitted fields unchanged', () => {
    const extra = { image_input_models: ['old'], openai_chat_reasoning_content: true }
    applyModelCapabilitiesPatch('gemini', 'apikey', { image_input_models: [], openai_chat_reasoning_content: false }, extra)
    applyModelCapabilitiesPatch('openai', 'apikey', {}, extra)
    expect(extra).toEqual({ image_input_models: ['old'], openai_chat_reasoning_content: true })
  })
})
