import { describe, expect, it } from 'vitest'
import { excelCredentialStatus } from '../excelBpsCredentialState'

describe('Excel credential status', () => {
  const now = Date.parse('2026-10-12T00:00:00Z')
  it('ages a saved expiry without a new server request', () => {
    expect(excelCredentialStatus({ status: 'not_expired', expires_at: '2026-10-11T00:00:00Z' }, now)).toBe('expired')
    expect(excelCredentialStatus({ status: 'not_expired', expires_at: '2026-10-13T00:00:00Z' }, now)).toBe('not_expired')
  })
  it('preserves auth failure and revocation over a stale expiry', () => {
    for (const status of ['auth_failed', 'revoked']) expect(excelCredentialStatus({ status, expires_at: '2026-10-11T00:00:00Z' }, now)).toBe(status)
    expect(excelCredentialStatus({ status: 'unexpected' }, now)).toBe('unknown')
  })
})
