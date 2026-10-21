import { beforeEach, describe, expect, it, vi } from 'vitest'
import { exchangeExcelOAuthGrant, getExcelOAuthState, saveExcelOAuthGrant } from '../admin/excelOAuth'
const { get, put, post } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }))
vi.mock('../client', () => ({ default: { get, put, post } }))
describe('independent Excel OAuth API', () => {
  beforeEach(() => vi.clearAllMocks())
  it('reads only safe state and carries revision in separate save and exchange requests', async () => {
    const result = { status: 'not_expired', revision: 'rev-1' }
    get.mockResolvedValue({ data: result }); put.mockResolvedValue({ data: result }); post.mockResolvedValue({ data: result })
    const signal = new AbortController().signal
    expect(await getExcelOAuthState(7, signal)).toEqual(result)
    expect(get).toHaveBeenCalledWith('/admin/accounts/7/excel-oauth', { signal })
    const credentials = { access_token: 'test-token' }
    await saveExcelOAuthGrant(7, '', credentials)
    expect(put).toHaveBeenCalledWith('/admin/accounts/7/excel-oauth', { expected_revision: '', credentials })
    const request = { session_id: 'session', code: 'code', state: 'state', expected_revision: 'rev-1', proxy_id: 8 }
    await exchangeExcelOAuthGrant(7, request)
    expect(post).toHaveBeenCalledWith('/admin/accounts/7/excel-oauth/exchange', request)
  })
})
