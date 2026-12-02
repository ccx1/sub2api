import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import type { PaymentOrder } from '@/types/payment'
import AdminOrderDetail from '../AdminOrderDetail.vue'
import AdminOrderTable from '../AdminOrderTable.vue'
import AdminRefundDialog from '../AdminRefundDialog.vue'
import OrderTable from '@/components/payment/OrderTable.vue'
import { setCreditDisplayAudience, setCreditDisplaySettings } from '@/utils/creditDisplay'

afterEach(() => { setCreditDisplaySettings(); setCreditDisplayAudience('user') })

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key,
    }),
  }
})

const BaseDialogStub = {
  props: ['show'],
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
}

const DataTableStub = {
  props: ['data'],
  template: `
    <div>
      <div v-for="row in data" :key="row.id">
        <slot name="cell-pay_amount" :value="row.pay_amount" :row="row" />
      </div>
    </div>
  `,
}

function orderFactory(overrides: Partial<PaymentOrder> = {}): PaymentOrder {
  return {
    id: 1,
    user_id: 10,
    amount: 100,
    pay_amount: 108,
    currency: 'USD',
    fee_rate: 8,
    payment_type: 'stripe',
    out_trade_no: 'sub2_202606250001',
    status: 'COMPLETED',
    order_type: 'subscription',
    created_at: '2026-06-25T10:00:00Z',
    expires_at: '2026-06-25T10:30:00Z',
    refund_amount: 25,
    ...overrides,
  }
}

