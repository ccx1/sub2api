import type { BalancePurchaseConfig, BalancePurchaseOption } from './types'

const scale = 100000000n

/** 按十进制解析余额；不能先乘浮点数再舍入，否则大额档位会显示错误价格。 */
export function balanceMinor(value: number): bigint | null {
  if (!Number.isFinite(value)) return null
  const match = /^(-?)(\d+)(?:\.(\d+))?(?:e([+-]?\d+))?$/i.exec(String(value))
  if (!match) return null
  const digits = BigInt(match[2] + (match[3] || ''))
  const shift = Number(match[4] || 0) - (match[3]?.length || 0) + 8
  let amount: bigint
  if (shift >= 0) amount = digits * 10n ** BigInt(shift)
  else {
    const divisor = 10n ** BigInt(-shift)
    if (digits % divisor !== 0n) return null
    amount = digits / divisor
  }
  return match[1] ? -amount : amount
}

function formatMinor(value: bigint): string {
  const sign = value < 0n ? '-' : '', amount = value < 0n ? -value : value
  const fraction = (amount % scale).toString().padStart(8, '0').replace(/0+$/, '')
  return `${sign}${amount / scale}${fraction ? '.' + fraction : ''}`
}

export function formatBalance(value: number): string {
  const amount = balanceMinor(value)
  return amount === null ? '—' : formatMinor(amount)
}

export function multiplyBalance(value: number, count: number): number | null {
  const amount = balanceMinor(value)
  return amount === null || !Number.isSafeInteger(count) ? null : Number(formatMinor(amount * BigInt(count)))
}

export function legacyPurchaseOptions(unitPrice: number): BalancePurchaseOption[] {
  return [1, 5, 10, 20, 50, 100].map(count => ({ id: `legacy-${count}`, count, cost: multiplyBalance(unitPrice, count) ?? NaN }))
}

export function purchaseOptions(config?: BalancePurchaseConfig): BalancePurchaseOption[] {
  if (!config) return []
  return config.options ?? legacyPurchaseOptions(config.unit_price)
}

export function canAffordBalance(balance: number, cost: number): boolean {
  const available = balanceMinor(balance), needed = balanceMinor(cost)
  return available !== null && needed !== null && needed > 0n && available >= needed
}
