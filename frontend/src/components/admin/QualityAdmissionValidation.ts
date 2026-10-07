import { admissionNumericFields, continuousAdmissionNumericFields, type QualityAdmissionPolicy } from '@/api/admin/qualityAdmission'
import type { AdminGroup } from '@/types'

type Translate = (key: string, values?: Record<string, string | number>) => string
const bytes = (value = '') => new TextEncoder().encode(value).length
export const isAdmissionGroup = (group: AdminGroup) => group.status === 'active' && group.platform === 'openai' && group.subscription_type === 'standard'

export function validateAdmissionPolicy(policy: QualityAdmissionPolicy | null, groups: AdminGroup[], t: Translate): string {
  if (!policy) return ''
  const nameLength = Array.from(policy.name.trim()).length
  if (nameLength < 1 || nameLength > 80) return t('qualityAdmission.invalidName')
  const invalid = admissionNumericFields.find(field => !Number.isInteger(policy[field.key]) || policy[field.key] < field.min || policy[field.key] > field.max)
  if (invalid) return t('qualityAdmission.invalidRange', { field: t(`qualityAdmission.fields.${invalid.key}`), min: invalid.min, max: invalid.max })
  const continuousInvalid = continuousAdmissionNumericFields.find(field => !Number.isInteger(policy[field.key]) || policy[field.key] < field.min || policy[field.key] > field.max)
  if (continuousInvalid) return t('qualityAdmission.invalidRange', { field: t(`qualityAdmission.fields.${continuousInvalid.key}`), min: continuousInvalid.min, max: continuousInvalid.max })
  if (policy.max_attempts < policy.required_passes) return t('qualityAdmission.invalidAttempts')
  if (!['minimal', 'low', 'medium', 'high', 'xhigh'].includes(policy.reasoning_effort)) return t('qualityAdmission.invalidEffort')
  if (bytes(policy.model_id) > 100 || bytes(policy.prompt) > 32000 || bytes(policy.expected_answer) > 4000 || bytes(policy.judge?.model_id) > 100 || bytes(policy.judge?.prompt) > 16000) return t('qualityAdmission.invalidText')
  if (/[*\r\n\t]/.test(policy.model_id) || /[*\r\n\t]/.test(policy.judge?.model_id || '')) return t('qualityAdmission.invalidModel')
  if (policy.match_group_ids.length > 50) return t('qualityAdmission.invalidMatchGroups')
  const ids = [policy.source_group_id, policy.target_group_id, ...(policy.failure_mode === 'group' ? [policy.failure_group_id] : [])].filter(Boolean)
  if (new Set(ids).size !== ids.length) return t('qualityAdmission.distinctGroups')
  if (!policy.enabled) return ''
  if (!policy.source_group_id || !policy.target_group_id || (policy.failure_mode === 'group' && !policy.failure_group_id)) return t('qualityAdmission.missingRouting')
  if (!policy.model_id.trim() || !policy.prompt.trim() || !policy.expected_answer.trim() || !policy.judge?.group_id || !policy.judge.model_id.trim() || !policy.judge.prompt.trim()) return t('qualityAdmission.missingConfig')
  if (ids.some(id => !groups.some(group => group.id === id && isAdmissionGroup(group))) || !groups.some(group => group.id === policy.judge?.group_id && group.status === 'active')) return t('qualityAdmission.invalidGroup')
  if (policy.precheck_enabled && policy.match_group_ids.some(id => !groups.some(group => group.id === id && isAdmissionGroup(group)))) return t('qualityAdmission.invalidMatchGroup')
  return ''
}
