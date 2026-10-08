import { expect, it } from 'vitest'
import { isPrivateGroup, withGroupHeadings } from '../exclusiveGroupOptions'
it('does not mistake existing exclusive platform groups for private owner groups', () => {
  expect(isPrivateGroup({ exclusive_owner_user_id: null })).toBe(false)
  expect(isPrivateGroup({ exclusive_owner_user_id: 9 })).toBe(true)
})
it('groups private options under unselectable headings without changing IDs', () => {
  const options = [{ value: 8, label: 'private', privateGroup: true }, { value: 3, label: 'platform' }]
  const result = withGroupHeadings(options, { platform: 'Platform groups', private: 'My private groups' })
  expect(result.filter(item => !item.disabled).map(item => item.value)).toEqual([3, 8])
  expect(result.filter(item => item.kind === 'group').every(item => item.disabled)).toBe(true)
})
