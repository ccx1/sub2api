import { defineComponent } from 'vue'
import { createPinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import MonitorFormDialog from '@/components/admin/monitor/MonitorFormDialog.vue'
import { channelMonitorAPI, type ChannelMonitor } from '@/api/admin/channelMonitor'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'

const mocks = vi.hoisted(() => ({ post: vi.fn(), put: vi.fn(), showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { post: mocks.post, put: mocks.put } }))
vi.mock('@/api/admin', async () => ({
  adminAPI: {
    channelMonitor: (await import('@/api/admin/channelMonitor')).channelMonitorAPI,
    channelMonitorTemplate: { list: vi.fn().mockResolvedValue({ items: [] }) },
    accounts: { list: vi.fn().mockResolvedValue({ items: [] }), getById: vi.fn() },
  },
}))
vi.mock('@/api/keys', () => ({ keysAPI: { list: vi.fn() } }))
vi.mock('@/api/groups', () => ({ userGroupsAPI: { getUserGroupRates: vi.fn() } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: null, showError: mocks.showError, showSuccess: mocks.showSuccess }) }))
vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))

const advanced = defineComponent({
  emits: ['update:bodyOverrideMode'],
  template: '<div><button type="button" data-testid="replace-mode" @click="$emit(\'update:bodyOverrideMode\', \'replace\')">replace</button><button type="button" data-testid="merge-mode" @click="$emit(\'update:bodyOverrideMode\', \'merge\')">merge</button></div>',
})
const base = {
  id: 42, name: 'fixture', provider: 'openai', api_mode: 'chat_completions', stream: true,
  check_mode: 'probe', endpoint: 'https://fixture.invalid', primary_model: 'gpt-test', extra_models: [],
  account_id: null, interval_seconds: 60, enabled: true,
} as ChannelMonitor
const wrappers: ReturnType<typeof mount>[] = []
function render(monitor: ChannelMonitor | null = base) {
  const wrapper = mount(MonitorFormDialog, {
    props: { show: true, monitor },
    global: { plugins: [createPinia()], stubs: {
      BaseDialog: defineComponent({ props: { show: Boolean }, template: '<div v-if="show"><slot /><slot name="footer" /></div>' }),
      Select: true, ModelTagInput: true, MonitorKeyPickerDialog: true, MonitorAdvancedRequestConfig: advanced,
    } },
  })
  wrappers.push(wrapper)
  return wrapper
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}
const toggle = '[data-testid="monitor-stream-probe"]'
const submit = '#channel-monitor-form'

