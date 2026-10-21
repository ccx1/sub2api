import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import CodexTicketCoveragePanel from '../CodexTicketCoveragePanel.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/codexTicketCoverage', () => ({ getTicketCoverage: get }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, params?: object) => key + (params ? JSON.stringify(params) : '') }) }))
afterEach(() => get.mockReset())

describe('ticket coverage panel', () => {
  it('shows elapsed hours and an arithmetic average snapshot, refreshes only on demand', async () => {
    get.mockResolvedValue({ account_count: 2, average_percent: 62.5, accounts: { 8: { ready_seconds: 90000, missing_seconds: 3600, percent: 75 } } })
    const wrapper = mount(CodexTicketCoveragePanel)
    await flushPromises()
    expect(wrapper.text()).toContain('62.5%')
    expect(wrapper.text()).toContain('25h 0m 0s')
    expect(wrapper.text()).toContain('#8')
    expect(get).toHaveBeenCalledTimes(1)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('supports errors and retry without reusing a failed response', async () => {
    get.mockRejectedValueOnce(new Error('failed')).mockResolvedValue({ account_count: 0, average_percent: null, accounts: {} })
    const wrapper = mount(CodexTicketCoveragePanel)
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('codexTicketCoverage.empty')
    wrapper.unmount()
  })

  it('cancels on unmount and ignores late results', async () => {
    let resolve!: (value: unknown) => void
    get.mockReturnValue(new Promise(done => { resolve = done }))
    const wrapper = mount(CodexTicketCoveragePanel)
    const signal = get.mock.calls[0][0] as AbortSignal
    wrapper.unmount()
    expect(signal.aborted).toBe(true)
    resolve({ accounts: {}, average_percent: 0, account_count: 0 })
    await flushPromises()
  })
})
