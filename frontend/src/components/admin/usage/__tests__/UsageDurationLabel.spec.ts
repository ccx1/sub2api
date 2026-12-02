import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { AdminUsageLog } from '@/types'
import zhDashboard from '@/i18n/locales/zh/dashboard'
import enDashboard from '@/i18n/locales/en/dashboard'
import zhTiming from '@/i18n/locales/zh/requestTiming'
import enTiming from '@/i18n/locales/en/requestTiming'
import UsageTable from '../UsageTable.vue'
import UsageTimingDialog from '../UsageTimingDialog.vue'

const mocks = vi.hoisted(() => ({ getTiming: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
vi.mock('@/api/admin/usageTiming', () => ({ getUsageTiming: mocks.getTiming }))
const row = { id: 42, model: 'fixture', request_id: 'fixture', duration_ms: 1234, first_token_ms: 100,
  output_tokens: 20, created_at: '2026-11-27', input_tokens: 1 } as AdminUsageLog
const locales = { zh: { ...zhDashboard, requestTiming: zhTiming }, en: { ...enDashboard, requestTiming: enTiming } }
const wrappers: ReturnType<typeof mount>[] = []
afterEach(() => { wrappers.splice(0).forEach(wrapper => wrapper.unmount()); vi.clearAllMocks() })

describe('server total duration labels preserve local diagnostics', () => {
  it.each(['zh', 'en'] as const)('uses the same accurate %s label for admin and user tables', async locale => {
    mocks.getTiming.mockResolvedValue({ traces: [{ trace_id: 'fixture-trace', started_at: '2026-11-27', total_ms: 1500,
      status: 200, outcome: 'success', terminal: 'completed', events: { first_visible: 100 },
      body_bytes: 20, body_complete: true, body_read_ms: 1, downstream_bytes: 100,
      downstream_write_ms: 1, downstream_error: false, client_disconnect: false, canceled: false,
      spans: [{ name: 'user_queue', start_ms: 0, end_ms: 20 }], attempts: [],
    }], retention_days: 30 })
    for (const audience of ['admin', 'user'] as const) {
      const wrapper = mount(UsageTable, {
        props: { data: [row], columns: [{ key: 'latency', label: 'Timing' }],
          cacheRateAudience: audience, showAccountBilling: audience === 'admin', enableTimingDetails: true },
        global: { plugins: [createI18n({ legacy: false, locale, messages: locales })], stubs: {
          DataTable: { props: ['data'], template: '<div><slot name="cell-latency" :row="data[0]" /></div>' },
          Icon: true, BaseDialog: { template: '<section><slot /></section>' },
        } },
      })
      wrappers.push(wrapper)
      expect(wrapper.get('.row-start-2.col-start-2').text()).toBe(locale === 'zh' ? '服务端总耗时' : 'Server total')
      expect(wrapper.get('.row-start-2.col-start-3').text()).toContain('1.23s')
      await wrapper.get(`button[aria-label="${locales[locale].requestTiming.title}"]`).trigger('click')
      await flushPromises()
      expect(wrapper.findComponent(UsageTimingDialog).props('record')).toMatchObject({ id: 42 })
      expect(mocks.getTiming).toHaveBeenCalledWith(42, expect.anything())
      expect(wrapper.text()).toContain(locales[locale].requestTiming.timeline)
      expect(wrapper.text()).toContain(locales[locale].requestTiming.legacyFirst)
      expect(wrapper.text()).toContain(locales[locale].requestTiming.legacyTotal)
      expect(locales[locale].requestTiming.legacyTotal).toBe(locales[locale].usage.latencyDuration)
    }
  })
})
