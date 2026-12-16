import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { getDashboardOverview, type CodexOAuthHealth } from '@/api/admin/ops'
import zh from '@/i18n/locales/zh/admin/ops'
import en from '@/i18n/locales/en/admin/ops'
import OpsCodexOAuthHealth from '../OpsCodexOAuthHealth.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { get }, buildGatewayUrl: vi.fn() }))

const empty: CodexOAuthHealth = {
  minutes: 15, requests: 0, streams: 0, interrupted: 0, retried: 0,
  transform_failures: 0, ttft_samples: 0, ttft_avg_ms: null
}

function render(health: CodexOAuthHealth, locale = 'zh') {
  const i18n = createI18n({ legacy: false, locale, messages: { zh: { admin: zh }, en: { admin: en } } })
  return mount(OpsCodexOAuthHealth, { props: { health }, global: { plugins: [i18n] } })
}

describe('Codex OAuth health', () => {
  it('renders overview data using stream and request denominators separately', async () => {
    get.mockResolvedValueOnce({ data: { codex_oauth: {
      ...empty, requests: 10, streams: 4, interrupted: 1, retried: 2,
      transform_failures: 1, ttft_samples: 3, ttft_avg_ms: 41.7,
      compatibility: { version: '0.177.4', status: 'review', reason: 'templates', checked_at: '2026-12-15T00:00:00Z' }
    } } })
    const params = { platform: 'openai' }
    const result = await getDashboardOverview(params)
    expect(get).toHaveBeenCalledWith('/admin/ops/dashboard/overview', { params, signal: undefined })
    const wrapper = render(result.codex_oauth!)
    const values = wrapper.findAll('dd').map(el => el.find('span').text())
    expect(values).toEqual(['42 ms', '25.00%', '20.00%', '10.00%'])
    expect(wrapper.text()).toContain('最近 15 分钟')
    expect(wrapper.text()).toContain('Codex 0.177.4 · 兼容性待复核')
    expect(wrapper.text()).toContain('模型模板')
  })

  it('does not imply a successful check or perfect metrics with no samples', () => {
    const wrapper = render(empty, 'en')
    expect(wrapper.text()).toContain('No version check yet')
    expect(wrapper.findAll('dd').every(el => el.find('span').text() === '—')).toBe(true)
  })

  it('handles older servers and failed checks', async () => {
    get.mockResolvedValueOnce({ data: {} })
    expect((await getDashboardOverview({})).codex_oauth).toBeUndefined()
    const wrapper = render({ ...empty, compatibility: {
      status: 'unavailable', version: '0.177.4', reason: 'response', checked_at: '2026-12-15T00:00:00Z'
    } }, 'en')
    expect(wrapper.text()).toContain('Check unavailable')
    expect(wrapper.text()).toContain('Response events')
  })
})
