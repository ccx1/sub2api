import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountAdoptedOptions from '../AccountAdoptedOptions.vue'
import { applyAdoptedOptions, readAdoptedOptions } from '@/utils/accountAdoptedOptions'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const render = (modelValue: Record<string, unknown> = {}, type = 'apikey') => mount(AccountAdoptedOptions, {
  props: { platform: 'anthropic', type, modelValue },
  global: { stubs: { CostGuardSettingsFields: true, ProbePenaltySettings: true, QwenVideoSettings: true } }
})

describe('Claude recovery explicit opt in', () => {
  it('keeps old accounts off and writes only an explicit recovery change', async () => {
    expect(readAdoptedOptions().claude_tool_text_recovery).toBe(false)
    const wrapper = render()
    await wrapper.get('[data-testid="claude-tool-text-recovery"]').setValue(true)
    const options = wrapper.emitted('update:modelValue')![0][0] as Record<string, unknown>
    const extra = { unrelated: 'keep' } as Record<string, unknown>
    applyAdoptedOptions('anthropic', 'apikey', options, extra, {})
    expect(extra).toEqual({ unrelated: 'keep', claude_tool_text_recovery: true })
    wrapper.unmount()
  })
  it('disables recovery on raw payload and explicitly clears it when raw is enabled', async () => {
    const raw = render({ anthropic_payload_passthrough: true })
    expect(raw.get('[data-testid="claude-tool-text-recovery"]').attributes('disabled')).toBeDefined()
    raw.unmount()
    const wrapper = render({ claude_tool_text_recovery: true })
    await wrapper.get('[data-testid="anthropic-payload-passthrough"]').setValue(true)
    expect(wrapper.emitted('update:modelValue')![0][0]).toMatchObject({
      anthropic_payload_passthrough: true, claude_tool_text_recovery: false, claude_tool_text_recovery_modified: true
    })
    wrapper.unmount()
  })
  it('does not expose or persist the option on OAuth', () => {
    const wrapper = render({}, 'oauth')
    expect(wrapper.find('[data-testid="claude-tool-text-recovery"]').exists()).toBe(false)
    const extra = {}
    applyAdoptedOptions('anthropic', 'oauth', { claude_tool_text_recovery: true, claude_tool_text_recovery_modified: true }, extra, {})
    expect(extra).toEqual({})
    wrapper.unmount()
  })
})
