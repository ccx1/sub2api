import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import MonitorSettingsPanel from '../MonitorSettingsPanel.vue'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { MonitorConfig } from '@/api/channelMonitorV2'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  groups: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))
vi.mock('@/api/channelMonitorV2', () => ({
  getConfig: mocks.getConfig,
  updateConfig: mocks.updateConfig,
  MONITOR_ERROR_CATEGORIES: ['authentication', 'network'],
}))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAllIncludingInactive: mocks.groups } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  cachedPublicSettings: { channel_monitor_enabled: true },
  showError: mocks.showError,
  showSuccess: mocks.showSuccess,
}) }))
vi.mock('@/utils/featureFlags', () => ({
  getChannelMonitorMode: () => 'v2',
  isChannelMonitorV2Mode: () => true,
}))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key, te: () => false }),
}))

function config(): MonitorConfig {
  return {
    version: 2,
    enabled: true,
    refresh_interval_seconds: 60,
    platforms: [
      { platform: 'openai', enabled: false, models: ['gpt-4'] },
      { platform: 'custom-provider', enabled: true, models: ['custom-model'] },
    ],
    group_ids: [42],
    ignored_error_categories: [],
    health_thresholds: {
      minimum_sample: 70, warning_error_rate: 0.1, critical_error_rate: 0.3,
      target_ttft_ms: 1500, warning_ttft_ms: 2000, critical_ttft_ms: 5000,
      warning_cache_rate: 0.7, critical_cache_rate: 0.4,
      error_weight: 0.5, ttft_weight: 0.3, cache_weight: 0.2,
    },
  }
}

async function panel(value = config()) {
  mocks.getConfig.mockResolvedValue(value)
  const wrapper = mount(MonitorSettingsPanel, { global: { stubs: { RouterLink: true, teleport: true } } })
  await flushPromises()
  return wrapper
}

function button(wrapper: Awaited<ReturnType<typeof panel>>, key: string) {
  return wrapper.findAll('button').find((item) => item.text() === 'channelMonitorV2.settings.' + key)!
}

async function add(wrapper: Awaited<ReturnType<typeof panel>>, platform: string) {
  await wrapper.get('[data-testid="new-platform"]').setValue(platform)
  await button(wrapper, 'addPlatform').trigger('click')
}

function availablePlatforms(wrapper: Awaited<ReturnType<typeof panel>>) {
  return wrapper.findAll('[data-testid="new-platform"] option').map(option => option.attributes('value'))
}

beforeEach(() => {
  vi.clearAllMocks()
  mocks.groups.mockResolvedValue([])
  mocks.updateConfig.mockImplementation(async (value) => JSON.parse(JSON.stringify(value)))
})

describe('MonitorSettingsPanel platform configuration', () => {
  it('adds a missing provider and saves its models without changing existing settings', async () => {
    const original = config()
    const wrapper = await panel(original)
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    expect(availablePlatforms(wrapper)).not.toContain('openai')

    await add(wrapper, 'deepseek')
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    expect(availablePlatforms(wrapper)).not.toContain('deepseek')
    const models = wrapper.findAll('input[type="text"]').at(-1)!
    await models.setValue(' deepseek-chat, deepseek-reasoner, deepseek-chat ')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledWith({
      ...original,
      platforms: [...original.platforms, {
        platform: 'deepseek', enabled: false, models: ['deepseek-chat', 'deepseek-reasoner'],
      }],
    })
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    expect(original.platforms).toHaveLength(2)

    const persisted = mocks.updateConfig.mock.results[0].value
    wrapper.unmount()
    const reloaded = await panel(await persisted)
    expect((reloaded.findAll('input[type="text"]').at(-1)!.element as HTMLInputElement).value).toBe('deepseek-chat, deepseek-reasoner')
    expect(availablePlatforms(reloaded)).not.toContain('deepseek')
    reloaded.unmount()
  })

  it('can start with no configured platforms and rejects duplicate additions', async () => {
    const wrapper = await panel({ ...config(), platforms: [] })
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    await add(wrapper, 'kimi')
    await add(wrapper, 'kimi')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig.mock.calls[0][0].platforms).toEqual([
      { platform: 'kimi', enabled: false, models: [] },
    ])
    wrapper.unmount()
  })

  it('restores the server config and available options when saving fails', async () => {
    const wrapper = await panel()
    mocks.updateConfig.mockRejectedValueOnce(new Error('save failed'))
    await add(wrapper, 'minimax')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalledOnce()
    expect(availablePlatforms(wrapper)).toContain('minimax')
    expect(wrapper.findAll('input[type="text"]')).toHaveLength(2)
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('keeps the selector idle after every supported platform is configured', async () => {
    const wrapper = await panel({
      ...config(),
      platforms: GROUP_PLATFORM_OPTIONS.map(({ value }) => ({ platform: value, enabled: true, models: [] })),
    })
    expect(availablePlatforms(wrapper)).toEqual([''])
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('keeps custom group platforms available and saves their disabled initial state', async () => {
    mocks.groups.mockResolvedValue([{ id: 8, name: 'Custom', platform: 'new-custom-provider' }])
    const wrapper = await panel()
    expect(availablePlatforms(wrapper)).toContain('new-custom-provider')
    await add(wrapper, 'new-custom-provider')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig.mock.calls[0][0].platforms.at(-1)).toEqual({
      platform: 'new-custom-provider', enabled: false, models: []
    })
    wrapper.unmount()
  })

  it('does not change platform membership while a save is pending', async () => {
    const wrapper = await panel()
    await add(wrapper, 'deepseek')
    let resolve!: (value: MonitorConfig) => void
    mocks.updateConfig.mockImplementationOnce(() => new Promise<MonitorConfig>(done => { resolve = done }))
    await button(wrapper, 'save').trigger('click')
    expect(wrapper.get('[data-testid="new-platform"]').attributes('disabled')).toBeDefined()
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    const platformRows = wrapper.findAll('[data-platform]').length
    await wrapper.get('[data-testid="new-platform"]').setValue('kimi')
    await button(wrapper, 'addPlatform').trigger('click')
    expect(wrapper.findAll('[data-platform]')).toHaveLength(platformRows)
    resolve(mocks.updateConfig.mock.calls[0][0])
    await flushPromises()
    wrapper.unmount()
  })

  it('enforces the local maximum of 64 configured platforms', async () => {
    const wrapper = await panel({ ...config(), platforms: Array.from({ length: 64 }, (_, index) => ({
      platform: `custom-${index}`, enabled: false, models: []
    })) })
    await wrapper.get('[data-testid="new-platform"]').setValue('deepseek')
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    await button(wrapper, 'addPlatform').trigger('click')
    expect(wrapper.findAll('[data-platform]')).toHaveLength(64)
    wrapper.unmount()
  })
})
