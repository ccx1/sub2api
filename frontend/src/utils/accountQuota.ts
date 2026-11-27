import type { AccountType } from '@/types'

/** 支持账号配额（总/日/周上限、quota_used 累加、超限停调度）的账号类型，与后端 AccountTypeSupportsQuota 一致。 */
export function supportsAccountQuota(type?: AccountType | null): boolean {
  return type === 'apikey' || type === 'bedrock' || type === 'service_account'
}

export const accountQuotaFields = [
  ['quota_limit', 'total', 'number'], ['quota_daily_limit', 'daily', 'number'],
  ['quota_weekly_limit', 'weekly', 'number'], ['quota_daily_reset_mode', 'dailyMode', 'mode'],
  ['quota_daily_reset_hour', 'dailyHour', 'number'], ['quota_weekly_reset_mode', 'weeklyMode', 'mode'],
  ['quota_weekly_reset_day', 'weeklyDay', 'number'], ['quota_weekly_reset_hour', 'weeklyHour', 'number'],
  ['quota_reset_timezone', 'timezone', 'text'],
  ...(['daily', 'weekly', 'total'] as const).flatMap(dim => [
    [`quota_notify_${dim}_enabled`, `${dim}Notify`, 'boolean'],
    [`quota_notify_${dim}_threshold`, `${dim}Threshold`, 'number'],
    [`quota_notify_${dim}_threshold_type`, `${dim}ThresholdType`, 'thresholdType']
  ])
] as readonly (readonly string[])[]

export function accountQuotaPatchError(extra: Record<string, unknown>): string | null {
  for (const [key, , kind] of accountQuotaFields) {
    const value = extra[key]
    if (value == null) continue
    if (kind === 'number' && (typeof value !== 'number' || !Number.isFinite(value) || value < 0)) return 'admin.accounts.quotaPatch.invalid'
    if (key.endsWith('_hour') && (!Number.isInteger(value) || Number(value) > 23)) return 'admin.accounts.quotaPatch.invalid'
    if (key.endsWith('_day') && (!Number.isInteger(value) || Number(value) > 6)) return 'admin.accounts.quotaPatch.invalid'
    if (key === 'quota_reset_timezone') {
      try { if (!value) return 'admin.accounts.quotaPatch.invalid'; new Intl.DateTimeFormat('en', { timeZone: String(value) }).format() }
      catch { return 'admin.accounts.quotaPatch.invalid' }
    }
  }
  return null
}
