import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import QualityModelShortcuts from '../QualityModelShortcuts.vue'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('quality shortcuts', () => {
  it('isolates custom models by administrator and validates saved entries', async () => {
    localStorage.clear()
    const wrapper = mount(QualityModelShortcuts, { props: { userId: 1, selectedModels: ['gpt-6-astra'] } })
    expect(wrapper.get('[data-testid="quality-model-shortcut"]').attributes('disabled')).toBeDefined()
    await wrapper.get('textarea').setValue('model-a, model-b\nmodel-a')
    await wrapper.get('[data-testid="quality-save-model-shortcuts"]').trigger('click')
    expect(JSON.parse(localStorage.getItem('sub2api-quality-model-shortcuts:1')!)).toEqual(['model-a', 'model-b'])
    await wrapper.setProps({ userId: 2 })
    expect(wrapper.text()).not.toContain('model-a')
    await wrapper.get('textarea').setValue('x'.repeat(101))
    await wrapper.get('[data-testid="quality-save-model-shortcuts"]').trigger('click')
    expect(wrapper.get('[role="alert"]').text()).toBe('qualityOps.modelShortcutTooLong')
    wrapper.unmount()
  })
})
