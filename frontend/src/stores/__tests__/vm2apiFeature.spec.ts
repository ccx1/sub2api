import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useVM2APIFeatureStore } from '../vm2apiFeature'

const { getSettings, saveSettings } = vi.hoisted(() => ({ getSettings: vi.fn(), saveSettings: vi.fn() }))
vi.mock('@/api/admin/vm2apiFeature', () => ({
  getVM2APIFeatureSettings: getSettings,
  saveVM2APIFeatureSettings: saveSettings,
}))
beforeEach(() => { setActivePinia(createPinia()); vi.resetAllMocks() })

describe('VM feature state', () => {
  it('coalesces concurrent reads and retries a failed read', async () => {
    let rejectRead!: (error: Error) => void
    getSettings.mockReturnValueOnce(new Promise((_, reject) => { rejectRead = reject }))
    const store = useVM2APIFeatureStore()
    expect(store.enabled).toBe(false)
    const first = store.fetch(), second = store.fetch(true)
    rejectRead(new Error('Offline'))
    await expect(first).rejects.toThrow('Offline')
    await expect(second).rejects.toThrow('Offline')
    expect(getSettings).toHaveBeenCalledTimes(1)
    expect(store.loaded).toBe(false)
    getSettings.mockResolvedValueOnce({ enabled: true })
    await store.fetch()
    expect(store.enabled).toBe(true)
    expect(store.loaded).toBe(true)
  })

  it('keeps a successful save when an earlier read returns stale settings', async () => {
    let resolveRead!: (settings: { enabled: boolean }) => void
    getSettings.mockReturnValueOnce(new Promise(resolve => { resolveRead = resolve }))
    saveSettings.mockResolvedValueOnce({ enabled: false })
    const store = useVM2APIFeatureStore()
    const read = store.fetch()
    await store.save({ enabled: false })
    resolveRead({ enabled: true })
    expect(await read).toEqual({ enabled: false })
    expect(store.enabled).toBe(false)
    expect(store.loaded).toBe(true)
  })
})
