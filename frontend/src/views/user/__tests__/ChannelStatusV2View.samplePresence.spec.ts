import { flushPromises, shallowMount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import ChannelStatusV2View from '../ChannelStatusV2View.vue'

const fixture = vi.hoisted(() => ({ admin: false, samples: false }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ replace: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAdmin: fixture.admin }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('@/utils/featureFlags', () => ({
  isChannelMonitorThroughputHidden: () => true,
  isChannelMonitorUserRankingHidden: () => true,
}))
vi.mock('@/api/channelMonitorV2', () => ({
  getDimensions: async () => ({ platforms: [], groups: [], models: [] }),
  getSnapshot: async () => ({
    metrics: { has_samples: fixture.admin ? undefined : fixture.samples, request_count: fixture.admin && fixture.samples ? 5 : 0,
      error_rate: 0, rpm: 0, tpm: 0, cache_rate: 0, ttft: { p50_ms: null } },
    health: { overall: 'unknown' }, coverage: { coverage_complete: true }, config: {},
  }),
  getMatrix: async () => ({ items: [], coverage: {} }),
  getModels: async () => ({ items: [] }),
}))

describe('ChannelStatusV2 summary rate', () => {
  it.each([[false, false, '-'], [false, true, '100.0%'], [true, false, '-'], [true, true, '100.0%']] as const)(
    'admin=%s, sampled=%s', async (admin, samples, expected) => {
      Object.assign(fixture, { admin, samples })
      const wrapper = shallowMount(ChannelStatusV2View, { global: {
        plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false })],
        stubs: { AppLayout: { template: '<main><slot /></main>' } },
      } })
      try {
        await flushPromises()
        expect(wrapper.find('metric-cell-stub[label="channelMonitorV2.metrics.successRate"]').attributes('value')).toBe(expected)
      } finally {
        wrapper.unmount()
      }
    },
  )
})
