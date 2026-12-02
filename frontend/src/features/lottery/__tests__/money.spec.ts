import { describe, expect, it } from 'vitest'
import { balanceMinor, canAffordBalance, formatBalance, legacyPurchaseOptions, multiplyBalance, purchaseOptions } from '../money'

describe('lottery decimal balance arithmetic', () => {
  it.each([[.2, 20000000n], [1e-8, 1n], [1e8, 10000000000000000n], [-.25, -25000000n]])('parses %s without floating multiplication', (value, minor) => {
    expect(balanceMinor(value)).toBe(minor)
  })
  it('rejects excessive precision and nonfinite inputs instead of rounding a price', () => {
    for (const value of [1e-9, .000000011, Infinity, NaN]) expect(balanceMinor(value)).toBeNull()
  })
  it('formats small and large exact decimal values without exponent or floating artifacts', () => {
    expect(formatBalance(1e-8)).toBe('0.00000001')
    expect(formatBalance(99999999.12345678)).toBe('99999999.12345678')
    expect(formatBalance(-1.25)).toBe('-1.25')
    expect(multiplyBalance(999999.12345678, 100)).toBe(99999912.345678)
  })
  it('preserves explicitly empty options and only derives defaults for missing options', () => {
    expect(purchaseOptions({ enabled: true, unit_price: .2, options: [] })).toEqual([])
    expect(legacyPurchaseOptions(.2).map(option => option.cost)).toEqual([.2, 1, 2, 4, 10, 20])
    expect(purchaseOptions({ enabled: true, unit_price: 1e-8 })[5]).toEqual({ id: 'legacy-100', count: 100, cost: .000001 })
  })
  it('compares exact balance minor units including negative and insufficient balances', () => {
    expect(canAffordBalance(1e-8, 1e-8)).toBe(true)
    expect(canAffordBalance(0, 1e-8)).toBe(false)
    expect(canAffordBalance(-1, .2)).toBe(false)
    expect(canAffordBalance(100000000, 99999999.12345678)).toBe(true)
    expect(canAffordBalance(2, NaN)).toBe(false)
  })
})
