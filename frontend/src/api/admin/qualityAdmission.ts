import { apiClient } from '../client'
import type { QualityJudgeConfig } from '@/types'

export interface QualityAdmissionPolicy {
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
  model_id: string
  prompt: string
  expected_answer: string
  reasoning_effort: string
  judge?: QualityJudgeConfig | null
}

export interface QualityAdmissionCandidate {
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

export const admissionNumericFields = [
  { key: 'max_members', min: 1, max: 64 },
  { key: 'required_passes', min: 1, max: 100 },
  { key: 'max_attempts', min: 1, max: 1000 },
  { key: 'interval_seconds', min: 5, max: 3600 },
  { key: 'timeout_seconds', min: 5, max: 300 },
  { key: 'standby_ttl_seconds', min: 60, max: 86400 }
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
