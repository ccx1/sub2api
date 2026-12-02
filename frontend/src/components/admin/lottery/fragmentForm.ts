import type { Config, FragmentExchangeRule, FragmentType } from '@/features/lottery/types'

export const defaultFragmentId = 'default'
const boundedCount = (value: number) => Number.isSafeInteger(value) && value > 0 && value <= 1e6
const validBalance = (value: number) => Number.isFinite(value) && value > 0 && value <= 1e8 && Math.abs(value * 1e8 - Math.round(value * 1e8)) < 1e-5
const validId = (value: string) => /^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$/.test(value)

export function fragmentTypes(config: Config): FragmentType[] {
  return config.fragment_types ?? [{ id: defaultFragmentId, name: '通用碎片', description: '', enabled: true }]
}

export function exchangeRules(config: Config): FragmentExchangeRule[] {
  return config.fragment_rules ?? [{ id: 'legacy', name: '通用碎片兑换余额', version: config.fragment_rule.version,
    enabled: config.fragment_rule.enabled, source_fragment_id: defaultFragmentId, required: config.fragment_rule.required,
    reward_type: 'balance', balance: config.fragment_rule.balance, target_fragment_id: null, target_fragment_count: 0 }]
}

export function hydrateFragments(config: Config): Config {
  config.fragment_types = fragmentTypes(config).map(type => ({ ...type }))
  config.fragment_rules = exchangeRules(config).map(rule => ({ ...rule }))
  config.prizes = config.prizes.map(prize => prize.type === 'fragment' ? { ...prize, fragment_id: prize.fragment_id || defaultFragmentId,
    fragment_name: config.fragment_types?.find(type => type.id === (prize.fragment_id || defaultFragmentId))?.name || prize.fragment_name || '' } : prize)
  return config
}

export function normalizeFragments(config: Config) {
  hydrateFragments(config)
  config.fragment_types = config.fragment_types!.map(type => ({ ...type, name: type.name.trim(), description: type.description.trim() }))
  config.prizes = config.prizes.map(prize => prize.type === 'fragment' ? { ...prize,
    fragment_name: config.fragment_types!.find(type => type.id === prize.fragment_id)?.name || prize.fragment_name || '' } : prize)
  config.fragment_rules = config.fragment_rules!.map(rule => ({ ...rule, name: rule.name.trim(),
    balance: rule.reward_type === 'balance' ? rule.balance : 0,
    target_fragment_id: rule.reward_type === 'fragment' ? rule.target_fragment_id : null,
    target_fragment_count: rule.reward_type === 'fragment' ? rule.target_fragment_count : 0 }))
  const legacy = config.fragment_rules.find(rule => rule.id === 'legacy' && rule.source_fragment_id === defaultFragmentId && rule.reward_type === 'balance')
  config.fragment_rule = legacy ? { version: legacy.version, enabled: legacy.enabled, required: legacy.required, balance: legacy.balance }
    : { ...config.fragment_rule, enabled: false }
}

export function newFragmentType(): FragmentType {
  return { id: crypto.randomUUID(), name: '', description: '', enabled: true }
}

export function newExchangeRule(types: FragmentType[]): FragmentExchangeRule {
  return { id: crypto.randomUUID(), name: '', version: 0, enabled: false, source_fragment_id: types.find(type => type.enabled)?.id || '',
    required: 100, reward_type: 'balance', balance: 1, target_fragment_id: null, target_fragment_count: 0 }
}

export function validateFragments(config: Config): string {
  const types = fragmentTypes(config), rules = exchangeRules(config), known = new Map(types.map(type => [type.id, type]))
  if (types.length > 100 || rules.length > 200 || new Set(types.map(type => type.id)).size !== types.length ||
    types.some(type => !validId(type.id) || !type.name.trim() || [...type.name.trim()].length > 100 || [...type.description.trim()].length > 500)) return 'fragmentTypesInvalid'
  if (new Set(rules.map(rule => rule.id)).size !== rules.length) return 'fragmentRulesDuplicate'
  for (const rule of rules) {
    if (!validId(rule.id) || !rule.name.trim() || [...rule.name.trim()].length > 100 || !validId(rule.source_fragment_id) || !boundedCount(rule.required) || !Number.isSafeInteger(rule.version) || rule.version < 0) return 'fragmentRuleInvalid'
    if (rule.reward_type === 'balance' ? !validBalance(rule.balance) : rule.reward_type !== 'fragment' || !boundedCount(rule.target_fragment_count) || !rule.target_fragment_id || !validId(rule.target_fragment_id) || rule.source_fragment_id === rule.target_fragment_id) return 'fragmentRewardInvalid'
    if (rule.enabled && (!known.get(rule.source_fragment_id)?.enabled || (rule.reward_type === 'fragment' && !known.get(rule.target_fragment_id!)?.enabled))) return 'fragmentReferenceInvalid'
  }
  if (config.prizes.some(prize => prize.type === 'fragment' && (!validId(prize.fragment_id || defaultFragmentId) || prize.enabled && !prize.display_only && !known.get(prize.fragment_id || defaultFragmentId)?.enabled))) return 'fragmentReferenceInvalid'
  return hasExchangeCycle(rules) ? 'fragmentCycle' : ''
}

export function hasExchangeCycle(rules: FragmentExchangeRule[]) {
  const graph = new Map<string, string[]>(), visited = new Set<string>(), active = new Set<string>()
  for (const rule of rules) if (rule.enabled && rule.reward_type === 'fragment' && rule.target_fragment_id) graph.set(rule.source_fragment_id, [...(graph.get(rule.source_fragment_id) || []), rule.target_fragment_id])
  function visit(id: string): boolean {
    if (active.has(id)) return true
    if (visited.has(id)) return false
    active.add(id)
    if ((graph.get(id) || []).some(visit)) return true
    active.delete(id); visited.add(id); return false
  }
  return [...graph.keys()].some(visit)
}
