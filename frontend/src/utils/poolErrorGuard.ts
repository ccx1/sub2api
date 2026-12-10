import { listPlatformIds } from '@/constants/platformCatalog'

export interface PoolErrorGuardConfig {
  enabled: boolean
  threshold_percent: number
  window_minutes: number
  min_samples: number
}

export const poolErrorGuardPlatforms = listPlatformIds().filter(platform => platform !== 'antigravity')

export function readPoolErrorGuard(credentials?: Record<string, unknown>): PoolErrorGuardConfig {
  const raw = credentials?.pool_error_guard as Partial<PoolErrorGuardConfig> | undefined
  return { enabled: raw?.enabled === true, threshold_percent: raw?.threshold_percent ?? 90,
    window_minutes: raw?.window_minutes ?? 5, min_samples: raw?.min_samples ?? 20 }
}

export function validPoolErrorGuard(value: PoolErrorGuardConfig): boolean {
  return !value.enabled || (Number.isFinite(value.threshold_percent) && value.threshold_percent >= 0.01 && value.threshold_percent <= 100
    && Math.abs(value.threshold_percent * 100 - Math.round(value.threshold_percent * 100)) < 1e-8
    && Number.isInteger(value.window_minutes) && value.window_minutes >= 1 && value.window_minutes <= 60
    && Number.isInteger(value.min_samples) && value.min_samples >= 2 && value.min_samples <= 10000)
}

export function applyPoolErrorGuard(credentials: Record<string, unknown>, poolEnabled: boolean | undefined, value: PoolErrorGuardConfig): void {
  credentials.pool_error_guard = { ...value, enabled: poolEnabled !== false && value.enabled }
}
