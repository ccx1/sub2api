import type { Config, Prize, PrizeType } from '@/features/lottery/types'
import { defaultFragmentId, validateFragments } from './fragmentForm'
import { balanceMinor, legacyPurchaseOptions } from '@/features/lottery/money'

export const prizeTypes: PrizeType[] = ['balance', 'subscription', 'coupon', 'fragment', 'custom', 'none']
export const cloneConfig = (value: Config): Config => {
  const cloned: Config = JSON.parse(JSON.stringify(value))
  return hydrateGuarantee(hydrateInvitation(hydrateBalancePurchase(cloned)))
}
export const positiveMoney = (value: number) => Number.isFinite(value) && value > 0 && Math.abs(value * 100 - Math.round(value * 100)) < 1e-7
export const positiveBalance = (value: number) => Number.isFinite(value) && value > 0 && value <= 1e8 && Math.abs(value * 1e8 - Math.round(value * 1e8)) < 1e-5
export const positiveInteger = (value: number) => Number.isSafeInteger(value) && value > 0

export function hydrateGuarantee(config: Config): Config {
  config.guarantee ??= { enabled: false, mode: 'interval', threshold: 50, prize_ids: [] }
  return config
}

function validateGuarantee(config: Config): string {
  const rule = config.guarantee
  if (!rule?.enabled) return ''
  if (!['interval', 'miss'].includes(rule.mode) || !positiveInteger(rule.threshold) || rule.threshold > 1e6) return 'guaranteeInvalid'
  if (!Array.isArray(rule.prize_ids) || !rule.prize_ids.length || rule.prize_ids.length > 100 ||
    new Set(rule.prize_ids).size !== rule.prize_ids.length || rule.prize_ids.some(id =>
      !config.prizes.some(prize => prize.id === id && prize.enabled && !prize.display_only && prize.type !== 'none'))) return 'guaranteePrizesInvalid'
  return ''
}

export function hydrateBalancePurchase(config: Config): Config {
  config.balance_purchase ??= { enabled: false, unit_price: 0 }
  config.balance_purchase.options ??= legacyPurchaseOptions(config.balance_purchase.unit_price)
  return config
}

export function hydrateInvitation(config: Config): Config {
  config.invitation ??= { enabled: false, required_invitees: 1, reward_chances: 1, min_recharge_cny: 1 }
  return config
}

function validateInvitation(config: Config): string {
  const invitation = config.invitation
  if (!invitation) return ''
  const lowerBound = invitation.enabled ? 1 : 0
  const bounded = (value: number) => Number.isSafeInteger(value) && value >= lowerBound && value <= 10000
  const minimum = invitation.min_recharge_cny
  if (!bounded(invitation.required_invitees) || !bounded(invitation.reward_chances) ||
    !Number.isFinite(minimum) || minimum < 0 || invitation.enabled && minimum === 0 || minimum > 1e12 || Number(minimum.toFixed(2)) !== minimum) return 'invitationInvalid'
  return ''
}

function validatePurchase(config: Config): string {
  const purchase = config.balance_purchase
  if (!purchase) return ''
  const options = purchase.options ?? legacyPurchaseOptions(purchase.unit_price)
  if (!Array.isArray(options) || options.length > 100 || purchase.enabled && !options.length ||
    new Set(options.map(option => option.id)).size !== options.length) return 'purchaseOptionsInvalid'
  for (const option of options) {
    const amount = balanceMinor(option.cost)
    if (!/^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$/.test(option.id) || !Number.isSafeInteger(option.count) ||
      option.count < 1 || option.count > 10000 || amount === null || amount < 0n || option.cost > 1e10 ||
      purchase.enabled && amount === 0n) return 'purchaseOptionsInvalid'
  }
  return ''
}

export function newPrize(): Prize {
  return { id: crypto.randomUUID(), name: '', type: 'balance', amount: 1, group_id: null,
    group_name: '', days: 0, fragment_count: 0, description: '', probability: 0,
    stock: null, enabled: true, display_only: false, hide_from_pool: false, display_probability: null, is_grand_prize: false }
}

