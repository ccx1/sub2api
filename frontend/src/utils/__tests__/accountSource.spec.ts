import { describe, expect, it } from 'vitest'
import { getAccountSource } from '../accountSource'

describe('getAccountSource', () => {
  it.each([
    [{ exclusive_mode: true, shared_pool_owner_id: 7 }, 'exclusive'],
    [{ exclusive_mode: 'true', shared_pool_owner_id: 7 }, 'exclusive'],
    [{ shared_pool_owner_id: 7 }, 'shared'],
    [{}, 'platform'],
    [undefined, 'platform']
  ])('classifies %o as %s', (extra, source) => {
    expect(getAccountSource(extra)).toBe(source)
  })
})
