import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { AxiosError, type AxiosAdapter, type InternalAxiosRequestConfig } from 'axios'
import { apiClient } from '../client'
import { getOAuthAddressPolicy, saveOAuthAddressPolicy, type OAuthAddressEndpoint } from '../admin/oauthAddressPolicy'

const originalAdapter = apiClient.defaults.adapter
const path = '/admin/settings/oauth-address-policy'
let seen: InternalAxiosRequestConfig[]
let saved: OAuthAddressEndpoint

function response(config: InternalAxiosRequestConfig, data: unknown) {
  return { config, data, status: 200, statusText: 'OK', headers: {} }
}

beforeEach(() => {
  seen = []
  saved = { key: 'openai.responses', platform: 'openai', default_url: 'https://chatgpt.com/backend-api/codex/responses', current_url: 'https://current.example/responses', configured: true, history: [] }
  localStorage.setItem('auth_token', 'test-admin-token')
  const adapter: AxiosAdapter = async config => {
    seen.push(config)
    if (config.url !== path) throw new Error(`Unmodeled destination: ${config.url}`)
    if (config.method === 'get') return response(config, { code: 0, data: { endpoints: [saved] } })
    if (config.method !== 'put') throw new Error(`Unmodeled method: ${config.method}`)
    const change = JSON.parse(config.data as string) as { key: string; url: string }
    if (change.key !== saved.key) return response(config, { code: 400, message: 'Unknown endpoint' })
    const previous = saved.current_url
    saved = { ...saved, current_url: change.url || saved.default_url, configured: !!change.url, history: [{ url: previous, used_at: '2026-12-05T10:00:00Z' }, ...saved.history] }
    return response(config, { code: 0, data: saved })
  }
  apiClient.defaults.adapter = adapter
})
afterEach(() => {
  apiClient.defaults.adapter = originalAdapter
  localStorage.removeItem('auth_token')
})

describe('OAuth address policy HTTP adapter contract', () => {
  it('writes a full URL and reads its saved value/history through the real client', async () => {
    const initial = await getOAuthAddressPolicy()
    const previous = initial.endpoints[0]!.current_url
    const change = { key: saved.key, url: 'https://replacement.example/base/responses?route=one&mode=full', history: [{ url: 'https://forged.example', used_at: '' }] }
    const updated = await saveOAuthAddressPolicy(change)
    const loaded = await getOAuthAddressPolicy()
    expect(updated.current_url).toBe(change.url)
    expect(loaded.endpoints[0]).toEqual(updated)
    expect(loaded.endpoints[0]!.history).toEqual([{ url: previous, used_at: '2026-12-05T10:00:00Z' }])
    expect(seen.map(request => request.method)).toEqual(['get', 'put', 'get'])
    expect(JSON.parse(seen[1]!.data as string)).toEqual({ key: change.key, url: change.url })
    expect(seen[1]!.headers.Authorization).toBe('Bearer test-admin-token')
  })

  it('sends an explicit empty URL when restoring default routing', async () => {
    const updated = await saveOAuthAddressPolicy({ key: saved.key, url: '' })
    expect(JSON.parse(seen[0]!.data as string)).toEqual({ key: saved.key, url: '' })
    expect(updated.configured).toBe(false)
    expect((await getOAuthAddressPolicy()).endpoints[0]!.current_url).toBe(saved.default_url)
  })

  it('rejects business errors without overwriting the previously saved URL', async () => {
    const previous = saved.current_url
    await expect(saveOAuthAddressPolicy({ key: 'unknown.endpoint', url: 'https://unknown.example/path' })).rejects.toMatchObject({ code: 400, message: 'Unknown endpoint' })
    expect((await getOAuthAddressPolicy()).endpoints[0]!.current_url).toBe(previous)
  })

  it('propagates transport failure through the real client', async () => {
    apiClient.defaults.adapter = async config => { throw new AxiosError('fixture unavailable', 'ERR_NETWORK', config) }
    await expect(getOAuthAddressPolicy()).rejects.toMatchObject({ message: expect.any(String) })
  })
})
