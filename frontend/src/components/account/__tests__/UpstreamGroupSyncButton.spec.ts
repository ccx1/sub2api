import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, ref } from 'vue'
import UpstreamGroupSyncButton from '../UpstreamGroupSyncButton.vue'
import type { UpstreamGroupSource } from '@/api/admin/accounts'

const mocks = vi.hoisted(() => ({ preview: vi.fn(), info: vi.fn(), error: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { previewUpstreamGroup: mocks.preview } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showInfo: mocks.info, showError: mocks.error }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function deferred() {
  let resolve!: (value: { name?: string; notes?: string }) => void
  let reject!: (reason: Error) => void
  const promise = new Promise<{ name?: string; notes?: string }>((done, fail) => { resolve = done; reject = fail })
  return { promise, resolve, reject }
}

function mountButton(source: UpstreamGroupSource | null = { account_id: 7 }) {
  const state = { name: ref('local'), notes: ref('local notes'), source: ref(source) }
  const Host = defineComponent({ setup: () => () => h(UpstreamGroupSyncButton, {
    source: state.source.value, name: state.name.value, notes: state.notes.value,
    'onUpdate:name': value => { state.name.value = value },
    'onUpdate:notes': value => { state.notes.value = value }
  }) })
  return { wrapper: mount(Host), state }
}

describe('UpstreamGroupSyncButton', () => {
  beforeEach(() => vi.clearAllMocks())

  it('keeps automatic policy controls available while hiding unauthorized manual previews', async () => {
    const wrapper = mount(UpstreamGroupSyncButton, { props: {
      source: { account_id: 7 }, name: 'local', notes: '', allowAuto: true, allowPreview: false
    } })
    expect(wrapper.find('button[title]').exists()).toBe(false)
    expect(wrapper.find('button:not([role="switch"])').exists()).toBe(false)
    expect(wrapper.find('[data-testid="upstream-billing-group-sync"]').exists()).toBe(true)
    expect(mocks.preview).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps fields missing from the response and locks duplicate requests', async () => {
    const request = deferred()
    mocks.preview.mockReturnValue(request.promise)
    const { wrapper, state } = mountButton()
    const button = wrapper.get('button')
    await button.trigger('click')
    await button.trigger('click')
    expect(mocks.preview).toHaveBeenCalledTimes(1)
    expect(button.attributes('disabled')).toBeDefined()
    request.resolve({ name: 'upstream group' })
    await flushPromises()
    expect(state.name.value).toBe('upstream group')
    expect(state.notes.value).toBe('local notes')
    expect(button.attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  it('preserves manual edits made while the preview is pending', async () => {
    const request = deferred()
    mocks.preview.mockReturnValue(request.promise)
    const { wrapper, state } = mountButton()
    await wrapper.get('button').trigger('click')
    state.name.value = 'manual name'
    request.resolve({ name: 'upstream', notes: 'new notes' })
    await flushPromises()
    expect(state.name.value).toBe('manual name')
    expect(state.notes.value).toBe('new notes')
    wrapper.unmount()
  })

  it('aborts stale sources and never applies their eventual response', async () => {
    const request = deferred()
    mocks.preview.mockReturnValue(request.promise)
    const { wrapper, state } = mountButton()
    await wrapper.get('button').trigger('click')
    const signal = mocks.preview.mock.calls[0][1] as AbortSignal
    state.source.value = { account_id: 8 }
    await flushPromises()
    expect(signal.aborted).toBe(true)
    request.resolve({ name: 'stale group', notes: 'stale notes' })
    await flushPromises()
    expect(state.name.value).toBe('local')
    expect(state.notes.value).toBe('local notes')
    wrapper.unmount()
  })

  it('keeps text on empty or failed responses and allows retry', async () => {
    mocks.preview.mockResolvedValueOnce({}).mockRejectedValueOnce(new Error('unavailable'))
    const { wrapper, state } = mountButton()
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(mocks.info).toHaveBeenCalledWith('admin.accounts.upstreamBilling.groupUnavailable')
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(mocks.error).toHaveBeenCalledWith('admin.accounts.upstreamBilling.groupFailed')
    expect(state.name.value).toBe('local')
    expect(state.notes.value).toBe('local notes')
    expect(wrapper.get('button').attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  it('disables missing credentials and aborts in-flight requests on unmount', async () => {
    const empty = mountButton(null)
    expect(empty.wrapper.get('button').attributes('disabled')).toBeDefined()
    empty.wrapper.unmount()
    mocks.preview.mockReturnValue(deferred().promise)
    const { wrapper } = mountButton()
    await wrapper.get('button').trigger('click')
    const signal = mocks.preview.mock.calls[0][1] as AbortSignal
    wrapper.unmount()
    expect(signal.aborted).toBe(true)
  })
})
