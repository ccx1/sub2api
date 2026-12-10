import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getAccountOpsThresholdAccounts, refreshAccountOpsBalance } from '../admin/accountOps'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, post } }))
beforeEach(() => vi.resetAllMocks())

describe('account operations balance contracts', () => {
  it('refreshes only the saved account without credentials or feature toggles', async () => {
    post.mockResolvedValueOnce({ data: { account_id: 7, balance_status: 'ok' } })
    expect(await refreshAccountOpsBalance(7)).toEqual({ account_id: 7, balance_status: 'ok' })
    expect(post).toHaveBeenCalledWith('/admin/account-ops/accounts/7/balance/refresh', undefined, { timeout: 45_000 })
    expect(get).not.toHaveBeenCalled()
  })

  it('preserves failed business status and propagates transport rejection', async () => {
    post.mockResolvedValueOnce({ data: { account_id: 7, balance_status: 'failed' } })
    expect(await refreshAccountOpsBalance(7)).toEqual({ account_id: 7, balance_status: 'failed' })
    post.mockRejectedValueOnce(new Error('fixture unavailable'))
    await expect(refreshAccountOpsBalance(7)).rejects.toThrow('fixture unavailable')
  })

  it('reads saved snapshots with explicit zero and old responses without optional fields', async () => {
    const items = [{ account_id: 7, balance: 0, unit: 'CNY', balance_status: 'ok' }]
    get.mockResolvedValueOnce({ data: { items } })
    expect(await getAccountOpsThresholdAccounts()).toEqual(items)
    expect(get).toHaveBeenCalledWith('/admin/account-ops/threshold-accounts')
    expect(post).not.toHaveBeenCalled()
  })
})
