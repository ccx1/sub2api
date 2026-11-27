import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AccountRuntimeMetricsPanel from '../AccountRuntimeMetricsPanel.vue'

const { read } = vi.hoisted(() => ({ read: vi.fn() }))
vi.mock('@/api/admin/accountRuntime', () => ({ getAccountRuntimeObservations: read }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => read.mockReset())

const sample = (id: number, overrides = {}) => ({
  account_id: id, status: 'ready', source: 'process_local_scheduler_ewma', samples: 2,
  ttft_samples: 1, observed_at: '2026-11-17T00:00:00Z', ttft_observed_at: '2026-11-17T00:00:00Z',
  error_rate_ewma: 0, first_token_ms: 120, ...overrides,
})

async function expand(wrapper: ReturnType<typeof mount>) {
  const details = wrapper.get<HTMLDetailsElement>('details')
  details.element.open = true
  await details.trigger('toggle')
}

describe('AccountRuntimeMetricsPanel', () => {
  it('keeps unknown metrics distinct from measured zero', async () => {
    read.mockResolvedValue({ 7: sample(7, { status: 'unknown', samples: 0, first_token_ms: null, error_rate_ewma: null }) })
    const wrapper = mount(AccountRuntimeMetricsPanel, { props: { active: true, accountId: 7 } })
    await expand(wrapper)
    await flushPromises()
    expect(read).toHaveBeenCalledWith([7], expect.any(AbortSignal))
    expect(wrapper.text()).toContain('accountRuntime.unknown')
    expect(wrapper.text()).not.toContain('0.0 ms')
    expect(wrapper.text()).not.toContain('0.0 %')
  })

  it('displays real zero error evidence and the measured latency', async () => {
    read.mockResolvedValue({ 7: sample(7) })
    const wrapper = mount(AccountRuntimeMetricsPanel, { props: { active: true, accountId: 7 } })
    await expand(wrapper)
    await flushPromises()
    expect(wrapper.text()).toContain('120.0 ms')
    expect(wrapper.text()).toContain('0.0 %')
  })

  it('ignores a late response for another account and does not read while hidden', async () => {
    let finish!: (value: unknown) => void
    read.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    read.mockResolvedValueOnce({ 8: sample(8, { first_token_ms: 240 }) })
    const wrapper = mount(AccountRuntimeMetricsPanel, { props: { active: false, accountId: 7 } })
    expect(read).not.toHaveBeenCalled()
    await expand(wrapper)
    expect(read).not.toHaveBeenCalled()
    await wrapper.setProps({ active: true })
    await wrapper.setProps({ accountId: 8 })
    await flushPromises()
    finish({ 7: sample(7) })
    await flushPromises()
    expect(wrapper.text()).toContain('240.0 ms')
    expect(wrapper.text()).not.toContain('120.0 ms')
  })

  it('reports a failed or missing response without inventing metrics', async () => {
    read.mockRejectedValueOnce(new Error('offline'))
    read.mockResolvedValueOnce({})
    const wrapper = mount(AccountRuntimeMetricsPanel, { props: { active: true, accountId: 7 } })
    await expand(wrapper)
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('accountRuntime.unavailable')
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('accountRuntime.unavailable')
    expect(wrapper.text()).not.toContain('0.0 %')
  })
})
