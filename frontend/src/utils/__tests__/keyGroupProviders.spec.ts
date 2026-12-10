import { describe, expect, it } from 'vitest'
import { configuredKeyGroupIDs } from '../keyGroupProviders'

describe('configured key groups', () => {
  it('supports old responses and returns an owned primary-first deduplicated collection', () => {
    expect(configuredKeyGroupIDs({ group_id: 7 })).toEqual([7])
    expect(configuredKeyGroupIDs({ group_id: null })).toEqual([])
    const group_ids = [8, 7, 8, 9]
    const result = configuredKeyGroupIDs({ group_id: 7, group_ids })
    expect(result).toEqual([7, 8, 9])
    result.push(10)
    expect(group_ids).toEqual([8, 7, 8, 9])
  })
})
