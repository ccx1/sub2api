import { describe, expect, it } from 'vitest'
import type { Config, FragmentExchangeRule, FragmentType } from '@/features/lottery/types'
import { exchangeRules, fragmentTypes, hydrateFragments, normalizeFragments, validateFragments } from '../fragmentForm'
import { normalizePrize, validateConfig } from '../form'

const types = (): FragmentType[] => [{ id: 'default', name: 'Star', description: '', enabled: true }, { id: 'gold', name: 'Gold', description: '', enabled: true }]
const rule = (values: Partial<FragmentExchangeRule> = {}): FragmentExchangeRule => ({ id: 'upgrade', name: 'Upgrade', version: 2, enabled: true, source_fragment_id: 'default', required: 100, reward_type: 'fragment', balance: 0, target_fragment_id: 'gold', target_fragment_count: 1, ...values })
const config = (): Config => ({ version: 4, title: 'Lucky', enabled: false, starts_at: null, ends_at: null, recharge_basis: 'lifetime', threshold_cny: 50, rules: '', rules_locked: false,
  fragment_rule: { version: 3, enabled: true, required: 10, balance: 1 }, prizes: [{ id: 'f', name: 'Fragments', type: 'fragment', amount: 0, group_id: null, group_name: '', days: 0, fragment_count: 1, description: '', probability: 100, stock: null, enabled: true, display_only: false }] })

describe('custom fragment form contract', () => {
  it('hydrates only absent arrays with stable legacy identity, retaining old field semantics', () => {
    const legacy = hydrateFragments(config())
    expect(fragmentTypes(legacy)[0]).toMatchObject({ id: 'default', enabled: true })
    expect(exchangeRules(legacy)[0]).toMatchObject({ id: 'legacy', version: 3, source_fragment_id: 'default', balance: 1 })
    expect(legacy.prizes[0]).toMatchObject({ fragment_id: 'default', fragment_name: '通用碎片' })
    legacy.fragment_rules![0].required = 25
    normalizeFragments(legacy)
    expect(legacy.fragment_rule.required).toBe(25)
    const explicit = { ...config(), fragment_types: [], fragment_rules: [] }
    expect(fragmentTypes(explicit)).toEqual([])
    expect(exchangeRules(explicit)).toEqual([])
  })
  it('supports a named multi-level fragment upgrade followed by USD redemption', () => {
    const value = { ...config(), fragment_types: types(), fragment_rules: [rule(), rule({ id: 'cash', source_fragment_id: 'gold', required: 10, reward_type: 'balance', balance: 2, target_fragment_id: null, target_fragment_count: 0 })] }
    expect(validateConfig(value)).toBe('')
    normalizeFragments(value)
    expect(value.fragment_rule.enabled).toBe(false)
    expect(value.fragment_rules[0]).toMatchObject({ reward_type: 'fragment', balance: 0, target_fragment_id: 'gold', target_fragment_count: 1 })
  })
  it('lets the administrator rename default and custom types without changing identities', () => {
    const value = { ...config(), fragment_types: types(), fragment_rules: [rule()] }
    value.fragment_types[0].name = ' 星光碎片 '
    value.fragment_types[1].name = ' 黄金碎片 '
    normalizeFragments(value)
    expect(value.fragment_types.map(type => [type.id, type.name])).toEqual([['default', '星光碎片'], ['gold', '黄金碎片']])
    expect(value.prizes[0].fragment_name).toBe('星光碎片')
  })
  it('rejects duplicate IDs, invalid counts, self conversion and enabled exchange cycles', () => {
    const value = { ...config(), fragment_types: types(), fragment_rules: [rule()] }
    expect(validateFragments({ ...value, fragment_types: [types()[0], types()[0]] })).toBe('fragmentTypesInvalid')
    expect(validateFragments({ ...value, fragment_rules: [rule(), rule()] })).toBe('fragmentRulesDuplicate')
    expect(validateFragments({ ...value, fragment_rules: [rule({ required: 0 })] })).toBe('fragmentRuleInvalid')
    expect(validateFragments({ ...value, fragment_rules: [rule({ target_fragment_count: 1000001 })] })).toBe('fragmentRewardInvalid')
    expect(validateFragments({ ...value, fragment_rules: [rule({ target_fragment_id: 'default' })] })).toBe('fragmentRewardInvalid')
    expect(validateFragments({ ...value, fragment_rules: [rule(), rule({ id: 'reverse', source_fragment_id: 'gold', target_fragment_id: 'default' })] })).toBe('fragmentCycle')
  })
  it('preserves disabled historical references while preventing enabled prize or rule references', () => {
    const value = { ...config(), fragment_types: types().map(type => ({ ...type, enabled: false })), fragment_rules: [rule({ enabled: false })] }
    value.prizes[0].enabled = false
    expect(validateFragments(value)).toBe('')
    value.prizes[0].enabled = true
    expect(validateFragments(value)).toBe('fragmentReferenceInvalid')
    value.prizes[0].display_only = true
    expect(validateFragments(value)).toBe('')
    value.fragment_rules[0].enabled = true
    expect(validateFragments(value)).toBe('fragmentReferenceInvalid')
  })
  it('clears irrelevant typed fields when changing a prize or exchange reward kind', () => {
    const value = { ...config(), fragment_types: types(), fragment_rules: [rule({ reward_type: 'balance', balance: .00000001, target_fragment_id: 'gold', target_fragment_count: 5 })] }
    normalizeFragments(value)
    expect(value.fragment_rules[0]).toMatchObject({ target_fragment_id: null, target_fragment_count: 0, balance: .00000001 })
    expect(normalizePrize({ ...value.prizes[0], type: 'balance', amount: 2, fragment_id: 'gold', fragment_name: 'Gold' })).toMatchObject({ fragment_id: '', fragment_name: '', fragment_count: 0 })
  })
})
