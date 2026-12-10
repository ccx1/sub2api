import { apiClient } from '../client'

export interface OAuthPoolPolicy {
  enabled: boolean; observe_only: boolean; source_account_ids: number[]; source_group_ids: number[]; target_account_ids: number[]
  capacity_enabled: boolean; metric_enabled: boolean; combination: 'any' | 'all'; capacity_mode: 'available' | 'quota'
  available_threshold: number; recovery_available: number; minimum_samples: number; metric_threshold: number; window_seconds: number
  trigger_seconds: number; recovery_seconds: number; recovery_action: 'keep' | 'disable' | 'pause'; pause_minutes: number
  cooldown_seconds: number; timezone: string; revision: string
}
export interface OAuthPoolState {
  phase: string; active: boolean; since?: string; last_action?: string
  observation: { at: string; total: number; available: number; exhausted: number; unknown: number; inventory_ok: boolean; samples: number; metric?: number }
}
export interface OAuthStaticProxyPolicy {
  enabled: boolean; apply_to_new: boolean; platforms: string[]; group_ids: number[]; account_ids: number[]; proxy_ids: number[]
  daily_limit: number; timezone: string; revision: string
}
export interface OAuthStaticProxyEntry { id: number; host: string; used_today: number; eligible: boolean }
const root = '/admin/account-ops'
export const oauthOpsPoliciesAPI = {
  pool: async (signal?: AbortSignal) => (await apiClient.get<{ config: OAuthPoolPolicy; state?: OAuthPoolState }>(`${root}/oauth-pool-policy`, { signal })).data,
  savePool: async (config: OAuthPoolPolicy) => (await apiClient.put<{ config: OAuthPoolPolicy }>(`${root}/oauth-pool-policy`, config)).data,
  proxy: async (signal?: AbortSignal) => (await apiClient.get<{ config: OAuthStaticProxyPolicy; pool: OAuthStaticProxyEntry[] }>(`${root}/oauth-static-proxy-policy`, { signal })).data,
  saveProxy: async (config: OAuthStaticProxyPolicy) => (await apiClient.put<{ config: OAuthStaticProxyPolicy }>(`${root}/oauth-static-proxy-policy`, config)).data
}

export function parsePolicyIDs(value: string): number[] | undefined {
  if (!value.trim()) return []
  const values = value.split(/[\s,，]+/).filter(Boolean).map(Number)
  return values.length <= 1000 && values.every(id => Number.isSafeInteger(id) && id > 0) && new Set(values).size === values.length ? values : undefined
}
export function validPolicyTimezone(value: string): boolean {
  if (!value || value === 'Local') return false
  try { new Intl.DateTimeFormat('en', { timeZone: value }).format(); return true } catch { return false }
}
