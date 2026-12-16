import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type AxiosAdapter, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import { list } from '@/api/admin/accounts'
import { updateApiKeyModelPolicy } from '@/api/admin/apiKeys'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))
const originalAdapter = apiClient.defaults.adapter
let requests: InternalAxiosRequestConfig[]
const policy = { model_mapping: { visible: 'upstream' }, reasoning_effort: 'high', allow_long_context: false, context_token_limit: 1000 }

function respond(data: unknown, status = 200): AxiosAdapter {
  return async config => {
    requests.push(config)
    expect(['/admin/accounts', '/admin/api-keys/17']).toContain(config.url)
    const response = { config, data, status, statusText: 'fixture', headers: {} }
    if (status >= 400) throw new AxiosError('fixture refusal', 'ERR_BAD_RESPONSE', config, undefined, response)
    return response
  }
}

beforeEach(() => { requests = []; localStorage.setItem('auth_token', 'synthetic-admin') })
afterEach(() => { apiClient.defaults.adapter = originalAdapter; localStorage.clear() })

describe('administrator account policy HTTP contract', () => {
  it('preserves explicit account-page parameters and cancellation through the real accounts adapter', async () => {
    const result = { items: [{ id: 21, name: 'fixture' }], total: 41, page: 2, page_size: 20 }
    apiClient.defaults.adapter = respond({ code: 0, data: result })
    const controller = new AbortController()
    expect(await list(2, 20, { search: 'fixture', lite: 'true' }, { signal: controller.signal })).toEqual(result)
    expect(requests[0]).toMatchObject({ method: 'get', url: '/admin/accounts', params: { page: 2, page_size: 20, search: 'fixture', lite: 'true' } })
    expect(requests[0].signal).toBe(controller.signal)
    expect(requests[0].headers.get('Authorization')).toBe('Bearer synthetic-admin')
  })

  it.each([[7, 8], []])('writes an explicit account constraint %j without losing existing policy fields', async ids => {
    const saved = { id: 17, allowed_account_ids: ids, ...policy }
    apiClient.defaults.adapter = respond({ code: 0, data: { api_key: saved, auto_granted_group_access: false } })
    expect((await updateApiKeyModelPolicy(17, { ...policy, allowed_account_ids: ids })).api_key).toEqual(saved)
    expect(requests[0].method).toBe('put')
    expect(requests[0].url).toBe('/admin/api-keys/17')
    expect(JSON.parse(requests[0].data)).toEqual({ ...policy, allowed_account_ids: ids })
  })

  it('omits an untouched account constraint rather than serializing an empty list', async () => {
    apiClient.defaults.adapter = respond({ code: 0, data: { api_key: { id: 17, allowed_account_ids: [99] } } })
    await updateApiKeyModelPolicy(17, policy)
    expect(JSON.parse(requests[0].data)).toEqual(policy)
    expect(JSON.parse(requests[0].data)).not.toHaveProperty('allowed_account_ids')
  })

  it.each([200, 400])('preserves policy refusal details at HTTP %i without a retry or success result', async status => {
    apiClient.defaults.adapter = respond({ code: 400, message: 'fixture account constraint refused', reason: 'INVALID_API_KEY_ACCOUNT_IDS' }, status)
    await expect(updateApiKeyModelPolicy(17, { ...policy, allowed_account_ids: [99] })).rejects.toMatchObject({ status, message: 'fixture account constraint refused' })
    expect(requests).toHaveLength(1)
  })
})
