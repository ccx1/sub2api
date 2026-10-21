import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import CPSProfileSettings from '../CPSProfileSettings.vue'
import type { OpenAICPSProfile } from '@/utils/openaiCPSProfile'

const make = (modelValue: OpenAICPSProfile | null = null) => mount(CPSProfileSettings, {
  props: { modelValue },
  global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } })] }
})

describe('CPS profile settings', () => {
	 it('allows verified Linux automatic profiles and limits unavailable macOS x86_64', () => {
	   const linux = make({ client: 'desktop', platform: 'linux', versionMode: 'latest', arch: 'x86_64' })
	   expect(linux.text()).not.toContain('admin.accounts.openai.cpsProfile.automaticLimited')
	   const mac = make({ client: 'desktop', platform: 'macos', versionMode: 'latest', arch: 'x86_64' })
	   expect(mac.text()).toContain('admin.accounts.openai.cpsProfile.automaticLimited')
	 })
  it('enables the source Desktop default without introducing fixed mixed versions', async () => {
    const wrapper = make()
    await wrapper.find('[role="switch"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([{ client: 'desktop', platform: 'macos', versionMode: 'latest' }])
  })
  it('blocks an unapplied JSON draft and invalid custom headers', async () => {
    const wrapper = make({ client: 'desktop', platform: 'macos', versionMode: 'latest' })
    await wrapper.find('textarea').setValue('{bad')
    expect(wrapper.emitted('update:error')?.at(-1)).toEqual(['admin.accounts.openai.cpsProfile.unappliedJSON'])
    await wrapper.find('button.btn-secondary').trigger('click')
    expect(wrapper.emitted('update:error')?.at(-1)).toEqual(['admin.accounts.openai.cpsProfile.invalidJSON'])
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })
  it('applies only validated advanced configuration and returns its paired Core fields', async () => {
    const wrapper = make({ client: 'desktop', platform: 'macos', versionMode: 'latest' })
    const custom = { mode: 'custom' as const, userAgent: 'codex_exec/0.155.0 (Linux 6.8.0; x86_64) unknown' }
    await wrapper.find('textarea').setValue(JSON.stringify(custom))
    await wrapper.find('button.btn-secondary').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([custom])
    expect(wrapper.emitted('update:error')?.at(-1)).toEqual([null])
  })
  it('keeps disabled state on all native controls through fieldset', async () => {
    const wrapper = make()
    await wrapper.setProps({ disabled: true })
    expect(wrapper.find('fieldset').attributes('disabled')).toBeDefined()
  })
})
