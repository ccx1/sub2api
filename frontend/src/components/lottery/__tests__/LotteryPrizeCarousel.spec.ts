import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import LotteryPrizeCarousel from '../LotteryPrizeCarousel.vue'
import type { PublicPrize } from '@/features/lottery/types'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => params ? `${key} ${JSON.stringify(params)}` : key }) }))
enableAutoUnmount(afterEach)
const prize = (id: number, override: Partial<PublicPrize> = {}): PublicPrize => ({ id: `prize-${id}`, name: `Prize ${id}`, type: 'balance', amount: 1,
  group_id: null, group_name: '', days: 0, fragment_count: 0, description: '', stock: null, ...override })
const prizes = (count = 13) => Array.from({ length: count }, (_, index) => prize(index + 1))
function media(matches = false) {
  const listeners = new Set<() => void>()
  return { matches, addEventListener: vi.fn((_: string, listener: () => void) => listeners.add(listener)),
    removeEventListener: vi.fn((_: string, listener: () => void) => listeners.delete(listener)),
    change(value: boolean) { this.matches = value; listeners.forEach(listener => listener()) }, listeners }
}
let viewport: ReturnType<typeof media>, motion: ReturnType<typeof media>
const render = (props: Partial<{ prizes: PublicPrize[]; rows: 2 | 3; suspended: boolean }> = {}) => mount(LotteryPrizeCarousel, { props: { prizes: prizes(), rows: 2, ...props } })
const active = (wrapper: ReturnType<typeof render>) => wrapper.get('[data-prize-page]:not([aria-hidden="true"])')
beforeEach(() => {
  vi.useFakeTimers(); viewport = media(true); motion = media(false)
  Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' })
  window.matchMedia = vi.fn(query => (query.includes('min-width') ? viewport : motion) as unknown as MediaQueryList)
})
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks() })

