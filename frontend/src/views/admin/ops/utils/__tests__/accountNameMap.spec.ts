import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getAccountNameMap, resetAccountNameCacheForTests } from '../accountNameMap'

const mocks = vi.hoisted(() => ({
  list: vi.fn(),
  auth: { user: { id: 1, role: 'admin' }, token: 'session-one' as string | null }
}))
vi.mock('@/api/admin/accounts', () => ({ accountsAPI: { list: mocks.list } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => mocks.auth }))

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}

const response = (items: Array<{ id: number; name: string }>, total = items.length) => ({ items, total })

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-10-14T00:00:00Z'))
  vi.resetAllMocks()
  resetAccountNameCacheForTests()
  mocks.auth.user = { id: 1, role: 'admin' }
  mocks.auth.token = 'session-one'
})
afterEach(() => vi.useRealTimers())

describe('account name cache ownership and pagination', () => {
  it('loads every page even when the server caps the requested page size', async () => {
    mocks.list.mockResolvedValueOnce(response([{ id: 1, name: 'First' }], 2))
      .mockResolvedValueOnce(response([{ id: 2, name: 'Second' }], 2))
    expect([...await getAccountNameMap()]).toEqual([[1, 'First'], [2, 'Second']])
    expect(mocks.list.mock.calls.map(call => call[0])).toEqual([1, 2])
    expect(mocks.list).toHaveBeenLastCalledWith(2, 1000, { lite: '1', include_scheduler_score: '0' })
  })

  it('shares one in-flight request and reloads renamed accounts after the cache expires', async () => {
    const request = deferred<ReturnType<typeof response>>()
    mocks.list.mockReturnValueOnce(request.promise)
    const first = getAccountNameMap()
    const second = getAccountNameMap()
    expect(mocks.list).toHaveBeenCalledTimes(1)
    request.resolve(response([{ id: 1, name: 'Before' }]))
    const names = await first
    expect(await second).toBe(names)
    expect(await getAccountNameMap()).toBe(names)
    vi.advanceTimersByTime(60_001)
    mocks.list.mockResolvedValueOnce(response([{ id: 1, name: 'After' }]))
    expect((await getAccountNameMap()).get(1)).toBe('After')
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('does not reuse account names after switching identities or renewing the login session', async () => {
    mocks.list.mockResolvedValueOnce(response([{ id: 1, name: 'First identity' }]))
      .mockResolvedValueOnce(response([{ id: 1, name: 'Second identity' }]))
      .mockResolvedValueOnce(response([{ id: 1, name: 'New session' }]))
    await getAccountNameMap()
    mocks.auth.user = { id: 2, role: 'admin' }
    mocks.auth.token = 'session-two'
    expect((await getAccountNameMap()).get(1)).toBe('Second identity')
    mocks.auth.token = 'session-three'
    expect((await getAccountNameMap()).get(1)).toBe('New session')
    expect(mocks.list).toHaveBeenCalledTimes(3)
  })

  it('rejects an old identity response and stops its remaining pages', async () => {
    const request = deferred<ReturnType<typeof response>>()
    mocks.list.mockReturnValueOnce(request.promise)
    const old = getAccountNameMap()
    const rejected = expect(old).rejects.toThrow('expired session')
    mocks.auth.user = { id: 2, role: 'admin' }
    mocks.auth.token = 'session-two'
    mocks.list.mockResolvedValueOnce(response([{ id: 9, name: 'Current' }]))
    const current = await getAccountNameMap()
    request.resolve(response([{ id: 1, name: 'Old' }], 2))
    await rejected
    expect(await getAccountNameMap()).toBe(current)
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it.each(['repeated page', 'empty page'])('rejects an incomplete %s without caching partial names', async kind => {
    mocks.list.mockResolvedValueOnce(response([{ id: 1, name: 'Partial' }], 2))
      .mockResolvedValueOnce(response(kind === 'empty page' ? [] : [{ id: 1, name: 'Partial' }], 2))
    await expect(getAccountNameMap()).rejects.toThrow('before completion')
    mocks.list.mockResolvedValueOnce(response([{ id: 2, name: 'Complete' }]))
    expect([...await getAccountNameMap()]).toEqual([[2, 'Complete']])
    expect(mocks.list).toHaveBeenCalledTimes(3)
  })

  it('allows an explicit refresh and retries after a failed request', async () => {
    mocks.list.mockResolvedValueOnce(response([{ id: 1, name: 'Before' }]))
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(response([{ id: 1, name: 'After' }]))
    await getAccountNameMap()
    await expect(getAccountNameMap(true)).rejects.toThrow('offline')
    expect((await getAccountNameMap(true)).get(1)).toBe('After')
  })

  it('does not reuse cached names after the account role changes', async () => {
    mocks.list.mockResolvedValueOnce(response([{ id: 1, name: 'Admin name' }]))
      .mockResolvedValueOnce(response([{ id: 1, name: 'Observer name' }]))
    await getAccountNameMap()
    mocks.auth.user.role = 'observer'
    expect((await getAccountNameMap()).get(1)).toBe('Observer name')
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('does not request accounts after logout and clears the cached map', async () => {
    mocks.list.mockResolvedValue(response([{ id: 1, name: 'Before' }]))
    await getAccountNameMap()
    mocks.auth.token = null
    expect((await getAccountNameMap()).size).toBe(0)
    expect(mocks.list).toHaveBeenCalledTimes(1)
    mocks.auth.token = 'new-session'
    await getAccountNameMap()
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })
})
