import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import MonitorSettingsPanel from '../MonitorSettingsPanel.vue'

const mocks = vi.hoisted(() => ({ get: vi.fn(), save: vi.fn(), groups: vi.fn(), error: vi.fn() }))
vi.mock('vue-i18n', async importOriginal => ({ ...await importOriginal<object>(), useI18n: () => ({ t: (key: string) => key, te: () => true }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ cachedPublicSettings: { channel_monitor_enabled: true }, showError: mocks.error, showSuccess: vi.fn() }) }))
vi.mock('@/utils/featureFlags', () => ({ getChannelMonitorMode: () => 'v2', isChannelMonitorV2Mode: () => true }))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAllIncludingInactive: mocks.groups } } }))
vi.mock('@/api/channelMonitorV2', async importOriginal => ({ ...await importOriginal<object>(), getConfig: mocks.get, updateConfig: mocks.save }))

let wrapper: VueWrapper
beforeEach(() => {
  vi.clearAllMocks()
  mocks.get.mockResolvedValue({ version: 3, enabled: true, refresh_interval_seconds: 300, group_ids: [], ignored_error_categories: [], platforms: [{ platform: 'openai', enabled: false, models: [] }, { platform: 'anthropic', enabled: true, models: [] }] })
  mocks.groups.mockResolvedValue([{ id: 7, platform: 'custom-provider', name: 'Custom' }])
  mocks.save.mockImplementation(async value => ({ ...value, version: 4 }))
})
afterEach(() => wrapper?.unmount())

async function openSettings() {
  wrapper = mount(MonitorSettingsPanel, { global: { stubs: { RouterLink: true } } })
  await flushPromises()
}

describe('monitor platform controls', () => {
  it('preserves saved omissions and disabled platforms, adds disabled custom platforms and persists order', async () => {
    await openSettings()
    expect(wrapper.findAll('[data-platform]').map(row => row.attributes('data-platform'))).toEqual(['openai', 'anthropic'])
    await wrapper.get('[data-testid="new-platform"]').setValue('custom-provider')
    await wrapper.get('[data-testid="add-platform"]').trigger('click')
    const custom = wrapper.get('[data-platform="custom-provider"]')
    expect(custom.get('[role="switch"]').attributes('aria-checked')).toBe('false')
    await custom.get('[data-testid="platform-up"]').trigger('click')
    await wrapper.get('.page-header button').trigger('click')
    await flushPromises()
    const payload = mocks.save.mock.calls[0][0]
    expect(payload.platforms.map((item: { platform: string }) => item.platform)).toEqual(['openai', 'custom-provider', 'anthropic'])
    expect(payload.platforms[0].enabled).toBe(false)
    expect(payload.ignored_error_categories).toEqual([])
  })

  it('protects enabled custom platforms from removal and never removes factory controls', async () => {
    await openSettings()
    expect(wrapper.get('[data-platform="openai"]').find('[data-testid="platform-remove"]').exists()).toBe(false)
    await wrapper.get('[data-testid="new-platform"]').setValue('custom-provider')
    await wrapper.get('[data-testid="add-platform"]').trigger('click')
    const custom = wrapper.get('[data-platform="custom-provider"]')
    await custom.get('[role="switch"]').trigger('click')
    expect(custom.get('[data-testid="platform-remove"]').attributes('disabled')).toBeDefined()
    await custom.get('[role="switch"]').trigger('click')
    await custom.get('[data-testid="platform-remove"]').trigger('click')
    expect(wrapper.find('[data-platform="custom-provider"]').exists()).toBe(false)
  })
})
