import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import LotteryTicker from '../LotteryTicker.vue'
vi.mock('vue-i18n', async importOriginal => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const items = [1, 2].map(id => ({ id, masked_account: `u${id}***@***.com`, prize_name: `Reward ${id}`, drawn_at: '2026-11-27T00:00:00Z' }))

describe('continuous masked winner marquee', () => {
  it('runs one frame queue and preserves its offset when a dialog pauses it', async () => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' })
    window.matchMedia = vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })
    const queue = new Map<number, FrameRequestCallback>(); let serial = 0
    vi.spyOn(window, 'requestAnimationFrame').mockImplementation(callback => { queue.set(++serial, callback); return serial })
    vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(id => { queue.delete(id) })
    const wrapper = mount(LotteryTicker, { props: { items, suspended: false }, global: { stubs: { Icon: true } } })
    await nextTick()
    const step = (time: number) => { const [id, callback] = [...queue][0]; queue.delete(id); callback(time) }
    expect(queue.size).toBe(1); step(16); step(1016); await nextTick()
    const position = wrapper.get('ol').attributes('style'); expect(position).toContain('-3.84px')
    await wrapper.setProps({ suspended: true }); expect(queue.size).toBe(0)
    expect(wrapper.get('ol').attributes('style')).toBe(position)
    await wrapper.setProps({ suspended: false }); expect(queue.size).toBe(1)
    wrapper.unmount(); expect(queue.size).toBe(0); vi.restoreAllMocks()
  })
  it('uses only supplied masked accounts and hides repeated copies from assistive reading', async () => {
    window.matchMedia = vi.fn().mockReturnValue({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() })
    const wrapper = mount(LotteryTicker, { props: { items, suspended: false }, global: { stubs: { Icon: true } } }); await nextTick()
    expect(wrapper.findAll('li:not([aria-hidden="true"])')).toHaveLength(2)
    expect(wrapper.text()).toContain('u1***@***.com'); expect(wrapper.findAll('li[aria-hidden="true"]').length).toBeGreaterThan(0)
    await wrapper.findAll('button')[1].trigger('click'); expect(wrapper.find('li').text()).toContain('Reward 2')
  })
})
