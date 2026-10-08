import { apiClient } from '../client'
import type { SharedPage, SharedPlatform } from '../sharedPool'
import type { AdminGroup } from '@/types'

export interface ExclusiveCode {
  id: number; code: string; platform: SharedPlatform; tiers: string[]
  max_activations: number; used_activations: number; remaining_activations: number
  validity_days: number; with_proxy: boolean; status: string; disabled: boolean
  bound_user_id: number | null; expires_at: string | null
  service_started_at: string | null; service_expires_at: string | null; created_at: string; notes: string
}
export interface ExclusiveGenerateInput {
  count: number; platform: SharedPlatform; tiers: string[]; max_activations: number
  validity_days: number; with_proxy: boolean; expires_at: string | null; notes: string
}
export interface ExclusiveCodeAdjustment {
  max_activations?: number; delta?: number; void_remaining?: boolean; clear_binding?: boolean
  disabled?: boolean; tiers?: string[]; validity_days?: number; with_proxy?: boolean; reason: string
}
export interface ExclusiveActivation {
  id: number; account_id: number; owner_user_id: number; redeem_code_id: number
  account_tier: string; with_proxy: boolean; activated_at: string; expires_at: string
  status: string; revoked_at: string | null; revoked_by: number | null; revoke_reason: string
}
export interface ExclusiveSettings {
  enabled: boolean; quality_rule_ids: Partial<Record<SharedPlatform, Record<string, number>>>
}
export interface ExclusiveCodeFilters {
  search?: string; status?: string; platform?: SharedPlatform | ''; remaining_only?: boolean
}
const path = '/admin/exclusive'
export const exclusiveAdminAPI = {
  privateGroups: async (page = 1, search = '') => (await apiClient.get<SharedPage<AdminGroup>>('/admin/groups', { params: { kind: 'private', page, page_size: 20, search } })).data,
  setGroupStatus: async (id: number, status: 'active' | 'inactive') => (await apiClient.put<AdminGroup>(`/admin/groups/${id}`, { status })).data,
  codes: async (page = 1, filters: ExclusiveCodeFilters = {}) => (await apiClient.get<SharedPage<ExclusiveCode>>(`${path}/codes`, { params: { page, page_size: 20, ...filters } })).data,
  generate: async (input: ExclusiveGenerateInput) => (await apiClient.post<ExclusiveCode[]>(`${path}/codes`, input)).data,
  adjust: async (id: number, input: ExclusiveCodeAdjustment) => (await apiClient.patch<ExclusiveCode>(`${path}/codes/${id}`, input)).data,
  batch: async (ids: number[], input: ExclusiveCodeAdjustment) => (await apiClient.post<{ items: { id: number; error?: string }[] }>(`${path}/codes/batch`, { ids, ...input })).data,
  activations: async (id: number, page = 1) => (await apiClient.get<SharedPage<ExclusiveActivation>>(`${path}/codes/${id}/activations`, { params: { page, page_size: 20 } })).data,
  revoke: async (id: number, reason: string) => (await apiClient.post(`${path}/activations/${id}/revoke`, { reason })).data,
  settings: async () => (await apiClient.get<ExclusiveSettings>(`${path}/settings`)).data,
  saveSettings: async (input: ExclusiveSettings) => (await apiClient.put<ExclusiveSettings>(`${path}/settings`, input)).data,
  identity: async (id: number, fields: Record<string, string>, reason: string) => (await apiClient.put(`/admin/shared-pool/accounts/${id}/upstream-identity`, { fields, reason })).data
}
