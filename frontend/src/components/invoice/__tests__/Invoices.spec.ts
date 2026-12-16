import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { InternalAxiosRequestConfig } from 'axios'
import { apiClient } from '@/api/client'
import { safeInvoiceURL, type InvoiceConfig } from '@/api/invoice'
import invoice from '@/i18n/locales/zh/invoice'
import UserPage from '@/views/user/InvoicesView.vue'
import AdminPage from '@/views/admin/orders/InvoicesView.vue'

const app = vi.hoisted(() => ({
  cachedPublicSettings: { invoice_enabled: false }, showSuccess: vi.fn(), showError: vi.fn(),
  fetchPublicSettings: vi.fn(), toasts: [],
}))
const auth = vi.hoisted(() => ({ user: { balance: 20, email: 'me@example.org' }, refreshUser: vi.fn().mockResolvedValue({}) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))

const order = {
  order_id: 31, out_trade_no: 'A31', previous_id: 0, fee: '3.125', threshold: 1000, percent: 3.125,
  pay_amount: '1000', base_amount: '100', completed_at: '2026-12-15T02:00:00Z', order_type: 'balance',
}
const buyer = { kind: 'company', title: '示例公司', email: 'me@example.org', tax_id: 'ABC123456' }
const pending = { ...buyer, ...order, id: 9, user_id: 3, status: 'pending', eligible: true, created_at: order.completed_at }
const admin = '/admin/payment/invoices'
const user = '/payment/invoices'
const original = apiClient.defaults.adapter
let config: InvoiceConfig
let history: Record<string, unknown>[]
let failure: string
let calls: InternalAxiosRequestConfig[]

async function adapter(req: InternalAxiosRequestConfig) {
  calls.push(req)
  const response = (data: unknown, status = 200) => ({ config: req, data: { code: 0, data }, status, statusText: 'OK', headers: {} })
  const body = req.data && JSON.parse(req.data)
  if (failure && req.method !== 'get') throw { config: req, response: { status: 409, data: { reason: failure }, headers: {} } }
  if (req.method === 'get' && [admin + '/settings', user + '/settings'].includes(req.url!)) return response(config)
  if (req.method === 'put' && req.url === admin + '/settings') return response(config = body)
  if (req.method === 'get' && req.url === user + '/orders') {
    return response({ items: [{ ...order, previous_id: history.length ? 9 : 0 }], total: 1 })
  }
  if (req.method === 'post' && req.url === user) {
    history.unshift({ ...pending, ...body })
    return response({ id: 9 }, 201)
  }
  if (req.method === 'post' && req.url === admin + '/9/decision') {
    history = [{ ...pending, ...body }]
    return response({ id: 9 })
  }
  if (req.method === 'get' && [admin, user].includes(req.url!)) return response({ items: history, total: history.length })
  throw new Error('Unexpected request ' + req.url)
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.clearAllMocks()
  app.cachedPublicSettings.invoice_enabled = false
  failure = ''
  config = { enabled: true, threshold: 1000, fixed_fee: 2, percent: 3.125, instructions: '说明\n<b>请核对</b>' }
  calls = []
  history = []
  apiClient.defaults.adapter = adapter
})
afterEach(() => { apiClient.defaults.adapter = original })

async function render(page: typeof UserPage | typeof AdminPage) {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { invoice } }, missingWarn: false, fallbackWarn: false })
  const wrapper = mount(page, { global: { plugins: [i18n], stubs: {
    Icon: true, Pagination: true, BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
  } } })
  await flushPromises()
  return wrapper
}

async function click(wrapper: VueWrapper, label: string) {
  await wrapper.findAll('button').find(b => b.text() === label)!.trigger('click')
  await flushPromises()
}