describe('compact responsive prize carousel', () => {
  it.each([2, 3] as const)('keeps exactly %s rows and three desktop columns without fake copies', async rows => {
    const wrapper = render({ rows }); await nextTick()
    expect(wrapper.attributes('data-rows')).toBe(String(rows)); expect(wrapper.attributes('data-columns')).toBe('3')
    expect(active(wrapper).attributes('style')).toContain(`grid-template-rows: repeat(${rows}, minmax(0, 1fr))`)
    expect(active(wrapper).findAll('[data-prize-id]')).toHaveLength(rows * 3)
    expect(wrapper.findAll('[data-prize-id]')).toHaveLength(13)
  })
  it('shows two narrow-screen columns and resets pagination after media changes', async () => {
    const wrapper = render(); await nextTick()
    await wrapper.get('[data-test="prizes-next"]').trigger('click')
    viewport.change(false); await nextTick()
    expect(wrapper.attributes('data-columns')).toBe('2')
    expect(active(wrapper).findAll('[data-prize-id]')).toHaveLength(4)
    expect(active(wrapper).attributes('data-prize-page')).toBe('1')
    await wrapper.get('[data-test="prizes-next"]').trigger('click')
    expect(active(wrapper).find('[data-prize-id="prize-5"]').exists()).toBe(true)
  })
  it('provides a definite mobile viewport height for each row count including an empty pool', async () => {
    viewport.matches = false
    const wrapper = render({ rows: 2 }); await nextTick()
    expect(wrapper.attributes('style')).toContain('--carousel-mobile-height: 320px')
    expect(active(wrapper).findAll('[data-prize-id]')).toHaveLength(4)
    await wrapper.setProps({ rows: 3 })
    expect(wrapper.attributes('style')).toContain('--carousel-mobile-height: 436px')
    expect(active(wrapper).findAll('[data-prize-id]')).toHaveLength(6)
    await wrapper.setProps({ prizes: [] })
    expect(wrapper.attributes('style')).toContain('--carousel-mobile-height: 436px')
    expect(wrapper.find('[data-test="prize-pool-empty"]').exists()).toBe(true)
  })
  it('preserves configured order and makes the thirteenth prize reachable using next and arrow keys', async () => {
    const wrapper = render(); await nextTick()
    expect(active(wrapper).findAll('[data-prize-id]').map(item => item.attributes('data-prize-id'))).toEqual(['prize-1', 'prize-2', 'prize-3', 'prize-4', 'prize-5', 'prize-6'])
    await wrapper.get('[data-test="prizes-next"]').trigger('click')
    await wrapper.get('[role="region"]').trigger('keydown', { key: 'ArrowRight' })
    expect(active(wrapper).get('[data-prize-id="prize-13"]').text()).toContain('Prize 13')
    expect(active(wrapper).findAll('[data-prize-id]')).toHaveLength(1)
    expect(wrapper.get('[data-test="prize-page-status"]').text()).toContain('{"page":3,"pages":3}')
    await wrapper.get('[role="region"]').trigger('keydown', { key: 'ArrowLeft' })
    expect(active(wrapper).attributes('data-prize-page')).toBe('2')
    await wrapper.get('[data-test="prizes-previous"]').trigger('click')
    expect(active(wrapper).attributes('data-prize-page')).toBe('1')
  })
  it('emits the full-pool action and marks offscreen pages inert for assistive navigation', async () => {
    const wrapper = render(); await nextTick()
    await wrapper.get('[data-test="prize-pool-view-all"]').trigger('click')
    expect(wrapper.emitted('viewAll')).toHaveLength(1)
    expect(wrapper.findAll('[data-prize-page][aria-hidden="true"]')).toHaveLength(2)
    expect(wrapper.get('[data-prize-page="2"]').element.hasAttribute('inert')).toBe(true)
    expect(active(wrapper).element.hasAttribute('inert')).toBe(false)
    expect(wrapper.get('[role="region"]').attributes('tabindex')).toBe('0')
  })
  it('handles an empty or short pool and resets when rewards or row count change', async () => {
    const wrapper = render({ prizes: [] }); await nextTick()
    expect(wrapper.get('[data-test="prize-pool-empty"]').text()).toBe('lottery.user.prizePoolEmpty')
    expect(vi.getTimerCount()).toBe(0)
    await wrapper.setProps({ prizes: prizes(2) })
    expect(active(wrapper).findAll('[data-prize-id]')).toHaveLength(2)
    expect(wrapper.get('[data-test="prizes-next"]').attributes('disabled')).toBeDefined()
    await wrapper.setProps({ prizes: prizes() }); await wrapper.get('[data-test="prizes-next"]').trigger('click')
    await wrapper.setProps({ rows: 3 })
    expect(active(wrapper).attributes('data-prize-page')).toBe('1')
    await wrapper.get('[data-test="prizes-next"]').trigger('click')
    await wrapper.setProps({ prizes: prizes(1) })
    expect(active(wrapper).attributes('data-prize-page')).toBe('1'); expect(vi.getTimerCount()).toBe(0)
  })
  it('automatically changes pages every six seconds and preserves manual pause', async () => {
    const wrapper = render(); await nextTick(); expect(vi.getTimerCount()).toBe(1)
    await vi.advanceTimersByTimeAsync(6000)
    expect(active(wrapper).attributes('data-prize-page')).toBe('2')
    await wrapper.get('[data-test="prizes-pause"]').trigger('click')
    expect(vi.getTimerCount()).toBe(0)
    await vi.advanceTimersByTimeAsync(18000)
    expect(active(wrapper).attributes('data-prize-page')).toBe('2')
    expect(wrapper.get('[data-test="prizes-pause"]').attributes('aria-label')).toBe('lottery.user.resumePrizes')
    await wrapper.get('[data-test="prizes-pause"]').trigger('click'); expect(vi.getTimerCount()).toBe(1)
  })
  it('stops for hover, focus, hidden documents and open dialogs, then resumes only after all blockers clear', async () => {
    const wrapper = render(); await nextTick()
    await wrapper.trigger('mouseenter'); expect(vi.getTimerCount()).toBe(0)
    await wrapper.trigger('focusin'); await wrapper.trigger('mouseleave'); expect(vi.getTimerCount()).toBe(0)
    await wrapper.trigger('focusout', { relatedTarget: document.body }); expect(vi.getTimerCount()).toBe(1)
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' })
    document.dispatchEvent(new Event('visibilitychange')); await nextTick(); expect(vi.getTimerCount()).toBe(0)
    await wrapper.setProps({ suspended: true })
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' })
    document.dispatchEvent(new Event('visibilitychange')); await nextTick(); expect(vi.getTimerCount()).toBe(0)
    await wrapper.setProps({ suspended: false }); expect(vi.getTimerCount()).toBe(1)
  })
  it('honors reduced motion initially and after changes while keeping manual paging available', async () => {
    motion.matches = true; const wrapper = render(); await nextTick()
    expect(vi.getTimerCount()).toBe(0); expect(wrapper.get('.carousel-track').classes()).toContain('reduce-motion')
    await wrapper.get('[data-test="prizes-next"]').trigger('click')
    expect(active(wrapper).attributes('data-prize-page')).toBe('2')
    motion.change(false); await nextTick(); expect(vi.getTimerCount()).toBe(1)
    motion.change(true); await nextTick(); expect(vi.getTimerCount()).toBe(0)
  })
  it('cleans its timer and media and visibility listeners on unmount', async () => {
    const remove = vi.spyOn(document, 'removeEventListener'), wrapper = render(); await nextTick()
    expect(vi.getTimerCount()).toBe(1); wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0); expect(viewport.listeners.size).toBe(0); expect(motion.listeners.size).toBe(0)
    expect(remove).toHaveBeenCalledWith('visibilitychange', expect.any(Function))
  })
  it('renders only supplied display probabilities including zero, never reading actual odds', async () => {
    const item = prize(1, { display_probability: 0, stock: 0 })
    Object.defineProperty(item, 'probability', { get() { throw new Error('private draw probability read') } })
    const wrapper = render({ prizes: [item, prize(2, { display_probability: null }), prize(3)] }); await nextTick()
    expect(wrapper.findAll('[data-test="prize-display-probability"]')).toHaveLength(1)
    expect(wrapper.get('[data-test="prize-display-probability"]').text()).toContain('"value":0')
    expect(wrapper.get('[data-prize-id="prize-1"]').text()).toContain('lottery.user.exhausted')
  })
  it('keeps long names and descriptions within the fixed card text classes and exposes every reward type', async () => {
    const long = 'Long description '.repeat(100)
    const wrapper = render({ prizes: [prize(1, { type: 'custom', name: long, description: long }), prize(2, { type: 'subscription', group_name: 'Plan', days: 7 }),
      prize(3, { type: 'fragment', fragment_name: 'Gold', fragment_count: 5 }), prize(4, { type: 'none' })] }); await nextTick()
    expect(wrapper.get('.prize-name').attributes('title')).toBe(long)
    expect(wrapper.get('.prize-description').text()).toBe(long.trim())
    expect(wrapper.text()).toContain('lottery.user.subscriptionPrize')
    expect(wrapper.text()).toContain('lottery.user.typedFragmentPrize')
    expect(wrapper.text()).toContain('lottery.status.none')
  })
})
