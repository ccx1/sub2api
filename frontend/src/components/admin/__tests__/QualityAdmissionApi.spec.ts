import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getQualityAdmission, saveQualityAdmission, type QualityAdmissionPolicy } from '@/api/admin/qualityAdmission'

const client = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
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
    const policy: QualityAdmissionPolicy = { revision: 4, generation: 1, enabled: false, target_group_id: 0, membership_mode: 'replace', max_members: 23, required_passes: 15, max_attempts: 45, interval_seconds: 30, timeout_seconds: 120, standby_ttl_seconds: 3600, model_id: '', prompt: '', expected_answer: '', reasoning_effort: 'medium', judge: null }
    const saved = { ...policy, revision: 5 }
    client.put.mockResolvedValue({ data: saved })
    expect(await saveQualityAdmission(policy)).toEqual(saved)
    expect(client.put).toHaveBeenCalledWith('/admin/quality-admission', policy)
  })
})
