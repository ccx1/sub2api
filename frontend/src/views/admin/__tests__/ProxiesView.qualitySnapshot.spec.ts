import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import ProxiesView from '../ProxiesView.vue'

const { list, getAllWithCount, listGroups, checkProxyQuality } = vi.hoisted(() => ({
  list: vi.fn(), getAllWithCount: vi.fn(), listGroups: vi.fn(), checkProxyQuality: vi.fn()
}))
vi.mock('@/api/admin', () => ({ adminAPI: { proxies: { list, getAllWithCount, listGroups, checkProxyQuality } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))
const mountView = () => shallowMount(ProxiesView, { global: { stubs: {
  AppLayout: { template: '<div><slot /></div>' },
  TablePageLayout: { template: '<div><slot name="table" /></div>' },
  DataTable: { props: ['data'], template: '<div v-for="row in data" :key="row.id"><slot name="cell-location" :row="row" /><slot name="cell-created_at" :row="row" /><slot name="cell-actions" :row="row" /><pre data-test="snapshot">{{ JSON.stringify(row) }}</pre></div>' },
  BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }
} } })
let wrapper: ReturnType<typeof mountView>
beforeEach(() => {
  vi.clearAllMocks()
  list.mockResolvedValue({ items: [{ id: 9, name: 'proxy', protocol: 'http', host: 'proxy.invalid', port: 8080, status: 'active', ip_address: '192.0.2.1', country: 'old', region: 'old' }], total: 1, pages: 1 })
  getAllWithCount.mockResolvedValue([]); listGroups.mockResolvedValue([])
})
afterEach(() => wrapper?.unmount())

describe('proxy quality snapshots', () => {
  it.each([true, false])('updates exit location or clears stale fields when connectivity passes=%s', async connected => {
    checkProxyQuality.mockResolvedValue({ score: 80, grade: 'B', summary: 'checked', checked_at: 1795996800,
      exit_ip: '198.51.100.2', country: 'new', country_code: 'US', region: 'CA', city: 'Example', base_latency_ms: 22,
      passed_count: connected ? 1 : 0, failed_count: connected ? 0 : 1, warn_count: 0, challenge_count: 0,
      items: [{ target: 'base_connectivity', status: connected ? 'pass' : 'fail' }] })
    wrapper = mountView(); await flushPromises()
    expect(wrapper.text()).toContain('192.0.2.1')
    await wrapper.findAll('button').find(button => button.text() === 'admin.proxies.qualityCheck')!.trigger('click')
    await flushPromises()
    expect(checkProxyQuality).toHaveBeenCalledWith(9)
    const snapshot = JSON.parse(wrapper.get('[data-test="snapshot"]').text())
    expect(snapshot.latency_checked_at).toMatch(/^\d{4}-\d{2}-\d{2}T/)
    expect(snapshot.latency_status).toBe(connected ? 'success' : 'failed')
    expect(snapshot.ip_address).toBe(connected ? '198.51.100.2' : undefined)
    expect(snapshot.region).toBe(connected ? 'CA' : undefined)
    expect(snapshot.city).toBe(connected ? 'Example' : undefined)
    expect(wrapper.text()).not.toContain('192.0.2.1')
  })
})
