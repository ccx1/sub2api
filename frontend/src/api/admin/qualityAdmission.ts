import { apiClient } from '../client'
import type { QualityJudgeConfig } from '@/types'

export interface QualityAdmissionPolicy {
  id: number
  name: string
  source_group_id: number
  failure_mode: 'original' | 'group'
  failure_group_id: number
  precheck_enabled: boolean
  match_group_ids: number[]
  revision: number
  generation: number
  activated_at?: string | null
  enabled: boolean
  target_group_id: number
  membership_mode: 'append' | 'replace'
  max_members: number
  required_passes: number
  max_attempts: number
  interval_seconds: number
  timeout_seconds: number
  standby_ttl_seconds: number
  /** Re-check accounts that are already in the preferred group. */
  continuous_check_enabled: boolean
  continuous_check_interval_seconds: number
  /** 0 means unlimited continuous re-check attempts. */
  continuous_max_attempts: number
  model_id: string
  prompt: string
  expected_answer: string
  reasoning_effort: string
  judge?: QualityJudgeConfig | null
}

export interface QualityAdmissionCandidate {
  rule_id: number
  account_id: number
  account_name: string
  shared: boolean
  status: string
  consecutive_passes: number
  attempts: number
  reason: string
  last_checked_at?: string | null
  next_check_at?: string | null
  qualified_at?: string | null
  admitted_at?: string | null
  updated_at: string
}

export interface QualityAdmissionSnapshot {
  policy: QualityAdmissionPolicy
  summary: { members: number; managed_members: number; standby: number; checking: number; failed: number }
  items: QualityAdmissionCandidate[]
  total: number
  page: number
  page_size: number
}

export interface QualityAdmissionRules {
  items: QualityAdmissionPolicy[]
  defaults: QualityAdmissionPolicy
}

export const admissionNumericFields = [
  { key: 'max_members', min: 1, max: 64 },
  { key: 'required_passes', min: 1, max: 100 },
  { key: 'max_attempts', min: 1, max: 1000 },
  { key: 'interval_seconds', min: 5, max: 3600 },
  { key: 'timeout_seconds', min: 5, max: 300 },
  { key: 'standby_ttl_seconds', min: 60, max: 86400 }
] as const

export const continuousAdmissionNumericFields = [
  { key: 'continuous_check_interval_seconds', min: 60, max: 86400 },
  { key: 'continuous_max_attempts', min: 0, max: 1000 }
] as const

export async function getQualityAdmission(page = 1, pageSize = 20): Promise<QualityAdmissionSnapshot> {
  const { data } = await apiClient.get<QualityAdmissionSnapshot>('/admin/quality-admission', {
    params: { page, page_size: pageSize }
  })
  return data
}

export async function saveQualityAdmission(policy: QualityAdmissionPolicy): Promise<QualityAdmissionPolicy> {
  const { data } = await apiClient.put<QualityAdmissionPolicy>('/admin/quality-admission', policy)
  return data
}

export async function listQualityAdmissionRules(): Promise<QualityAdmissionRules> {
  const { data } = await apiClient.get<QualityAdmissionRules>('/admin/quality-admission/rules')
  return data
}

export async function getQualityAdmissionRule(id: number, page = 1, pageSize = 20): Promise<QualityAdmissionSnapshot> {
  const { data } = await apiClient.get<QualityAdmissionSnapshot>(`/admin/quality-admission/rules/${id}`, {
    params: { page, page_size: pageSize }
  })
  return data
}

export async function saveQualityAdmissionRule(policy: QualityAdmissionPolicy): Promise<QualityAdmissionPolicy> {
  const { data } = policy.id === 0
    ? await apiClient.post<QualityAdmissionPolicy>('/admin/quality-admission/rules', policy)
    : await apiClient.put<QualityAdmissionPolicy>(`/admin/quality-admission/rules/${policy.id}`, policy)
  return data
}

export async function deleteQualityAdmissionRule(id: number, revision: number): Promise<void> {
  await apiClient.delete(`/admin/quality-admission/rules/${id}`, { params: { revision } })
}
