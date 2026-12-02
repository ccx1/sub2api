import type { ExchangeRecord, PrizeSnapshot } from './types'
import type { FragmentExchangePreview } from './fragmentModels'

type Translate = (key: string, values?: Record<string, string | number>) => string

export function fragmentRuleText(rule: FragmentExchangePreview, t: Translate, confirm = false): string {
  if (!rule.id) return t(confirm ? 'lottery.user.exchangePreview' : 'lottery.user.exchangeRule', { required: rule.required, balance: rule.balance })
  const reward = rule.reward_type === 'fragment' ? 'Fragments' : 'Balance'
  return t(`lottery.user.fragment${confirm ? 'Preview' : 'Rule'}${reward}`, {
    required: rule.required, source: rule.source_fragment_name || rule.source_fragment_id || t('lottery.user.fragments'),
    balance: rule.balance, count: rule.target_fragment_count || 0,
    target: rule.target_fragment_name || rule.target_fragment_id || t('lottery.user.fragments')
  })
}

export function fragmentPrizeText(prize: PrizeSnapshot, t: Translate): string {
  const name = prize.fragment_name || prize.fragment_id
  return name ? t('lottery.user.typedFragmentPrize', { count: prize.fragment_count, name })
    : t('lottery.user.fragmentPrize', { count: prize.fragment_count })
}

export function exchangeSourceText(record: ExchangeRecord, t: Translate): string {
  return t('lottery.user.typedFragmentPrize', { count: record.fragments,
    name: record.source_fragment_name || record.source_fragment_id || t('lottery.user.fragments') })
}

export function exchangeRewardText(record: ExchangeRecord, t: Translate): string {
  return record.reward_type === 'fragment'
    ? t('lottery.user.typedFragmentPrize', { count: record.target_fragment_count || 0,
      name: record.target_fragment_name || record.target_fragment_id || t('lottery.user.fragments') })
    : t('lottery.user.balancePrize', { amount: record.balance })
}
