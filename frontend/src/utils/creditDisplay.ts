import { ref, shallowRef } from 'vue'
import type { CreditDisplayMode, CreditDisplayScope, CreditDisplaySettings } from '@/types/creditDisplay'

const presets: Record<Exclude<CreditDisplayMode, 'custom'>, Omit<CreditDisplaySettings, 'scope'>> = {
  usd: { mode: 'usd', name: '美元', symbol: '$', position: 'prefix' },
  diamond: { mode: 'diamond', name: '钻石', symbol: '💎', position: 'prefix' },
  points: { mode: 'points', name: '积分', symbol: '积分', position: 'suffix' },
}

export function defaultCreditDisplaySettings(): CreditDisplaySettings {
  return { ...presets.usd, scope: 'users' }
}

const current = shallowRef(defaultCreditDisplaySettings())
const locale = ref('en')
const audience = ref<'user' | 'admin'>('user')

function normalizeCreditDisplayScope(scope: unknown): CreditDisplayScope {
  return scope === 'all' ? 'all' : 'users'
}

export function isValidCreditDisplaySettings(value: CreditDisplaySettings): boolean {
  if (value.scope !== undefined && value.scope !== 'users' && value.scope !== 'all') return false
  if (value.mode !== 'custom') return Object.prototype.hasOwnProperty.call(presets, value.mode)
  return !!value.name.trim() && !!value.symbol.trim() && [...value.name.trim()].length <= 32 &&
    [...value.symbol.trim()].length <= 16 && !/\p{Cc}/u.test(value.name + value.symbol) &&
    (value.position === 'prefix' || value.position === 'suffix')
}

export function normalizeCreditDisplaySettings(value?: Partial<CreditDisplaySettings> | null): CreditDisplaySettings {
  if (value?.scope !== undefined && value.scope !== 'users' && value.scope !== 'all') return defaultCreditDisplaySettings()
  const scope = normalizeCreditDisplayScope(value?.scope)
  if (!value || value.mode !== 'custom') {
    return { ...presets[value?.mode && Object.prototype.hasOwnProperty.call(presets, value.mode) ? value.mode as keyof typeof presets : 'usd'], scope }
  }
  const name = typeof value.name === 'string' ? value.name.trim() : ''
  const symbol = typeof value.symbol === 'string' ? value.symbol.trim() : ''
  if (!name || !symbol || [...name].length > 32 || [...symbol].length > 16 || /\p{Cc}/u.test(String(value.name) + String(value.symbol)) ||
      (value.position !== 'prefix' && value.position !== 'suffix')) {
    return defaultCreditDisplaySettings()
  }
  return { mode: 'custom', scope, name, symbol, position: value.position === 'suffix' ? 'suffix' : 'prefix' }
}

export function setCreditDisplaySettings(value?: Partial<CreditDisplaySettings> | null): void {
  current.value = normalizeCreditDisplaySettings(value)
}

export function setCreditDisplayAudience(value: 'user' | 'admin'): void {
  audience.value = value
}

export function creditDisplayAudienceForPath(path: string): 'user' | 'admin' {
  return path === '/admin' || path.startsWith('/admin/') ? 'admin' : 'user'
}

export function getConfiguredCreditDisplaySettings(): CreditDisplaySettings {
  return { ...current.value }
}

export function getCreditDisplaySettings(): CreditDisplaySettings {
  if (audience.value === 'admin' && current.value.scope === 'users') return defaultCreditDisplaySettings()
  return { ...current.value }
}

export function setCreditDisplayLocale(value: string): void {
  locale.value = value
}

export function creditUnitLabel(settings = getCreditDisplaySettings()): string {
  if (settings.mode === 'usd') return 'USD'
  if (settings.mode === 'custom') return settings.name
  if (settings.mode === 'diamond') return locale.value.startsWith('zh') ? '钻石' : 'Diamonds'
  return locale.value.startsWith('zh') ? '积分' : 'Points'
}

export type CreditBalanceLabel = 'balance' | 'current' | 'new' | 'after' | 'account' | 'wallet' | 'user' | 'credited' | 'available' | 'frozen' | 'total'

const balanceLabels = {
  zh: { balance: '余额', current: '当前余额', new: '新余额', after: '操作后余额', account: '账户余额', wallet: '钱包余额', user: '用户余额', credited: '到账余额', available: '可用余额', frozen: '冻结金额', total: '总余额' },
  en: { balance: 'Balance', current: 'Current Balance', new: 'New Balance', after: 'New Balance', account: 'Account Balance', wallet: 'Wallet Balance', user: 'User Balance', credited: 'Credited Balance', available: 'Available balance', frozen: 'Frozen balance', total: 'Total balance' },
}