export function normalizePrize(value: Prize): Prize {
  const prize = { ...value, name: value.name.trim(), description: value.description.trim(), hide_from_pool: value.hide_from_pool ?? false }
  prize.is_grand_prize = prize.type !== 'none' && value.is_grand_prize === true
  if (prize.type !== 'balance') prize.amount = 0
  if (prize.type !== 'subscription') { prize.group_id = null; prize.group_name = ''; prize.days = 0 }
  if (prize.type !== 'coupon') { delete prize.coupon_template_id; delete prize.coupon_name }
  if (prize.type !== 'fragment') { prize.fragment_count = 0; prize.fragment_id = ''; prize.fragment_name = '' }
  else prize.fragment_id = prize.fragment_id || defaultFragmentId
  if (prize.type !== 'custom') prize.description = ''
  if (prize.type === 'none') { prize.stock = null; prize.display_only = false }
  if (prize.display_only) prize.probability = 0
  return prize
}

export function probabilityTotal(prizes: Prize[]): number {
  return prizes.filter(p => p.enabled && !p.display_only)
    .reduce((sum, prize) => sum + Math.round(prize.probability * 100), 0) / 100
}

export function validatePrize(prize: Prize): string {
  if (!prize.name.trim() || prize.name.trim().length > 100 || !prizeTypes.includes(prize.type)) return 'prizeNameRequired'
  if (prize.hide_from_pool && prize.display_only) return 'visibilityConflict'
  if (prize.description.trim().length > 500) return 'descriptionTooLong'
  if (!Number.isFinite(prize.probability) || prize.probability < 0 || prize.probability > 100 ||
    Math.abs(prize.probability * 100 - Math.round(prize.probability * 100)) > 1e-7) return 'probabilityInvalid'
  const display = prize.display_probability
  if (display != null && (!Number.isFinite(display) || display < 0 || display > 100 ||
    Number(display.toFixed(2)) !== display)) return 'displayProbabilityInvalid'
  if (prize.stock !== null && (!Number.isSafeInteger(prize.stock) || prize.stock < 0)) return 'stockInvalid'
  if (prize.type === 'balance' && !positiveBalance(prize.amount)) return 'amountInvalid'
  if (prize.type === 'subscription' && (!positiveInteger(prize.group_id ?? 0) || !positiveInteger(prize.days) || prize.days > 36500)) return 'subscriptionInvalid'
  if (prize.type === 'coupon' && !positiveInteger(prize.coupon_template_id ?? 0)) return 'couponInvalid'
  if (prize.type === 'fragment' && (!positiveInteger(prize.fragment_count) || prize.fragment_count > 1e6)) return 'fragmentsInvalid'
  if (prize.type === 'custom' && !prize.description.trim()) return 'customRequired'
  return ''
}

export function validateConfig(config: Config): string {
  if (!config.title.trim() || config.title.trim().length > 100) return 'titleRequired'
  if (!positiveMoney(config.threshold_cny) || config.threshold_cny > 1e12) return 'thresholdInvalid'
  if (config.starts_at && config.ends_at && Date.parse(config.starts_at) >= Date.parse(config.ends_at)) return 'dateOrder'
  if ([config.starts_at, config.ends_at].some(value => value !== null && !Number.isFinite(Date.parse(value)))) return 'dateInvalid'
  if (config.recharge_basis === 'period' && !config.starts_at) return 'periodStartRequired'
  const purchaseError = validatePurchase(config)
  if (purchaseError) return purchaseError
  const invitationError = validateInvitation(config)
  if (invitationError) return invitationError
  const guaranteeError = validateGuarantee(config)
  if (guaranteeError) return guaranteeError
  for (const prize of config.prizes) { const error = validatePrize(prize); if (error) return error }
  if (Math.abs(probabilityTotal(config.prizes) - 100) > 1e-7 || config.prizes.length > 100) return 'probabilityTotal'
  if (!config.fragment_rules && (!positiveInteger(config.fragment_rule.required) || config.fragment_rule.required > 1e6 || !positiveBalance(config.fragment_rule.balance))) return 'exchangeInvalid'
  return validateFragments(config)
}

export function toBeijingInput(value: string | null): string {
  if (!value || !Number.isFinite(Date.parse(value))) return ''
  return new Date(Date.parse(value) + 8 * 60 * 60 * 1000).toISOString().slice(0, 16)
}

export function fromBeijingInput(value: string): string | null {
  if (!value) return null
  const time = Date.parse(`${value}:00+08:00`)
  return Number.isFinite(time) ? new Date(time).toISOString() : value
}

export function retryKey() {
  let signature = '', key = ''
  return {
    for(payload: unknown) { const next = JSON.stringify(payload); if (next !== signature || !key) { signature = next; key = crypto.randomUUID() } return key },
    clear() { signature = ''; key = '' }
  }
}
