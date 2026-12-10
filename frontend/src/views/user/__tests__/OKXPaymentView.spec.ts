import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
const getOrder = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRoute: () => ({ query: { order_id: '7' } }) }))
vi.mock('@/api/payment', () => ({ paymentAPI: { getOrder, verifyOrder: vi.fn() } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, args?: { time: string }) => args?.time ? `${key}:${args.time}` : key }) }))
import OKXPaymentView from '../OKXPaymentView.vue'
let page: VueWrapper | undefined
const order = { id: 7, payment_type: 'okx_pay', order_type: 'balance', status: 'PENDING', amount: 10, expires_at: '2026-12-10T04:05:00Z', okx_pay: { exact_amount: '10.01', receiver_id: '123456789012345678' } }
beforeEach(() => {
  vi.useFakeTimers(); vi.setSystemTime(new Date('2026-12-10T04:00:00Z')); vi.clearAllMocks()
  getOrder.mockResolvedValue({ data: { ...order } })
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: vi.fn().mockResolvedValue(undefined) } })
})
afterEach(() => { page?.unmount(); page = undefined; vi.useRealTimers() })
function render() { page = mount(OKXPaymentView, { global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } } }); return page }
describe('OKX UID payment', () => {
  it('keeps exact amounts, independent copy feedback and a countdown', async () => {
    const view = render(); await flushPromises()
    expect(view.get('[data-testid="okx-countdown"]').text()).toContain('5:00')
    await view.get('[data-testid="copy-okx-uid"]').trigger('click'); await flushPromises()
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith(order.okx_pay.receiver_id)
    expect(view.get('[data-testid="copy-okx-uid"]').text()).toBe('uidPayment.okx.copied')
    expect(view.get('[data-testid="copy-okx-amount"]').text()).toBe('uidPayment.okx.copyAmount')
    await view.get('[data-testid="copy-okx-amount"]').trigger('click'); await flushPromises()
    expect(navigator.clipboard.writeText).toHaveBeenLastCalledWith('10.01')
    expect(view.get('[data-testid="copy-okx-uid"]').text()).toBe('uidPayment.okx.copyUID')
    await vi.advanceTimersByTimeAsync(1000)
    expect(view.get('[data-testid="okx-countdown"]').text()).toContain('4:59')
  })
  it('does not label a subscription price as recharge credit', async () => {
    getOrder.mockResolvedValue({ data: { ...order, order_type: 'subscription' } })
    const view = render(); await flushPromises()
    expect(view.text()).not.toContain('uidPayment.okx.credited')
    expect(view.get('[data-testid="okx-exact-amount"]').text()).toContain('10.01')
  })
})
