import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'
import AccountAdoptedOptions from '../AccountAdoptedOptions.vue'
import PoolErrorGuardFields from '../PoolErrorGuardFields.vue'
import { readAdoptedOptions } from '@/utils/accountAdoptedOptions'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
const render = (props: Record<string, unknown> = {}, credentials: Record<string, unknown> = {}) => mount(defineComponent({
  components: { AccountAdoptedOptions },
  setup: () => ({ model: ref(readAdoptedOptions({}, credentials)), props }),
  template: '<AccountAdoptedOptions v-model="model" platform="openai" type="apikey" :pool-enabled="null" v-bind="props" />'
}), { global: { stubs: { CostGuardSettingsFields: true, ProbePenaltySettings: true, QwenVideoSettings: true, NewFeatureBadge: true } } })

describe('pool guard and video configuration fields', () => {
  it('shows default-off protection, numeric fields, explicit disable and disabled-state behavior', async () => {
    const wrapper = render()
    expect(wrapper.get('[data-testid="pool-guard-enabled"]').attributes('aria-checked')).toBe('false')
    await wrapper.get('[data-testid="pool-guard-enabled"]').trigger('click')
    await wrapper.get('[data-testid="pool-guard-threshold_percent"]').setValue(70)
    expect(wrapper.getComponent(PoolErrorGuardFields).props('modelValue')).toMatchObject({ enabled: true, threshold_percent: 70, window_minutes: 5, min_samples: 20 })
    await wrapper.get('[data-testid="adopted-pool-mode"]').setValue('disabled')
    expect(wrapper.find('[data-testid="pool-error-guard"]').exists()).toBe(false)
    await wrapper.get('[data-testid="adopted-pool-mode"]').setValue('preserve')
    expect(wrapper.find('[data-testid="pool-error-guard"]').exists()).toBe(true)
    wrapper.unmount()
    const disabled = render({ disabled: true })
    const guard = disabled.getComponent(PoolErrorGuardFields)
    await guard.get('[data-testid="pool-guard-enabled"]').trigger('click')
    expect(guard.emitted('update:modelValue')).toBeUndefined()
    disabled.unmount()
  })
  it('shows video paths only for enabled OpenAI video capability and preserves saved values', async () => {
    const wrapper = render({}, { openai_capabilities: ['videos'], openai_video_create_path: '/v1/videos/generations' })
    expect((wrapper.get('[data-testid="openai-video-create-path"]').element as HTMLSelectElement).value).toBe('/v1/videos/generations')
    await wrapper.get('[data-testid="openai-video-create-path"]').setValue('/v1/videos')
    expect(wrapper.getComponent(AccountAdoptedOptions).props('modelValue')).toMatchObject({ openai_video_create_path: '/v1/videos', openai_video_create_path_modified: true })
    wrapper.unmount()
    for (const props of [{ platform: 'qwen' }, { type: 'oauth' }]) {
      const hidden = render(props, { openai_capabilities: ['videos'] })
      expect(hidden.find('[data-testid="openai-video-create-path"]').exists()).toBe(false)
      hidden.unmount()
    }
  })
})
