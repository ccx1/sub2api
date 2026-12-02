import { describe, expect, it } from 'vitest'
import { fragmentRuleOptions, fragmentWallets } from '../fragmentModels'
import { exchangeRewardText, exchangeSourceText, fragmentPrizeText, fragmentRuleText } from '../fragmentText'
import type { AccountSummary, ExchangeRecord, FragmentExchangeRule, PublicConfig } from '../types'

const account = (): AccountSummary => ({ effective_recharge_cny: 100, earned_chances: 2, granted_chances: 0, used_chances: 0,
  available_chances: 2, recharge_progress_cny: 0, next_chance_cny: 50, fragments: 1000, exchanged_balance: 0, pending_recharge_orders: 0,
  fragment_wallets: [{ fragment_id: 'a', fragment_name: '银片', balance: 20, enabled: true }, { fragment_id: 'b', fragment_name: '金片', balance: 1, enabled: true }] })
const rule = (overrides: Partial<FragmentExchangeRule> = {}): FragmentExchangeRule => ({ id: 'a-to-b', name: '银换金', version: 3, enabled: true,
  source_fragment_id: 'a', required: 20, reward_type: 'fragment', balance: 0, target_fragment_id: 'b', target_fragment_count: 2, ...overrides })
const config = (): PublicConfig => ({ version: 1, enabled: true, title: 'Lottery', starts_at: null, ends_at: null,
  recharge_basis: 'lifetime', threshold_cny: 50, rules: '', prizes: [], fragment_rule: { version: 1, enabled: true, required: 20, balance: 1 },
  fragment_types: [{ id: 'a', name: '银片', description: '', enabled: true }, { id: 'b', name: '金片', description: '', enabled: true }],
  fragment_rules: [rule(), rule({ id: 'b-to-cash', source_fragment_id: 'b', required: 5, reward_type: 'balance', balance: 1, target_fragment_id: null, target_fragment_count: 0 })] })
const translate = (key: string, values?: Record<string, number | string>) => `${key} ${JSON.stringify(values)}`

describe('typed fragment user projection', () => {
  it('keeps independent wallets and gates using source balance, never the aggregate amount', () => {
    const wallets = fragmentWallets(account(), config(), 'Fragments')
    expect(wallets.map(wallet => [wallet.fragment_id, wallet.balance])).toEqual([['a', 20], ['b', 1]])
    const options = fragmentRuleOptions(account(), config(), 'Fragments')
    expect(options.map(option => option.available)).toEqual([true, false])
    expect(options[0].preview).toMatchObject({ id: 'a-to-b', source_fragment_name: '银片', target_fragment_name: '金片', target_fragment_count: 2 })
  })
  it('retains disabled or removed type assets while preventing source and target conversion', () => {
    const value = account(), settings = config(); settings.fragment_types![1].enabled = false
    value.fragment_wallets!.push({ fragment_id: 'removed', fragment_name: '历史片种', balance: 99, enabled: false })
    expect(fragmentWallets(value, settings, 'Fragments')).toContainEqual({ fragment_id: 'removed', fragment_name: '历史片种', balance: 99, enabled: false })
    expect(fragmentRuleOptions(value, settings, 'Fragments').map(option => option.available)).toEqual([false, false])
    expect(fragmentWallets(value, settings, 'Fragments')[1].balance).toBe(1)
    value.fragment_wallets![2].enabled = true
    expect(fragmentWallets(value, settings, 'Fragments')[2].enabled).toBe(false)
  })
  it('treats explicit empty arrays as authoritative instead of enabling a legacy exchange', () => {
    const value = account(), settings = config(); settings.fragment_types = []; settings.fragment_rules = []; value.fragment_wallets = []
    expect(fragmentWallets(value, settings, 'Fragments')).toEqual([])
    expect(fragmentRuleOptions(value, settings, 'Fragments')).toEqual([])
  })
  it('falls back to the legacy default wallet only when typed arrays are absent', () => {
    const value = account(), settings = config(); delete value.fragment_wallets; delete settings.fragment_types; delete settings.fragment_rules
    expect(fragmentWallets(value, settings, '通用碎片')).toEqual([{ fragment_id: 'default', fragment_name: '通用碎片', balance: 1000, enabled: true }])
    const [option] = fragmentRuleOptions(value, settings, '通用碎片'); expect(option.available).toBe(true); expect(option.preview.id).toBeUndefined()
    expect(option.preview.version).toBe(1)
  })
  it('uses only the matching source wallet for low-balance and missing-wallet rules', () => {
    const settings = config(); settings.fragment_rules = [rule({ source_fragment_id: 'missing' })]
    expect(fragmentRuleOptions(account(), settings, 'Fragments')[0].available).toBe(false)
  })
  it('formats source target and prize snapshots without presenting fragment conversion as cash', () => {
    const [option] = fragmentRuleOptions(account(), config(), 'Fragments')
    expect(fragmentRuleText(option.preview, translate, true)).toContain('fragmentPreviewFragments')
    expect(fragmentRuleText(option.preview, translate, true)).toContain('银片')
    expect(fragmentRuleText(option.preview, translate, true)).toContain('金片')
    const record = { fragments: 20, balance: 0, reward_type: 'fragment', source_fragment_name: '银片', target_fragment_name: '金片', target_fragment_count: 2 } as ExchangeRecord
    expect(exchangeSourceText(record, translate)).toContain('银片')
    expect(exchangeRewardText(record, translate)).toContain('金片'); expect(exchangeRewardText(record, translate)).not.toContain('balancePrize')
    expect(fragmentPrizeText({ fragment_count: 3, fragment_name: '金片' } as never, translate)).toContain('金片')
  })
})
