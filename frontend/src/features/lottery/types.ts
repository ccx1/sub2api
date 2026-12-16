export type PrizeType = 'balance' | 'subscription' | 'coupon' | 'fragment' | 'custom' | 'none'
export type RewardStatus = 'fulfilled' | 'pending' | 'none'
export type PurchaseCount = number
export type GuaranteeMode = 'interval' | 'miss'

export interface GuaranteeConfig {
  revision?: number
  enabled: boolean
  mode: GuaranteeMode
  threshold: number
  prize_ids: string[]
}

export interface InvitationConfig {
  enabled: boolean
  required_invitees: number
  reward_chances: number
  min_recharge_cny: number
}

export interface InvitationProgress {
  qualified_invitees: number
  rewarded_invitees: number
  pending_invitees: number
  next_invitees: number
  earned_chances: number
}

export interface BalancePurchaseOption {
  id: string
  count: number
  cost: number
}

export interface BalancePurchaseConfig {
  enabled: boolean
  unit_price: number
  options?: BalancePurchaseOption[]
}

export interface ChancePurchase {
  id: number
  option_id: string
  count: PurchaseCount
  unit_price: number
  cost: number
  balance: number
  config_version: number
  created_at: string
  account: AccountSummary
  replayed: boolean
}

export interface PurchaseRecord {
  id: number
  user_id: number
  user_email: string
  option_id: string
  count: number
  cost: number
  balance_after: number
  config_version: number
  created_at: string
}

export interface PurchaseListParams {
  page?: number
  page_size?: number
  user_id?: number
  search?: string
}

export interface FragmentRule {
  version: number
  enabled: boolean
  required: number
  balance: number
}

export interface FragmentType {
  id: string
  name: string
  description: string
  enabled: boolean
}

export interface FragmentExchangeRule {
  id: string
  name: string
  version: number
  enabled: boolean
  source_fragment_id: string
  required: number
  reward_type: 'balance' | 'fragment'
  balance: number
  target_fragment_id: string | null
  target_fragment_count: number
}

export interface FragmentWallet {
  fragment_id: string
  fragment_name: string
  balance: number
  enabled: boolean
}

export interface PrizeSnapshot {
  is_grand_prize?: boolean
  guarantee_mode?: GuaranteeMode
  id: string
  name: string
  type: PrizeType
  amount: number
  group_id: number | null
  group_name: string
  days: number
  coupon_template_id?: number | null
  coupon_name?: string
  fragment_count: number
  fragment_id?: string
  fragment_name?: string
  description: string
}

export interface Prize extends PrizeSnapshot {
  probability: number
  display_probability?: number | null
  stock: number | null
  enabled: boolean
  display_only: boolean
  hide_from_pool?: boolean
}

export interface PublicPrize extends PrizeSnapshot {
  stock: number | null
  display_probability?: number | null
}

export interface PublicConfig {
  version: number
  enabled: boolean
  title: string
  starts_at: string | null
  ends_at: string | null
  recharge_basis: 'lifetime' | 'period'
  threshold_cny: number
  rules: string
  fragment_rule: FragmentRule
  balance_purchase?: BalancePurchaseConfig
  invitation?: InvitationConfig
  fragment_types?: FragmentType[]
  fragment_rules?: FragmentExchangeRule[]
  prizes: PublicPrize[]
}

export interface Config extends Omit<PublicConfig, 'prizes'> {
  guarantee?: GuaranteeConfig
  rules_locked: boolean
  prizes: Prize[]
}

export interface AccountSummary {
  invitation?: InvitationProgress
  effective_recharge_cny: number
  earned_chances: number
  granted_chances: number
  used_chances: number
  available_chances: number
  recharge_progress_cny: number
  next_chance_cny: number
  fragments: number
  exchanged_balance: number
  pending_recharge_orders: number
  fragment_wallets?: FragmentWallet[]
}

export interface UserState {
  config: PublicConfig
  account: AccountSummary
  server_time: string
}

export interface DrawRecord {
  id: number
  batch_id: string
  user_id?: number
  masked_account: string
  drawn_at: string
  prize: PrizeSnapshot
  won: boolean
  status: RewardStatus
  error?: string
  config_version: number
}

export interface DrawBatch {
  id: string
  count: number
  results: DrawRecord[]
  account: AccountSummary
  replayed: boolean
}

export interface Winner {
  id: number
  drawn_at: string
  masked_account: string
  prize_name: string
}

export interface GrantRequest {
  user_id: number
  count: number
  reason: string
}

export interface GrantRecord extends GrantRequest {
  id: number
  masked_account: string
  operator_id: number
  created_at: string
}

export interface ExchangeRecord {
  id: number
  user_id?: number
  masked_account: string
  fragments: number
  balance: number
  rule_version: number
  status: 'fulfilled' | 'pending'
  created_at: string
  replayed?: boolean
  rule_id?: string
  source_fragment_id?: string
  source_fragment_name?: string
  reward_type?: 'balance' | 'fragment'
  target_fragment_id?: string | null
  target_fragment_name?: string
  target_fragment_count?: number
}

export interface Page<T> {
  items: T[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface ListParams {
  page?: number
  page_size?: number
  user_id?: number
  status?: RewardStatus | ''
  wins_only?: boolean
}