describe('MonitorFormDialog stream probe through the real API adapter', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    sessionStorage.clear()
    localStorage.setItem('auth_user', JSON.stringify({ id: 7 }))
    mocks.post.mockResolvedValue({ data: base })
    mocks.put.mockResolvedValue({ data: base })
  })
  afterEach(() => wrappers.splice(0).forEach((wrapper) => wrapper.unmount()))

  it('defaults off for new/legacy monitors and saves explicit opt-in without parent submission', async () => {
    const wrapper = render(null)
    await flushPromises()
    expect(wrapper.get<HTMLButtonElement>(toggle).element.disabled).toBe(true)
    await wrapper.get('[data-testid="monitor-provider-openai"]').trigger('click')
    await wrapper.findAll('input[type="text"]')[0].setValue('created')
    await wrapper.get('[data-testid="monitor-primary-model"]').setValue('gpt-test')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    await wrapper.get(toggle).trigger('click')
    await wrapper.get(submit).trigger('submit')
    await flushPromises()
    expect(mocks.post).toHaveBeenCalledWith('/admin/channel-monitors', expect.objectContaining({ stream: true, provider: 'openai', check_mode: 'probe' }))
    expect(wrapper.emitted('saved')).toHaveLength(1)
    await wrapper.setProps({ monitor: { ...base, stream: undefined } })
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
  })

  it('loads saved true and sends explicit false when disabled', async () => {
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('true')
    await wrapper.get(toggle).trigger('click')
    await wrapper.get(submit).trigger('submit')
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledWith('/admin/channel-monitors/42', expect.objectContaining({ stream: false }))
    expect(mocks.put.mock.calls[0][1]).not.toHaveProperty('api_key')
  })

  it('clears opt-in on provider and check-mode changes and does not silently re-enable it', async () => {
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid="monitor-provider-grok"]').trigger('click')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    await wrapper.get(toggle).trigger('click')
    await wrapper.get('[data-testid="monitor-check-mode-quota"]').trigger('click')
    expect(wrapper.find(toggle).exists()).toBe(false)
    await wrapper.get('[data-testid="monitor-check-mode-probe"]').trigger('click')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    await wrapper.get('[data-testid="monitor-provider-gemini"]').trigger('click')
    expect(wrapper.get<HTMLButtonElement>(toggle).element.disabled).toBe(true)
    await wrapper.get('[data-testid="monitor-provider-openai"]').trigger('click')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
  })

  it('clears and disables stream mode for replace without touching the custom body', async () => {
    const body = { stream: true, messages: [{ role: 'user', content: 'fixed' }] }
    const wrapper = render({ ...base, body_override: body, body_override_mode: 'merge' })
    await flushPromises()
    await wrapper.get('[data-testid="replace-mode"]').trigger('click')
    expect(wrapper.get<HTMLButtonElement>(toggle).element.disabled).toBe(true)
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    expect(wrapper.text()).toContain('admin.channelMonitor.form.streamProbeReplace')
    await wrapper.get(submit).trigger('submit')
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledWith('/admin/channel-monitors/42', expect.objectContaining({ stream: false, body_override_mode: 'replace', body_override: body }))
    await wrapper.get('[data-testid="merge-mode"]').trigger('click')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
  })

  it('clears stream opt-in when switching API mode and supports explicit re-enabling', async () => {
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid="monitor-api-mode-responses"]').trigger('click')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    await wrapper.get(toggle).trigger('click')
    await wrapper.get(submit).trigger('submit')
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledWith('/admin/channel-monitors/42', expect.objectContaining({ stream: true, api_mode: 'responses' }))
  })

  it('loads and saves the Ollama OpenAI-compatible streaming probe', async () => {
    const wrapper = render({ ...base, provider: 'ollama_cloud', primary_model: 'fixture-model' })
    await flushPromises()
    expect(wrapper.get<HTMLButtonElement>(toggle).element.disabled).toBe(false)
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('true')
    await wrapper.get(submit).trigger('submit')
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledWith('/admin/channel-monitors/42', expect.objectContaining({ stream: true, provider: 'ollama_cloud', api_mode: 'chat_completions' }))
  })

  it('preserves stream on server-side duplication and exposes the copied state', async () => {
    const copy = await channelMonitorAPI.duplicate(42)
    expect(copy.stream).toBe(true)
    expect(mocks.post).toHaveBeenCalledWith('/admin/channel-monitors/42/duplicate', undefined, expect.objectContaining({ headers: { 'Idempotency-Key': expect.any(String) } }))
    const wrapper = render(copy)
    await flushPromises()
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('true')
  })

  it('dismisses only this user notice and keeps the dismiss button out of form submission', async () => {
    const wrapper = render()
    await flushPromises()
    const badge = wrapper.get('[data-testid="new-feature-badge"]')
    expect(badge.attributes('data-notice-id')).toBe(NEW_FEATURE_NOTICES.channelMonitorStreamProbe)
    await badge.trigger('click')
    expect(wrapper.find('[data-testid="new-feature-badge"]').exists()).toBe(false)
    expect(mocks.put).not.toHaveBeenCalled()
    expect(localStorage.getItem('sub2api:new-feature-notices:v1:7')).toContain(NEW_FEATURE_NOTICES.channelMonitorStreamProbe)
  })

  it('locks duplicate submits, preserves a failed edit and ignores stale save completion', async () => {
    const wrapper = render()
    await flushPromises()
    mocks.put.mockRejectedValueOnce(new Error('failed'))
    await wrapper.get(submit).trigger('submit')
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalled()
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('true')
    const pending = deferred<{ data: ChannelMonitor }>()
    mocks.put.mockReturnValueOnce(pending.promise)
    await wrapper.get(submit).trigger('submit')
    await wrapper.get(submit).trigger('submit')
    expect(mocks.put).toHaveBeenCalledTimes(2)
    await wrapper.setProps({ monitor: { ...base, id: 43, stream: false } })
    pending.resolve({ data: base })
    await flushPromises()
    expect(wrapper.emitted('saved')).toBeUndefined()
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    expect(mocks.showSuccess).not.toHaveBeenCalled()
  })
})
