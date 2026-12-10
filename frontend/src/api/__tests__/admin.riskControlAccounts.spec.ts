import { beforeEach, describe, expect, it, vi } from 'vitest'
import { searchAccounts } from '../admin/riskControl'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get } }))

describe('content moderation account search contract', () => {
  beforeEach(() => get.mockReset())

  it('serializes an explicit group scope and returns the server candidates', async () => {
    const candidates = [{ id: 5, name: 'Fixture', platform: 'openai', type: 'apikey' }]
    get.mockResolvedValueOnce({ data: candidates })
    expect(await searchAccounts({ search: '#5', all_groups: false, group_ids: [2, 7], limit: 20 })).toEqual(candidates)
    expect(get).toHaveBeenCalledWith('/admin/risk-control/accounts/search', {
      params: { search: '#5', all_groups: false, group_ids: '2,7', limit: 20 }
    })
  })

  it('omits absent filters and propagates failure without inventing candidates', async () => {
    get.mockResolvedValueOnce({ data: [] })
    expect(await searchAccounts()).toEqual([])
    expect(get).toHaveBeenLastCalledWith('/admin/risk-control/accounts/search', { params: {} })
    get.mockRejectedValueOnce(new Error('fixture unavailable'))
    await expect(searchAccounts({ all_groups: true })).rejects.toThrow('fixture unavailable')
  })
})
