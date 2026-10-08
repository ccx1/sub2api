import { expect, it } from 'vitest'
import { exclusiveEntitlementActive, exclusiveStatusKey } from '../exclusiveState'
const state = { selected: true, active: false, with_proxy: true, borrow_ready: false }
it('distinguishes expired, revoked, and temporarily unusable entitlements', () => {
  expect(exclusiveEntitlementActive({ ...state, expires_at: '2099-01-01T00:00:00Z', usable: false })).toBe(true)
  expect(exclusiveEntitlementActive({ ...state, active: true, expires_at: '2001-01-01T00:00:00Z' })).toBe(false)
  expect(exclusiveEntitlementActive({ ...state, active: true, expires_at: '2099-01-01T00:00:00Z', revoked_at: '2026-01-01T00:00:00Z' })).toBe(false)
  expect(exclusiveStatusKey({ ...state, expires_at: '2099-01-01T00:00:00Z' })).toBe('sharedPool.exclusive.active')
  expect(exclusiveStatusKey({ ...state, expires_at: '2001-01-01T00:00:00Z' })).toBe('sharedPool.exclusive.expired')
})
