import type { CostGuardConfig } from '@/api/admin/costGuard'

export const defaultCostGuardConfig = (): CostGuardConfig => ({
  enabled: false, auto_resume: true, max_rate_multiplier: 1,
  max_age_seconds: 900, hysteresis_percent: 5
})

export function readCostGuardConfig(value: unknown): CostGuardConfig {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return defaultCostGuardConfig()
  const input = value as Partial<CostGuardConfig>
  return { ...defaultCostGuardConfig(), ...input, enabled: input.enabled === true, auto_resume: input.auto_resume !== false }
}

export function costGuardConfigValid(config: CostGuardConfig): boolean {
  return (!config.enabled || (Number.isFinite(config.max_rate_multiplier) && config.max_rate_multiplier > 0 && config.max_rate_multiplier <= 1000)) &&
    Number.isInteger(config.max_age_seconds) && config.max_age_seconds >= 60 && config.max_age_seconds <= 3600 &&
    Number.isFinite(config.hysteresis_percent) && config.hysteresis_percent > 0 && config.hysteresis_percent <= 50
}
