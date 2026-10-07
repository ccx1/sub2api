import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getQualityAdmission, saveQualityAdmission, listQualityAdmissionRules, getQualityAdmissionRule, saveQualityAdmissionRule, deleteQualityAdmissionRule, type QualityAdmissionPolicy } from '@/api/admin/qualityAdmission'

const client = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), delete: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: client }))
beforeEach(() => vi.resetAllMocks())

describe('quality admission API contract', () => {
  it('passes explicit pagination and returns the unwrapped snapshot', async () => {
    const data = { policy: { revision: 4 }, items: [], total: 43, page: 3, page_size: 20 }
    client.get.mockResolvedValue({ data })
    expect(await getQualityAdmission(3, 20)).toEqual(data)
    expect(client.get).toHaveBeenCalledWith('/admin/quality-admission', { params: { page: 3, page_size: 20 } })
  })

  it('sends the complete revisioned policy and returns the saved policy', async () => {
    const policy: QualityAdmissionPolicy = { id: 1, name: 'Rule', source_group_id: 1, failure_mode: 'original', failure_group_id: 0, precheck_enabled: true, match_group_ids: [2], revision: 4, generation: 1, enabled: false, target_group_id: 0, membership_mode: 'replace', max_members: 23, required_passes: 15, max_attempts: 45, interval_seconds: 30, timeout_seconds: 120, standby_ttl_seconds: 3600, continuous_check_enabled: false, continuous_check_interval_seconds: 3600, continuous_max_attempts: 0, model_id: '', prompt: '', expected_answer: '', reasoning_effort: 'medium', judge: null }
    const saved = { ...policy, revision: 5 }
    client.put.mockResolvedValue({ data: saved })
    expect(await saveQualityAdmission(policy)).toEqual(saved)
    expect(client.put).toHaveBeenCalledWith('/admin/quality-admission', policy)
  })

  it('lists rules with server defaults and pages a specific rule', async () => {
    const rules = { items: [], defaults: { max_members: 10 } }
    client.get.mockResolvedValueOnce({ data: rules })
    expect(await listQualityAdmissionRules()).toEqual(rules)
    expect(client.get).toHaveBeenLastCalledWith('/admin/quality-admission/rules')
    client.get.mockResolvedValueOnce({ data: { page: 2, items: [] } })
    await getQualityAdmissionRule(7, 2, 20)
    expect(client.get).toHaveBeenLastCalledWith('/admin/quality-admission/rules/7', { params: { page: 2, page_size: 20 } })
  })

  it('creates with POST, updates the selected ID and deletes with revision fencing', async () => {
    const draft = { id: 0, revision: 0, name: 'Draft' } as QualityAdmissionPolicy
    const saved = { ...draft, id: 7, revision: 1 }
    client.post.mockResolvedValue({ data: saved })
    expect(await saveQualityAdmissionRule(draft)).toEqual(saved)
    expect(client.post).toHaveBeenCalledWith('/admin/quality-admission/rules', draft)
    client.put.mockResolvedValue({ data: { ...saved, revision: 2 } })
    await saveQualityAdmissionRule(saved)
    expect(client.put).toHaveBeenCalledWith('/admin/quality-admission/rules/7', saved)
    await deleteQualityAdmissionRule(7, 2)
    expect(client.delete).toHaveBeenCalledWith('/admin/quality-admission/rules/7', { params: { revision: 2 } })
  })
})
