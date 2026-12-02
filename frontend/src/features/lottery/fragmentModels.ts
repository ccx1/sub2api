import type { AccountSummary, FragmentRule, FragmentWallet, PublicConfig } from './types'

export interface FragmentExchangePreview extends FragmentRule {
  id?: string
  name?: string
  source_fragment_id?: string
  source_fragment_name?: string
  reward_type?: 'balance' | 'fragment'
  target_fragment_id?: string | null
  target_fragment_name?: string
  target_fragment_count?: number
}

export interface FragmentRuleOption {
  key: string
  source: FragmentWallet | undefined
  target: FragmentWallet | undefined
  preview: FragmentExchangePreview
  available: boolean
}

export function fragmentWallets(account: AccountSummary, config: PublicConfig, legacyName: string): FragmentWallet[] {
  if (!Array.isArray(account.fragment_wallets) && !Array.isArray(config.fragment_types)) {
    return [{ fragment_id: 'default', fragment_name: legacyName, balance: account.fragments, enabled: true }]
  }
  const wallets = new Map<string, FragmentWallet>()
  for (const type of config.fragment_types || []) {
    wallets.set(type.id, { fragment_id: type.id, fragment_name: type.name, balance: 0, enabled: type.enabled })
  }
  for (const wallet of account.fragment_wallets || []) {
    const type = wallets.get(wallet.fragment_id)
    wallets.set(wallet.fragment_id, { ...wallet, fragment_name: type?.fragment_name || wallet.fragment_name,
      enabled: wallet.enabled && (type?.enabled ?? !Array.isArray(config.fragment_types)) })
  }
  return [...wallets.values()]
}

export function fragmentRuleOptions(account: AccountSummary, config: PublicConfig, legacyName: string): FragmentRuleOption[] {
  const wallets = fragmentWallets(account, config, legacyName)
  if (!Array.isArray(config.fragment_rules)) {
    const source = wallets.find(wallet => wallet.fragment_id === 'default')
    const preview: FragmentExchangePreview = { ...config.fragment_rule, source_fragment_name: legacyName, reward_type: 'balance' }
    return [{ key: 'legacy', source, target: undefined, preview,
      available: Boolean(source?.enabled && preview.enabled && source.balance >= preview.required) }]
  }
  return config.fragment_rules.map(rule => {
    const source = wallets.find(wallet => wallet.fragment_id === rule.source_fragment_id)
    const target = wallets.find(wallet => wallet.fragment_id === rule.target_fragment_id)
    const preview: FragmentExchangePreview = { ...rule, source_fragment_name: source?.fragment_name || rule.source_fragment_id,
      target_fragment_name: target?.fragment_name || rule.target_fragment_id || '' }
    return { key: rule.id, source, target, preview,
      available: Boolean(rule.enabled && source?.enabled && source.balance >= rule.required &&
        (rule.reward_type === 'balance' || target?.enabled)) }
  })
}

export function exchangeRewardType(preview: FragmentExchangePreview): 'balance' | 'fragment' {
  return preview.reward_type === 'fragment' ? 'fragment' : 'balance'
}
