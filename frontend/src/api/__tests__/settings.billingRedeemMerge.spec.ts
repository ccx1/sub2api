import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AxiosAdapter, InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import { getSettings, updateSettings } from '@/api/admin/settings'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))

const originalAdapter = apiClient.defaults.adapter
afterEach(() => { apiClient.defaults.adapter = originalAdapter })

function response(config: InternalAxiosRequestConfig, data: unknown) {
  return { config, data, status: 200, statusText: 'OK', headers: {} }
}

describe('billing merge settings API contract', () => {
  it('sends explicit false and returns the persisted setting through the real client', async () => {
    let merged = true
    const requests: { method: string; body: unknown }[] = []
    const adapter: AxiosAdapter = async (config) => {
      if (config.url !== '/admin/settings') throw new Error('Unexpected request')
      const body = config.data ? JSON.parse(config.data as string) : undefined
      requests.push({ method: config.method!, body })
      if (config.method === 'put') merged = body.billing_redeem_merged
      return response(config, { code: 0, data: { billing_redeem_merged: merged } })
    }
    apiClient.defaults.adapter = adapter

    expect((await getSettings()).billing_redeem_merged).toBe(true)
    expect((await updateSettings({ billing_redeem_merged: false })).billing_redeem_merged).toBe(false)
    expect((await getSettings()).billing_redeem_merged).toBe(false)
    expect(requests).toEqual([
      { method: 'get', body: undefined },
      { method: 'put', body: { billing_redeem_merged: false } },
      { method: 'get', body: undefined },
    ])
  })

  it('rejects a business failure without changing the previously saved setting', async () => {
    apiClient.defaults.adapter = async (config) => {
      if (config.url !== '/admin/settings') throw new Error('Unexpected request')
      return response(config, config.method === 'put'
        ? { code: 40001, message: 'Setting rejected' }
        : { code: 0, data: { billing_redeem_merged: true } })
    }

    await expect(updateSettings({ billing_redeem_merged: false })).rejects.toMatchObject({
      status: 200, code: 40001, message: 'Setting rejected',
    })
    expect((await getSettings()).billing_redeem_merged).toBe(true)
  })
})