export function creditBalanceLabel(kind: CreditBalanceLabel = 'balance', settings = getCreditDisplaySettings(), language = locale.value): string {
  const chinese = language.startsWith('zh')
  if (settings.mode === 'usd') return balanceLabels[chinese ? 'zh' : 'en'][kind]
  const name = settings.mode === 'diamond' ? '💎' : settings.mode === 'custom' ? settings.name : chinese ? '积分' : 'Points'
  const prefixes = chinese
    ? { balance: '', current: '当前', new: '新', after: '操作后', account: '账户', wallet: '钱包', user: '用户', credited: '到账', available: '可用', frozen: '冻结', total: '总' }
    : { balance: '', current: 'Current ', new: 'New ', after: 'New ', account: 'Account ', wallet: 'Wallet ', user: 'User ', credited: 'Credited ', available: 'Available ', frozen: 'Frozen ', total: 'Total ' }
  return prefixes[kind] + name
}

export function creditSymbol(settings = getCreditDisplaySettings()): string {
  return settings.mode === 'points' ? creditUnitLabel(settings) : settings.symbol
}

export function creditPrefix(settings = getCreditDisplaySettings()): string {
  return settings.position === 'prefix' ? creditSymbol(settings) : ''
}

export function creditSuffix(settings = getCreditDisplaySettings()): string {
  return settings.position === 'suffix' ? ` ${creditSymbol(settings)}` : ''
}

// 包装既有数字文本，保留各页面的小数精度；数值及存储单位不参与换算。
export function formatCreditValue(value: string | number, settings = getCreditDisplaySettings()): string {
  const text = String(value)
  const sign = /^[+\-−]/.test(text) ? text[0] : ''
  const unsigned = sign ? text.slice(1) : text
  return `${sign}${creditPrefix(settings)}${unsigned}${creditSuffix(settings)}`
}

export function formatCreditAmount(amount: number | null | undefined, fractionDigits?: number, settings = getCreditDisplaySettings()): string {
  const value = typeof amount === 'number' && Number.isFinite(amount) ? amount : 0
  const digits = fractionDigits ?? (value !== 0 && Math.abs(value) < 0.01 ? 8 : 2)
  return formatCreditValue(value.toFixed(Math.max(0, Math.min(8, digits))), settings)
}

export const creditDisplayMessages = {
  unit: () => creditUnitLabel(),
  balanceLabel: () => creditBalanceLabel(),
  currentBalanceLabel: () => creditBalanceLabel('current'),
  newBalanceLabel: () => creditBalanceLabel('new'),
  afterBalanceLabel: () => creditBalanceLabel('after'),
  accountBalanceLabel: () => creditBalanceLabel('account'),
  walletBalanceLabel: () => creditBalanceLabel('wallet'),
  userBalanceLabel: () => creditBalanceLabel('user'),
  creditedBalanceLabel: () => creditBalanceLabel('credited'),
  availableBalanceLabel: () => creditBalanceLabel('available'),
  frozenBalanceLabel: () => creditBalanceLabel('frozen'),
  totalBalanceLabel: () => creditBalanceLabel('total'),
  amount: (ctx: { named: (key: string) => unknown }) => formatCreditValue(String(ctx.named('amount'))),
  balance: (ctx: { named: (key: string) => unknown }) => formatCreditValue(String(ctx.named('balance'))),
  used: (ctx: { named: (key: string) => unknown }) => formatCreditValue(String(ctx.named('used'))),
}

export const creditDisplayDefaultMessages = { unit: 'USD', amount: '${amount}', balance: '${balance}', used: '${used}' }

export function defaultCreditDisplayMessages(language: 'zh' | 'en') {
  const labels = balanceLabels[language]
  return { ...creditDisplayDefaultMessages, balanceLabel: labels.balance, currentBalanceLabel: labels.current,
    newBalanceLabel: labels.new, afterBalanceLabel: labels.after, accountBalanceLabel: labels.account, walletBalanceLabel: labels.wallet, userBalanceLabel: labels.user,
    creditedBalanceLabel: labels.credited, availableBalanceLabel: labels.available,
    frozenBalanceLabel: labels.frozen, totalBalanceLabel: labels.total }
}
