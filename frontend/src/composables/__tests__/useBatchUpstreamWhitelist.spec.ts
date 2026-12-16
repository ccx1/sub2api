import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { AxiosError, type AxiosAdapter, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import { useBatchUpstreamWhitelist } from '../useBatchUpstreamWhitelist'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))
const originalAdapter = apiClient.defaults.adapter
let wrappers: VueWrapper[] = []
let requests: InternalAxiosRequestConfig[] = []

function response(config: InternalAxiosRequestConfig, data: unknown): AxiosResponse {
  return { config, data: { code: 0, data }, status: 200, statusText: 'OK', headers: {} }
}

function fixture(ids = [1, 2]) {
  const admin = ref<number | null>(7), open = ref(true), selection = ref(ids)
  const completed = vi.fn()
  let sync!: ReturnType<typeof useBatchUpstreamWhitelist>
  const wrapper = mount(defineComponent({ setup() {
    sync = useBatchUpstreamWhitelist({ scope: () => admin.value, dialogOpen: () => open.value,
      selection: () => selection.value, onComplete: completed })
    return () => h('div')
  } }))
  wrappers.push(wrapper)
  return { admin, open, selection, completed, sync, wrapper }
}

beforeEach(() => { requests = []; localStorage.setItem('auth_token', 'synthetic-admin-token') })
afterEach(() => { for (const wrapper of wrappers) wrapper.unmount(); wrappers = []; apiClient.defaults.adapter = originalAdapter; localStorage.clear() })

describe('batch whitelist through the real HTTP adapter', () => {
  it('keeps the original batch running after close and ignores the table selection', async () => {
    let finish!: () => void
    apiClient.defaults.adapter = (async config => {
      requests.push(config)
      if (requests.length === 1) await new Promise<void>(resolve => { finish = resolve })
      return response(config, { models: ['fixture-model'], discovery_source: 'upstream' })
    }) as AxiosAdapter
    const state = fixture([1, 2, 3])
    const running = state.sync.run()
    await flushPromises()
    state.open.value = false
    state.selection.value = [9]
    finish()
    await running
    expect(requests.map(request => request.url)).toEqual([1, 2, 3].map(id => `/admin/accounts/${id}/models/sync-upstream`))
    for (const request of requests) {
      expect(request.method).toBe('post')
      expect(JSON.parse(request.data)).toEqual({ apply: true, whitelist_only: true })
      expect(request.headers.get('Authorization')).toBe('Bearer synthetic-admin-token')
    }
    expect(state.sync.batchRows.value.map(row => row.state)).toEqual(['saved', 'saved', 'saved'])
    expect(state.completed).toHaveBeenCalledWith({ saved: 3, unchanged: 0, failed: 0, stopped: 0 }, true)
  })

  it('records business and transport failures and retries only the failed original IDs', async () => {
    let failure = true
    apiClient.defaults.adapter = (async config => {
      requests.push(config)
      if (failure && config.url?.includes('/2/')) return { ...response(config, {}), data: { code: 409, message: 'fixture refusal' } }
      if (failure && config.url?.includes('/3/')) throw new AxiosError('fixture disconnect', 'ERR_NETWORK', config)
      return response(config, { models: ['fixture-model'], applied: true, changed: !config.url?.includes('/1/') })
    }) as AxiosAdapter
    const state = fixture([1, 2, 3])
    await state.sync.run()
    expect(state.sync.batchRows.value.map(row => row.state)).toEqual(['unchanged', 'failed', 'failed'])
    state.open.value = false
    state.selection.value = [90]
    failure = false
    await state.sync.retryBatch()
    expect(requests.map(request => request.url)).toEqual([1, 2, 3, 2, 3].map(id => `/admin/accounts/${id}/models/sync-upstream`))
    expect(state.sync.batchRows.value.map(row => row.state)).toEqual(['unchanged', 'saved', 'saved'])
  })

  it.each([{}, { models: [], discovery_source: 'upstream' }, { models: ['fixture'], discovery_source: 'configured_fallback' },
    { models: ['fixture'], applied: false }, { models: ['fixture'], applied: true, skipped: 'empty' }])('does not infer a successful save from %j', async receipt => {
    apiClient.defaults.adapter = async config => response(config, receipt)
    const state = fixture([1])
    await state.sync.run()
    expect(state.sync.batchRows.value[0].state).toBe('failed')
    expect(state.completed).toHaveBeenCalledWith({ saved: 0, unchanged: 0, failed: 1, stopped: 0 }, false)
  })

  it('stops queued tasks while allowing an already submitted save to finish', async () => {
    let finish!: () => void
    apiClient.defaults.adapter = async config => {
      requests.push(config)
      await new Promise<void>(resolve => { finish = resolve })
      return response(config, { models: ['fixture'], discovery_source: 'upstream' })
    }
    const state = fixture([1, 2, 3])
    const running = state.sync.run()
    await flushPromises()
    state.sync.stop()
    finish()
    await running
    expect(requests).toHaveLength(1)
    expect(state.sync.batchRows.value.map(row => row.state)).toEqual(['saved', 'stopped', 'stopped'])
  })

  it.each(['admin', 'unmount'])('retires the batch on %s without publishing late results or continuing queued requests', async action => {
    let finish!: () => void
    apiClient.defaults.adapter = async config => {
      requests.push(config)
      await new Promise<void>(resolve => { finish = resolve })
      return response(config, { models: ['fixture'], discovery_source: 'upstream' })
    }
    const state = fixture([1, 2])
    const running = state.sync.run()
    await flushPromises()
    if (action === 'admin') state.admin.value = 8
    else state.wrapper.unmount()
    finish()
    await running
    expect(requests).toHaveLength(1)
    expect(state.sync.batchRows.value).toEqual([])
    expect(state.completed).not.toHaveBeenCalled()
    expect(state.sync.busy.value).toBe(false)
  })

  it('rejects duplicate/invalid IDs, concurrent start and a second start in the same dialog', async () => {
    apiClient.defaults.adapter = async config => { requests.push(config); return response(config, { models: ['fixture'], discovery_source: 'upstream' }) }
    for (const ids of [[1, 1], [0], [-1], []]) {
      const state = fixture(ids)
      await state.sync.run()
    }
    expect(requests).toHaveLength(0)
    const state = fixture([1])
    await Promise.all([state.sync.run(), state.sync.run()])
    await state.sync.run()
    expect(requests).toHaveLength(1)
    state.open.value = false
    state.selection.value = [2]
    state.open.value = true
    await state.sync.run()
    expect(requests.map(request => request.url)).toEqual([1, 2].map(id => `/admin/accounts/${id}/models/sync-upstream`))
  })
})
