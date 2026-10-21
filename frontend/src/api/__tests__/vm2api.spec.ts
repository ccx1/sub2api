import { beforeEach, describe, expect, it, vi } from 'vitest'
import { vm2apiAPI } from '../admin/vm2api'
const { get, put, post, del } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), del: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, put, post, delete: del } }))
describe('vm2api management and public contracts', () => {
  beforeEach(() => { vi.clearAllMocks(); get.mockResolvedValue({ data: [] }); put.mockResolvedValue({ data: {} }); post.mockResolvedValue({ data: {} }) })
  it('saves one connection with a string tenant ID and preserves an omitted management secret', async () => {
    const connection = { id: 'conn', name: 'Docker', base_url: 'http://vm2api:8787', management_key_set: true, tenant_user_id: 'tenant', runtime_type: 'docker', proxy_id: '', enabled: true }
    await vm2apiAPI.saveConnection(connection)
    expect(put).toHaveBeenCalledWith('/admin/settings/vm2api/connections', connection)
    expect(put.mock.lastCall?.[1]).not.toHaveProperty('management_key')
  })
  it('uses the account-scoped status and reconciliation endpoints', async () => {
    await vm2apiAPI.status(7); await vm2apiAPI.reconcile(7)
    expect(get).toHaveBeenCalledWith('/admin/accounts/7/vm2api')
    expect(post).toHaveBeenCalledWith('/admin/accounts/7/vm2api/reconcile')
  })
  it('loads shared connection choices through the public directory', async () => {
    await vm2apiAPI.sharedConnections()
    expect(get).toHaveBeenCalledWith('/shared-pool/vm2api/connections')
  })
  it('encodes a connection ID for deletion and returns the deletion result', async () => {
    del.mockResolvedValue({ data: { deleted: true } })
    await expect(vm2apiAPI.deleteConnection('conn/path')).resolves.toEqual({ deleted: true })
    expect(del).toHaveBeenCalledWith('/admin/settings/vm2api/connections/conn%2Fpath')
  })
})
