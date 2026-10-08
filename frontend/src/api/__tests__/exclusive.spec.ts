import { afterEach, expect, it, vi } from 'vitest'
import { exclusiveAdminAPI } from '../admin/exclusive'
import { sharedPoolAPI } from '../sharedPool'
const { get, post, put, patch } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, post, put, patch }, buildApiUrl: (value: string) => value }))
afterEach(() => vi.clearAllMocks())

it('encodes preview codes and keeps account activation idempotency across retries', async () => {
  get.mockResolvedValue({ data: { remaining_activations: 2 } })
  post.mockResolvedValue({ data: { exclusive: { active: true } } })
  await sharedPoolAPI.exclusivePreview('fixture/with space')
  expect(get).toHaveBeenCalledWith('/shared-pool/exclusive/codes/fixture%2Fwith%20space/preview')
  await sharedPoolAPI.exclusiveRedeem(7, 'fixture', 'operation-one')
  expect(post).toHaveBeenCalledWith('/shared-pool/accounts/7/exclusive/redeem', { code: 'fixture' }, { headers: { 'Idempotency-Key': 'operation-one' } })
})
it('keeps the mode switch separate from entitlement and shared authorization', async () => {
  put.mockResolvedValue({ data: {} })
  await sharedPoolAPI.setExclusive(7, false)
  expect(put).toHaveBeenCalledWith('/shared-pool/accounts/7/exclusive', { enabled: false })
})
it('uses independent code APIs with flat adjustments and paginated activation history', async () => {
  post.mockResolvedValue({ data: { items: [] } }); get.mockResolvedValue({ data: { items: [], total: 0 } })
  await exclusiveAdminAPI.batch([1, 2], { delta: 2, reason: 'fixture reason' })
  expect(post).toHaveBeenCalledWith('/admin/exclusive/codes/batch', { ids: [1, 2], delta: 2, reason: 'fixture reason' })
  await exclusiveAdminAPI.activations(9, 3)
  expect(get).toHaveBeenCalledWith('/admin/exclusive/codes/9/activations', { params: { page: 3, page_size: 20 } })
  await exclusiveAdminAPI.privateGroups(2, 'owner')
  expect(get).toHaveBeenCalledWith('/admin/groups', { params: { kind: 'private', page: 2, page_size: 20, search: 'owner' } })
})

it('combines optional code filters with server pagination and preserves legacy calls', async () => {
  get.mockResolvedValue({ data: { items: [], total: 0 } })
  await exclusiveAdminAPI.codes(3, { search: 'fixture', status: 'active', platform: 'openai', remaining_only: true })
  expect(get).toHaveBeenLastCalledWith('/admin/exclusive/codes', { params: { page: 3, page_size: 20, search: 'fixture', status: 'active', platform: 'openai', remaining_only: true } })
  await exclusiveAdminAPI.codes(2, { search: 'fixture', status: 'unused' })
  expect(get).toHaveBeenLastCalledWith('/admin/exclusive/codes', { params: { page: 2, page_size: 20, search: 'fixture', status: 'unused' } })
  await exclusiveAdminAPI.codes()
  expect(get).toHaveBeenLastCalledWith('/admin/exclusive/codes', { params: { page: 1, page_size: 20 } })
})