describe('admin order currency display', () => {
  it.each([
    { mode: 'diamond', scope: 'users', symbol: '💎', position: 'prefix', prefix: '$', suffix: '' },
    { mode: 'diamond', scope: 'all', symbol: '💎', position: 'prefix', prefix: '💎', suffix: '' },
    { mode: 'custom', scope: 'all', symbol: '★', position: 'prefix', prefix: '★', suffix: '' },
    { mode: 'custom', scope: 'all', symbol: '★', position: 'suffix', prefix: '', suffix: '★' },
  ] as const)('uses the correct refund input adornment for $mode/$scope/$position', async (settings) => {
    setCreditDisplayAudience('admin')
    setCreditDisplaySettings({ ...settings, name: 'Stars' })
    const wrapper = mount(AdminRefundDialog, {
      props: { show: true, order: orderFactory({ order_type: 'balance' }), userBalance: 200 },
      global: { stubs: { BaseDialog: BaseDialogStub } },
    })
    const prefix = wrapper.find('[data-testid="refund-input-prefix"]')
    const suffix = wrapper.find('[data-testid="refund-input-suffix"]')
    expect(prefix.exists()).toBe(!!settings.prefix)
    expect(suffix.exists()).toBe(!!settings.suffix)
    if (prefix.exists()) expect(prefix.text()).toBe(settings.prefix)
    if (suffix.exists()) expect(suffix.text()).toBe(settings.suffix)
    expect(wrapper.get('input[type="number"]').classes().includes('pl-7')).toBe(settings.prefix === '$')
    expect(wrapper.text()).toContain('$108.00')
    await wrapper.get('input[type="number"]').setValue('12.34')
    await wrapper.get('textarea').setValue('Scoped refund fixture')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('confirm')).toEqual([[{ amount: 12.34, reason: 'Scoped refund fixture', deduct_balance: true, force: false }]])
    wrapper.unmount()
  })

  it.each(['diamond', 'custom'] as const)('separates %s wallet credits from a real USD payment', (mode) => {
    setCreditDisplaySettings(mode === 'diamond'
      ? { mode }
      : { mode, name: '能量', symbol: '⚡', position: 'suffix' })
    const wrapper = mount(AdminOrderDetail, {
      props: { show: true, order: orderFactory({ order_type: 'balance', bonus_amount: 10 }) },
      global: { stubs: { BaseDialog: BaseDialogStub } },
    })
    const text = wrapper.text()
    expect(text).toContain('$108.00')
    expect(text).toContain(mode === 'diamond' ? '💎100.00' : '100.00 ⚡')
    expect(text).toContain(mode === 'diamond' ? '+💎10.00' : '+10.00 ⚡')
    expect(text).toContain(mode === 'diamond' ? '💎25.00' : '25.00 ⚡')
    expect(text).not.toContain('💎108.00')
    wrapper.unmount()
  })

  it('shows suffix refund credits while emitting the unchanged numeric amount', async () => {
    setCreditDisplaySettings({ mode: 'custom', name: '能量', symbol: '⚡', position: 'suffix' })
    const wrapper = mount(AdminRefundDialog, {
      props: { show: true, order: orderFactory({ order_type: 'balance', status: 'PARTIALLY_REFUNDED', refund_amount: 20 }), userBalance: 200 },
      global: { stubs: { BaseDialog: BaseDialogStub } },
    })
    expect(wrapper.text()).toContain('$108.00')
    expect(wrapper.text()).toContain('200.00 ⚡')
    expect(wrapper.text()).toContain('80.00 ⚡')
    expect(wrapper.text()).toContain('能量')
    await wrapper.get('input[type="number"]').setValue('12.34')
    await wrapper.get('textarea').setValue('Refund fixture')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('confirm')).toEqual([[{ amount: 12.34, reason: 'Refund fixture', deduct_balance: true, force: false }]])
    wrapper.unmount()
  })

  it.each(['diamond', 'custom'] as const)('keeps subscription quotes in USD alongside %s balance orders', (mode) => {
    setCreditDisplaySettings(mode === 'diamond'
      ? { mode }
      : { mode, name: '能量', symbol: '⚡', position: 'suffix' })
    const subscription = orderFactory({ currency: 'CNY' })
    const detail = mount(AdminOrderDetail, {
      props: { show: true, order: subscription },
      global: { stubs: { BaseDialog: BaseDialogStub } },
    })
    expect(detail.text()).toContain('¥108.00')
    expect(detail.text()).toContain('$100.00')
    expect(detail.text()).toContain('$25.00')
    expect(detail.text()).not.toContain(mode === 'diamond' ? '💎100.00' : '100.00 ⚡')
    const table = mount(AdminOrderTable, {
      props: {
        orders: [subscription, orderFactory({ id: 2, order_type: 'balance', amount: 150, pay_amount: 162 })],
        loading: false, page: 1, pageSize: 20, total: 2,
      },
      global: { stubs: { DataTable: DataTableStub, Icon: true, Pagination: true, Select: true } },
    })
    expect(table.text()).toContain('¥108.00')
    expect(table.text()).toContain('$162.00')
    expect(table.text()).toContain('$100.00')
    expect(table.text()).toContain(mode === 'diamond' ? '💎150.00' : '150.00 ⚡')
    detail.unmount()
    table.unmount()
  })

  it.each(['diamond', 'custom'] as const)('keeps subscription refunds in USD and the user balance in %s', async (mode) => {
    setCreditDisplaySettings(mode === 'diamond'
      ? { mode }
      : { mode, name: '能量', symbol: '⚡', position: 'suffix' })
    const wrapper = mount(AdminRefundDialog, {
      props: { show: true, order: orderFactory({ currency: 'CNY', status: 'PARTIALLY_REFUNDED', refund_amount: 20 }), userBalance: 200 },
      global: { stubs: { BaseDialog: BaseDialogStub } },
    })
    const text = wrapper.text()
    expect(text).toContain('¥108.00')
    expect(text).toContain('$100.00')
    expect(text).toContain('$20.00')
    expect(text).toContain('$80.00')
    expect(text).toContain('payment.admin.refundAmount (USD)')
    expect(wrapper.get('[data-testid="refund-input-prefix"]').text()).toBe('$')
    expect(wrapper.find('[data-testid="refund-input-suffix"]').exists()).toBe(false)
    expect(text).toContain(mode === 'diamond' ? '💎200.00' : '200.00 ⚡')
    expect(text).not.toContain(mode === 'diamond' ? '💎80.00' : '80.00 ⚡')
    await wrapper.get('input[type="number"]').setValue('12.34')
    await wrapper.get('textarea').setValue('Subscription refund fixture')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('confirm')).toEqual([[{ amount: 12.34, reason: 'Subscription refund fixture', deduct_balance: true, force: false }]])
    wrapper.unmount()
  })

  it('uses order currency for paid/base/fee amounts and USD for credited/refund amounts', () => {
    const wrapper = mount(AdminOrderDetail, {
      props: {
        show: true,
        order: orderFactory({ currency: 'CNY' }),
      },
      global: {
        stubs: {
          BaseDialog: BaseDialogStub,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('¥100.00')
    expect(text).toContain('¥8.00')
    expect(text).toContain('¥108.00')
    expect(text).toContain('$100.00')
    expect(text).toContain('$25.00')
  })

  it('uses order currency for pay_amount and USD for refundable balance amounts', () => {
    const wrapper = mount(AdminRefundDialog, {
      props: {
        show: true,
        order: orderFactory({
          currency: 'USD',
          status: 'PARTIALLY_REFUNDED',
          refund_amount: 20,
        }),
        userBalance: 200,
      },
      global: {
        stubs: {
          BaseDialog: BaseDialogStub,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('$108.00')
    expect(text).toContain('$100.00')
    expect(text).toContain('$20.00')
    expect(text).toContain('$80.00')
    expect(text).toContain('$200.00')
  })

  it('renders payment currency consistently in the shared order table', () => {
    const wrapper = mount(OrderTable, {
      props: {
        orders: [
          orderFactory({ id: 1, currency: 'USD', amount: 100, pay_amount: 108 }),
          orderFactory({ id: 2, currency: 'CNY', amount: 100, pay_amount: 108 }),
        ],
        loading: false,
        showUser: true,
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          OrderStatusBadge: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('$108.00')
    expect(text).toContain('¥108.00')
    expect(text).toContain('$100.00')
  })

  it('renders payment currency consistently in the admin order table', () => {
    const wrapper = mount(AdminOrderTable, {
      props: {
        orders: [
          orderFactory({ id: 1, currency: 'USD', amount: 100, pay_amount: 108 }),
          orderFactory({ id: 2, currency: 'CNY', amount: 100, pay_amount: 108 }),
        ],
        loading: false,
        page: 1,
        pageSize: 20,
        total: 2,
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          Icon: true,
          Pagination: true,
          Select: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('$108.00')
    expect(text).toContain('¥108.00')
    expect(text).toContain('$100.00')
  })
})
