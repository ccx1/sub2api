import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getVM2APIFeatureSettings, saveVM2APIFeatureSettings } from '../admin/vm2apiFeature'

const { get, put } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, put } }))

describe('VM feature settings contract', () => {
  beforeEach(() => { vi.clearAllMocks() })
  it('reads and explicitly disables VM hosting through the admin settings endpoint', async () => {
    get.mockResolvedValue({ data: { enabled: true } })
    put.mockResolvedValue({ data: { enabled: false } })
    expect(await getVM2APIFeatureSettings()).toEqual({ enabled: true })
    expect(await saveVM2APIFeatureSettings({ enabled: false })).toEqual({ enabled: false })
    expect(get).toHaveBeenCalledWith('/admin/settings/vm2api')
    expect(put).toHaveBeenCalledWith('/admin/settings/vm2api', { enabled: false })
  })
})
