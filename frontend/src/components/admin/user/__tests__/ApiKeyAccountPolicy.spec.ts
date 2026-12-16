import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { AxiosError, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import ApiKeyModelPolicyDialog from '../ApiKeyModelPolicyDialog.vue'
import type { ApiKey } from '@/types'

const { showSuccess } = vi.hoisted(() => ({ showSuccess: vi.fn() }))
vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const originalAdapter = apiClient.defaults.adapter
let requests: InternalAxiosRequestConfig[] = []
enableAutoUnmount(afterEach)
beforeEach(() => { requests = []; showSuccess.mockReset(); localStorage.setItem('auth_token', 'synthetic-admin') })
afterEach(() => { apiClient.defaults.adapter = originalAdapter; localStorage.clear() })

function key(id = 17, overrides: Partial<ApiKey> = {}): ApiKey {
  return { id, name: `fixture-key-${id}`, model_mapping: { client: 'upstream' }, reasoning_effort: 'high',
    allow_long_context: false, context_token_limit: 1234, allowed_account_ids: [7], ...overrides } as ApiKey
}

function reply(config: InternalAxiosRequestConfig, data: unknown): AxiosResponse {
  expect(config.url === '/admin/accounts' || /^\/admin\/api-keys\/(17|18)$/.test(config.url ?? '')).toBe(true)
  requests.push(config)
  return { config, data: { code: 0, data }, status: 200, statusText: 'OK', headers: {} }
}

function open(apiKey = key()) {
  return mount(ApiKeyModelPolicyDialog, { props: { show: true, apiKey },
    global: { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' } } }
  })
}

function route() {
  apiClient.defaults.adapter = async config => {
    if (config.method === 'get') return reply(config, { items: [{ id: 8, name: 'fixture-account', platform: 'openai', status: 'active' }], total: 1, page: 1, page_size: 20 })
    expect(config.method).toBe('put')
    return reply(config, { api_key: key(Number(config.url?.split('/').at(-1)), JSON.parse(config.data)), auto_granted_group_access: false })
  }
}

describe('account policy dialog through real administrator adapters', () => {
  it('saves the selected account list and preserves every existing model/context field', async () => {
    route()
    const wrapper = open()
    await wrapper.get('[data-test="account-picker-toggle"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-account-id="8"]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const write = requests.find(request => request.method === 'put')!
    expect(write.url).toBe('/admin/api-keys/17')
    expect(JSON.parse(write.data)).toEqual({ allowed_account_ids: [7, 8], model_mapping: { client: 'upstream' },
      reasoning_effort: 'high', allow_long_context: false, context_token_limit: 1234 })
    expect(wrapper.emitted('updated')?.[0]?.[0]).toMatchObject({ id: 17, allowed_account_ids: [7, 8] })
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it.each([[99], undefined])('does not clear an untouched saved or legacy account field %j', async ids => {
    route()
    const wrapper = open(key(17, { allowed_account_ids: ids }))
    await wrapper.get('[data-test="reasoning-effort"]').setValue('low')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(requests).toHaveLength(1)
    expect(JSON.parse(requests[0].data)).toEqual({ model_mapping: { client: 'upstream' }, reasoning_effort: 'low', allow_long_context: false, context_token_limit: 1234 })
    expect(JSON.parse(requests[0].data)).not.toHaveProperty('allowed_account_ids')
  })

  it('requires confirmation before clearing the last saved account', async () => {
    route()
    const wrapper = open(key(17, { allowed_account_ids: [99] }))
    await wrapper.get('[data-test="account-selection"] button').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(requests).toHaveLength(0)
    expect(wrapper.get('[role="alert"]').text()).toBe('apiKeyAccountPolicy.clearRequired')
    await wrapper.get('[data-test="confirm-account-clear"]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(JSON.parse(requests[0].data)).toMatchObject({ allowed_account_ids: [], model_mapping: { client: 'upstream' }, allow_long_context: false })
  })

  it('discards a late save after switching keys and sends the next save only to the new key', async () => {
    let finish!: () => void
    apiClient.defaults.adapter = async config => {
      if (config.url === '/admin/api-keys/17') await new Promise<void>(resolve => { finish = resolve })
      return reply(config, { api_key: key(Number(config.url?.split('/').at(-1))) })
    }
    const wrapper = open()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.setProps({ apiKey: key(18, { allowed_account_ids: [18], reasoning_effort: 'low' }) })
    finish()
    await flushPromises()
    expect(wrapper.emitted('updated')).toBeUndefined()
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(showSuccess).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="account-selection"]').text()).toContain('#18')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(requests.map(request => request.url)).toEqual(['/admin/api-keys/17', '/admin/api-keys/18'])
    expect(JSON.parse(requests[1].data)).not.toHaveProperty('allowed_account_ids')
  })

  it.each(['http', 'business'])('retains the edited list and exposes a %s refusal without a success event', async failure => {
    apiClient.defaults.adapter = async config => {
      const response = reply(config, {})
      response.data = { code: 400, message: 'fixture policy refused', reason: 'INVALID_API_KEY_ACCOUNT_IDS' }
      if (failure === 'http') { response.status = 400; throw new AxiosError('fixture refusal', 'ERR_BAD_REQUEST', config, undefined, response) }
      return response
    }
    const wrapper = open()
    await wrapper.get('[data-test="reasoning-effort"]').setValue('low')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('fixture policy refused')
    expect(wrapper.get('[data-test="account-selection"]').text()).toContain('#7')
    expect((wrapper.get('[data-test="reasoning-effort"]').element as HTMLSelectElement).value).toBe('low')
    expect(wrapper.emitted('updated')).toBeUndefined()
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(showSuccess).not.toHaveBeenCalled()
    expect(requests).toHaveLength(1)
  })

  it('rejects an invalid stored account ID before an administrator API write', async () => {
    route()
    const wrapper = open(key(17, { allowed_account_ids: [0] }))
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(requests).toHaveLength(0)
    expect(wrapper.get('[role="alert"]').text()).toBe('apiKeyAccountPolicy.invalid')
  })
})
