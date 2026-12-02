import { describe, expect, it } from 'vitest'
import { fromBeijingInput, newPrize, normalizePrize, probabilityTotal, retryKey, toBeijingInput, validateConfig, validatePrize } from '../form'
import type { Config, Prize } from '@/features/lottery/types'

const prize = (overrides: Partial<Prize> = {}): Prize => ({ id: 'a', name: 'Prize', type: 'none', amount: 0,
  group_id: null, group_name: '', days: 0, fragment_count: 0, description: '', probability: 100,
  stock: null, enabled: true, display_only: false, ...overrides })
const config = (overrides: Partial<Config> = {}): Config => ({ version: 3, enabled: false, title: 'Lucky draw',
  starts_at: null, ends_at: null, recharge_basis: 'lifetime', threshold_cny: 50, rules: '', rules_locked: false,
  fragment_rule: { version: 1, enabled: false, required: 10, balance: 1 }, prizes: [prize()], ...overrides })

describe('lottery admin form rules', () => {
  it('converts explicit UTC+8 dates without depending on workstation timezone', () => {
    expect(fromBeijingInput('2026-11-27T12:30')).toBe('2026-11-27T04:30:00.000Z')
    expect(toBeijingInput('2026-11-27T04:30:00Z')).toBe('2026-11-27T12:30')
    expect(fromBeijingInput('')).toBeNull()
  })
  it('counts only enabled participating prizes using integer basis points', () => {
    expect(probabilityTotal([prize({ probability: 33.33 }), prize({ id: 'b', probability: 66.67 }), prize({ id: 'c', enabled: false, probability: 100 }), prize({ id: 'd', display_only: true, probability: 100 })])).toBe(100)
    expect(validateConfig(config({ prizes: [prize({ probability: 99.99 })] }))).toBe('probabilityTotal')
    expect(validatePrize(prize({ probability: .001 }))).toBe('probabilityInvalid')
  })
  it('clears irrelevant rewards and display-only probability', () => {
    const normalized = normalizePrize(prize({ name: ' Gift ', type: 'fragment', amount: 8, group_id: 12, group_name: 'old', days: 7, fragment_count: 2, display_only: true, probability: 33, description: ' Desc ' }))
    expect(normalized).toMatchObject({ name: 'Gift', description: '', amount: 0, group_id: null, group_name: '', days: 0, fragment_count: 2, probability: 0 })
  })
  it('defaults legacy visibility to false and keeps hidden prizes in the probability total', () => {
    expect(newPrize().hide_from_pool).toBe(false)
    expect(normalizePrize(prize()).hide_from_pool).toBe(false)
    const hidden = normalizePrize(prize({ hide_from_pool: true, probability: 64.25 }))
    expect(hidden).toMatchObject({ hide_from_pool: true, type: 'none', probability: 64.25, display_only: false })
    expect(validatePrize(hidden)).toBe('')
    expect(probabilityTotal([hidden, prize({ id: 'b', probability: 35.75 }), prize({ id: 'c', probability: 100, enabled: false })])).toBe(100)
    expect(validateConfig(config({ prizes: [hidden, prize({ id: 'b', probability: 35.75 })] }))).toBe('')
  })
  it('rejects a prize configured as both hidden and display-only', () => {
    const conflicting = prize({ type: 'balance', amount: 1, hide_from_pool: true, display_only: true, probability: 0 })
    expect(validatePrize(conflicting)).toBe('visibilityConflict')
    expect(validatePrize(normalizePrize(conflicting))).toBe('visibilityConflict')
  })
  it('validates all five prize types and stock boundaries', () => {
    expect(validatePrize(prize({ type: 'balance', amount: .00000001 }))).toBe('')
    expect(validatePrize(prize({ type: 'subscription', group_id: 701, days: 7 }))).toBe('')
    expect(validatePrize(prize({ type: 'fragment', fragment_count: 1 }))).toBe('')
    expect(validatePrize(prize({ type: 'custom', description: 'Deliver a gift' }))).toBe('')
    expect(validatePrize(prize())).toBe('')
    expect(validatePrize(prize({ stock: -1 }))).toBe('stockInvalid')
    expect(validatePrize(prize({ type: 'subscription', group_id: 701, days: 0 }))).toBe('subscriptionInvalid')
    expect(validatePrize(prize({ type: 'fragment', fragment_count: 1.5 }))).toBe('fragmentsInvalid')
    expect(validatePrize(prize({ type: 'fragment', fragment_count: 1000001 }))).toBe('fragmentsInvalid')
    expect(validatePrize(prize({ type: 'subscription', group_id: 701, days: 36501 }))).toBe('subscriptionInvalid')
    expect(validatePrize(prize({ type: 'custom' }))).toBe('customRequired')
    expect(validatePrize(prize({ description: 'x'.repeat(501) }))).toBe('descriptionTooLong')
  })
  it('keeps disabled empty campaigns safe and validates enabled fragment rules', () => {
    expect(validateConfig(config({ prizes: [] }))).toBe('probabilityTotal')
    expect(validateConfig(config({ enabled: true, prizes: [] }))).toBe('probabilityTotal')
    expect(validateConfig(config({ recharge_basis: 'period' }))).toBe('periodStartRequired')
    expect(validateConfig(config({ starts_at: '2026-12-01T00:00:00Z', ends_at: '2026-11-01T00:00:00Z' }))).toBe('dateOrder')
    expect(validateConfig(config({ fragment_rule: { version: 2, enabled: true, required: 0, balance: 1 } }))).toBe('exchangeInvalid')
  })
  it('reuses request keys only for the same pending payload', () => {
    const key = retryKey(), first = key.for({ version: 3, value: 1 })
    expect(key.for({ version: 3, value: 1 })).toBe(first)
    expect(key.for({ version: 3, value: 2 })).not.toBe(first)
    key.clear()
    expect(key.for({ version: 3, value: 1 })).not.toBe(first)
  })
})
