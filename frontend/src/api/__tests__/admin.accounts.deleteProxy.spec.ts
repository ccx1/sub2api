import { afterEach, describe, expect, it, vi } from 'vitest'
import type { InternalAxiosRequestConfig } from 'axios'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
import { apiClient } from '@/api/client'
import { batchDelete, deleteAccount } from '@/api/admin/accounts'

const originalAdapter = apiClient.defaults.adapter
afterEach(() => { apiClient.defaults.adapter = originalAdapter })

describe('account deletion API contract', () => {
  it.each([false, true])('passes opt-in to single and batch deletion: %s', async (deleteProxy) => {
    const requests: InternalAxiosRequestConfig[] = []
    const cleanup = { deleted_ids: [12], skipped: [{ id: 13, reason: 'proxy in use' }] }
    apiClient.defaults.adapter = async (config) => {
      requests.push(config)
      expect(['/admin/accounts/1', '/admin/accounts/batch-delete']).toContain(config.url)
      return { config, status: 200, statusText: 'OK', headers: {}, data: {
        code: 0, message: 'success', data: { message: 'deleted', proxy_cleanup: cleanup }
      } }
    }
    expect((await deleteAccount(1, deleteProxy)).proxy_cleanup).toEqual(cleanup)
    expect((await batchDelete([1, 2], deleteProxy)).proxy_cleanup).toEqual(cleanup)
    expect(requests[0].method).toBe('delete')
    expect(requests[0].params).toEqual(deleteProxy ? { delete_proxy: true } : undefined)
    expect(requests[1].method).toBe('post')
    expect(JSON.parse(requests[1].data)).toEqual({ account_ids: [1, 2], ...(deleteProxy ? { delete_proxy: true } : {}) })
  })

  it('keeps default deletion compatible with responses without cleanup', async () => {
    apiClient.defaults.adapter = async (config) => {
      expect(config.params).toBeUndefined()
      return { config, status: 200, statusText: 'OK', headers: {}, data: {
        code: 0, message: 'success', data: { message: 'Account deleted successfully' }
      } }
    }
    expect(await deleteAccount(1)).toEqual({ message: 'Account deleted successfully' })
  })

  it('rejects business failures instead of treating HTTP 200 as deletion success', async () => {
    apiClient.defaults.adapter = async (config) => ({
      config, status: 200, statusText: 'OK', headers: {},
      data: { code: 500, message: 'delete failed' }
    })
    await expect(deleteAccount(1, true)).rejects.toMatchObject({ message: 'delete failed' })
  })
})
