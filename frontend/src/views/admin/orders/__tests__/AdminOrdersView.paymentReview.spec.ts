import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import AdminOrdersView from '../AdminOrdersView.vue'
const { getOrders, retryRecharge, showError } = vi.hoisted(() => ({ getOrders: vi.fn(), retryRecharge: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getOrders, retryRecharge } }))
vi.mock('@/api/admin', () => ({ adminAPI: {} }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError }) }))
vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => { vi.resetAllMocks(); retryRecharge.mockResolvedValue({}) })
afterEach(() => vi.restoreAllMocks())
async function render(review: boolean) {
  getOrders.mockResolvedValue({ data: { items: [{ id: 42, status: 'FAILED', payment_review_required: review }], total: 1 } })
  const wrapper = mount(AdminOrdersView, { global: { stubs: {
    AppLayout: { template: '<div><slot /></div>' },
    OrderTable: { props: ['orders', 'loading', 'showUser'], template: '<div><div v-for="row in orders" :key="row.id"><slot name="actions" :row="row" /></div></div>' },
    RouterLink: true, Pagination: true, BaseDialog: true, Select: true, Icon: true, AdminRefundDialog: true
  } } }); await flushPromises(); return wrapper
}
describe('manual review recharge retry', () => {
  it('cancels a flagged retry without sending a write', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false), wrapper = await render(true)
    await wrapper.findAll('button').find(b => b.text() === 'payment.admin.retry')!.trigger('click')
    expect(confirm).toHaveBeenCalledWith('payment.admin.paymentReviewConfirm'); expect(retryRecharge).not.toHaveBeenCalled()
  })
  it.each([false, true])('keeps ordinary and reviewed retry semantics: %s', async review => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true), wrapper = await render(review)
    await wrapper.findAll('button').find(b => b.text() === 'payment.admin.retry')!.trigger('click'); await flushPromises()
    expect(retryRecharge).toHaveBeenCalledWith(42, review)
    expect(confirm).toHaveBeenCalledTimes(review ? 1 : 0)
  })
})
