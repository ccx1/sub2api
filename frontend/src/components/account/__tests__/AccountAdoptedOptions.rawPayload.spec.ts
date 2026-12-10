import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountAdoptedOptions from '../AccountAdoptedOptions.vue'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
const render = (props = {}, modelValue = {}) => mount(AccountAdoptedOptions, {
  props: { platform: 'anthropic', type: 'apikey', modelValue, ...props },
  global: { stubs: { CostGuardSettingsFields: true, ProbePenaltySettings: true, QwenVideoSettings: true } }
})
describe('raw Anthropic payload opt-in field', () => {
  it('starts disabled by policy and emits an explicit independent patch when selected', async () => {
    const wrapper = render()
    expect((wrapper.get('[data-testid="anthropic-payload-passthrough"]').element as HTMLInputElement).checked).toBe(false)
    await wrapper.get('[data-testid="anthropic-payload-passthrough"]').setValue(true)
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([{ anthropic_payload_passthrough: true, anthropic_payload_passthrough_modified: true }])
    expect(wrapper.text()).toContain('admin.accounts.anthropic.rawPayloadHint')
    wrapper.unmount()
  })
  it('does not expose raw mode on OAuth or unrelated platforms', () => {
    for (const props of [{ type: 'oauth' }, { platform: 'openai' }]) {
      const wrapper = render(props)
      expect(wrapper.find('[data-testid="anthropic-payload-passthrough"]').exists()).toBe(false)
      wrapper.unmount()
    }
  })
  it('preserves unrelated options and suppresses disabled writes', async () => {
    const wrapper = render({ disabled: true }, { unrelated: 'keep', anthropic_payload_passthrough: true })
    await wrapper.get('[data-testid="anthropic-payload-passthrough"]').trigger('change')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    wrapper.unmount()
  })
})
