import { beforeEach, expect, it } from 'vitest'
import { beginQuotaReset, finishQuotaReset, pendingQuotaResetKey, quotaResetUnconfirmed } from '../openaiQuotaReset'

beforeEach(() => { finishQuotaReset(901); finishQuotaReset(902) })

it('reuses one confirmation until success and separates accounts', () => {
  const first = beginQuotaReset(901)
  expect(beginQuotaReset(901)).toBe(first)
  expect(sessionStorage.getItem('openai-quota-reset:901')).toBe(first)
  expect(beginQuotaReset(902)).not.toBe(first)
  finishQuotaReset(901)
  expect(pendingQuotaResetKey(901)).toBeUndefined()
  expect(beginQuotaReset(901)).not.toBe(first)
})

it('restores an unresolved operation after remount or reload', () => {
  sessionStorage.setItem('openai-quota-reset:901', 'saved-confirmation')
  expect(beginQuotaReset(901)).toBe('saved-confirmation')
})

it('distinguishes an unknown mutation result from a precondition rejection', () => {
  expect(quotaResetUnconfirmed(new Error('network'))).toBe(true)
  expect(quotaResetUnconfirmed({ status: 502 })).toBe(true)
  expect(quotaResetUnconfirmed({ status: 400 })).toBe(false)
  expect(quotaResetUnconfirmed({ status: 409, reason: 'OPENAI_QUOTA_RESET_UNCONFIRMED' })).toBe(true)
})