describe('invoice pages with the real Axios client', () => {
  it('renders plain text, previews and submits one fee, then opens history', async () => {
    const w = await render(UserPage)
    expect(w.text()).toContain(config.instructions)
    expect(w.find('b').exists()).toBe(false)
    await click(w, invoice.apply)
    expect(w.text()).toContain('$3.125')
    await w.get('[value="company"]').setValue(true)
    await w.get('[name="title"]').setValue('示例公司')
    await w.get('[name="tax_id"]').setValue('abc123456')
    const form = w.get('#invoice-apply')
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    await flushPromises()
    const posts = calls.filter(c => c.method === 'post')
    expect(posts).toHaveLength(1)
    expect(posts[0].url).toBe(user)
    expect(JSON.parse(posts[0].data)).toEqual({ ...buyer, order_id: 31, previous_id: 0, expected_fee: '3.125' })
    expect(auth.refreshUser).toHaveBeenCalledOnce()
    expect(w.text()).toContain(invoice.status.pending)
  })

  it('prefills the rejected buyer, refreshes the quote, and blocks a stale charge', async () => {
    history = [{ ...pending, status: 'rejected', reason: '税号错误', fee: '1' }]
    const w = await render(UserPage)
    await click(w, invoice.history)
    await click(w, invoice.detail)
    expect(w.text()).toContain('税号错误')
    await click(w, invoice.reapply)
    expect(calls.at(-1)?.params.order_id).toBe(31)
    expect((w.get('[name="tax_id"]').element as HTMLInputElement).value).toBe(buyer.tax_id)
    failure = 'INVOICE_CHANGED'
    await w.get('#invoice-apply').trigger('submit')
    await flushPromises()
    const posted = calls.find(c => c.method === 'post')!
    expect(JSON.parse(posted.data)).toMatchObject({ previous_id: 9, expected_fee: '3.125' })
    expect(w.text()).toContain(invoice.errors.INVOICE_CHANGED)
    expect(w.get('[form="invoice-apply"]').attributes('disabled')).toBeDefined()
    expect(auth.refreshUser).not.toHaveBeenCalled()
  })

  it('only changes the global flag after successful save and preserves instructions', async () => {
    config.enabled = false
    const w = await render(AdminPage)
    await w.get('[role="switch"]').trigger('click')
    await w.get('[name="threshold"]').setValue('600')
    await w.get('textarea').setValue('新的说明\n开票时间')
    failure = 'INVOICE_SETTINGS_INVALID'
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(app.cachedPublicSettings.invoice_enabled).toBe(false)
    expect(w.get('[role="switch"]').attributes('aria-checked')).toBe('false')
    failure = ''
    await w.get('[role="switch"]').trigger('click')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(config).toMatchObject({ enabled: true, threshold: 600, instructions: '新的说明\n开票时间' })
    expect(app.cachedPublicSettings.invoice_enabled).toBe(true)
    expect(app.fetchPublicSettings).toHaveBeenCalledWith(true)
  })

  it.each(['issued', 'rejected'])('processes a pending record as %s', async status => {
    history = [pending]
    const w = await render(AdminPage)
    await click(w, invoice.review)
    const link = 'https://invoice.example.org/a.pdf'
    await w.get('[name="invoice_no"]').setValue('INV0001')
    await w.get('[name="download_url"]').setValue('javascript:alert(1)')
    expect(w.get('[form="invoice-review"]').attributes('disabled')).toBeDefined()
    if (status === 'issued') await w.get('[name="download_url"]').setValue(link)
    else {
      await w.get('[name="decision"][value="rejected"]').setValue(true)
      await w.get('textarea[name="reason"]').setValue('请核对')
    }
    await w.get('#invoice-review').trigger('submit')
    await flushPromises()
    const body = JSON.parse(calls.find(c => c.method === 'post')!.data)
    expect(body).toEqual(status === 'issued' ? { status, invoice_no: 'INV0001', download_url: link } : { status, reason: '请核对' })
    expect(w.find('a').exists()).toBe(status === 'issued')
    expect(w.text()).toContain(status === 'issued' ? invoice.status.issued : invoice.status.rejected)
  })

  it('only exposes HTTPS downloads without embedded credentials', () => {
    for (const url of ['http://example.org', 'javascript:alert(1)', 'https://user@example.org', '//example.org', '']) {
      expect(safeInvoiceURL(url)).toBe(false)
    }
    expect(safeInvoiceURL('https://example.org/file?x=1')).toBe(true)
  })
})
