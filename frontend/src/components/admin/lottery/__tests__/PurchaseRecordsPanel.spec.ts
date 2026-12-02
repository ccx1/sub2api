import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { AxiosError, type AxiosAdapter, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import PurchaseRecordsPanel from '../PurchaseRecordsPanel.vue'
import type { Page, PurchaseRecord } from '@/features/lottery/types'

vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/i18n', () => ({ getLocale: () => 'en-US', i18n: { global: { t: (key: string) => key } } }))

const originalAdapter = apiClient.defaults.adapter
const record: PurchaseRecord = { id: 42, user_id: 7, user_email: 'complete.alice@example.test', option_id: 'five', count: 5,
  cost: 0.00000001, balance_after: 9.99999999, config_version: 4, created_at: '2026-11-27T00:00:00Z' }
const page = (items: PurchaseRecord[] = [record], total = items.length): Page<PurchaseRecord> => ({ items, total, page: 1, page_size: 20, pages: Math.ceil(total / 20) })
let requests: InternalAxiosRequestConfig[]

function server(handler: (config: InternalAxiosRequestConfig) => Page<PurchaseRecord> | Promise<Page<PurchaseRecord>>) {
  const adapter: AxiosAdapter = async config => {
    if (config.url !== '/admin/lottery/purchases') throw new Error('Unexpected destination')
    requests.push(config)
    const data = await handler(config)
    return { data: { code: 0, data }, status: 200, statusText: 'OK', headers: {}, config }
  }
  apiClient.defaults.adapter = adapter
}
function deferred() {
  let resolve!: (value: Page<PurchaseRecord>) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<Page<PurchaseRecord>>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
function render() { return mount(PurchaseRecordsPanel, { global: { stubs: { Icon: true } } }) }

enableAutoUnmount(afterEach)
beforeEach(() => { requests = []; localStorage.clear(); localStorage.setItem('auth_token', 'isolated-test-token'); server(() => page()) })
afterEach(() => { apiClient.defaults.adapter = originalAdapter; localStorage.clear() })

describe('administrator balance exchange records through the real API client', () => {
  it('shows complete identity, purchased chances and exact USD debit and remaining balance', async () => {
    const wrapper = render(); await flushPromises()
    expect(wrapper.text()).toContain('#7')
    expect(wrapper.text()).toContain('complete.alice@example.test')
    expect(wrapper.text()).toContain('-$0.00000001')
    expect(wrapper.text()).toContain('$9.99999999')
    expect(wrapper.findComponent(DataTable).props('data')).toEqual([record])
    expect(wrapper.findComponent(DataTable).props('columns').map((column: { key: string }) => column.key)).toContain('count')
    expect(requests[0].params).toEqual({ page: 1, page_size: 20, timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
    expect(requests[0].headers.get('Authorization')).toBe('Bearer isolated-test-token')
  })

  it('filters by user ID and email, retains filters across pages and resets page on size changes', async () => {
    server(() => page([record], 81))
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="purchase-user-filter"]').setValue(' 7 ')
    await wrapper.get('[data-testid="purchase-email-filter"]').setValue(' Alice@ ')
    await wrapper.get('[data-testid="purchase-filters"]').trigger('submit'); await flushPromises()
    expect(requests.at(-1)?.params).toEqual({ page: 1, page_size: 20, user_id: 7, search: 'Alice@', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
    await wrapper.get('button[aria-label="pagination.next"]').trigger('click'); await flushPromises()
    expect(requests.at(-1)?.params).toMatchObject({ page: 2, page_size: 20, user_id: 7, search: 'Alice@' })
    wrapper.findComponent(Select).vm.$emit('update:modelValue', 50); await flushPromises()
    expect(requests.at(-1)?.params).toMatchObject({ page: 1, page_size: 50, user_id: 7, search: 'Alice@' })
    await wrapper.get('[data-testid="purchase-refresh"]').trigger('click'); await flushPromises()
    expect(requests.at(-1)?.params).toMatchObject({ page: 1, page_size: 50, user_id: 7, search: 'Alice@' })
    await wrapper.get('[data-testid="purchase-user-filter"]').setValue('')
    await wrapper.get('[data-testid="purchase-email-filter"]').setValue('')
    await wrapper.get('[data-testid="purchase-filters"]').trigger('submit'); await flushPromises()
    expect(requests.at(-1)?.params).toEqual({ page: 1, page_size: 50, user_id: undefined, search: undefined, timezone: Intl.DateTimeFormat().resolvedOptions().timeZone })
  })

  it.each(['0', '-1', '1.5', '1e3', 'invalid', '9007199254740992'])('rejects invalid or unsafe user ID %s without requesting data', async value => {
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="purchase-user-filter"]').setValue(value)
    await wrapper.get('[data-testid="purchase-filters"]').trigger('submit'); await flushPromises()
    expect(requests).toHaveLength(1)
    expect(wrapper.get('[data-testid="purchase-error"]').text()).toContain('lottery.admin.purchaseUserInvalid')
    expect(wrapper.findComponent(DataTable).props('data')).toEqual([])
    expect(wrapper.findComponent(Pagination).exists()).toBe(false)
  })

  it('accepts the highest safe user ID', async () => {
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="purchase-user-filter"]').setValue('9007199254740991')
    await wrapper.get('[data-testid="purchase-filters"]').trigger('submit'); await flushPromises()
    expect(requests.at(-1)?.params.user_id).toBe(Number.MAX_SAFE_INTEGER)
  })

  it('clears prior results on server failure and recovers on refresh', async () => {
    const wrapper = render(); await flushPromises()
    server(config => { throw new AxiosError('Unavailable', 'ERR_BAD_RESPONSE', config, undefined,
      { data: { code: 503, message: 'Purchase history unavailable' }, status: 503, statusText: 'Unavailable', headers: {}, config }) })
    await wrapper.get('[data-testid="purchase-refresh"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid="purchase-error"]').text()).toContain('Purchase history unavailable')
    expect(wrapper.text()).not.toContain(record.user_email)
    expect(wrapper.findComponent(DataTable).props('data')).toEqual([])
    expect(wrapper.findComponent(Pagination).exists()).toBe(false)
    server(() => page())
    await wrapper.get('[data-testid="purchase-refresh"]').trigger('click'); await flushPromises()
    expect(wrapper.find('[data-testid="purchase-error"]').exists()).toBe(false)
    expect(wrapper.text()).toContain(record.user_email)
  })

  it('shows loading and empty states without preserving old rows or pagination', async () => {
    const pending = deferred(); server(() => pending.promise)
    const wrapper = render(); await flushPromises()
    expect(wrapper.findComponent(DataTable).props('loading')).toBe(true)
    expect(wrapper.get('[role="status"]').text()).toBe('lottery.common.loading')
    expect(wrapper.get<HTMLButtonElement>('[data-testid="purchase-refresh"]').element.disabled).toBe(true)
    pending.resolve(page([])); await flushPromises()
    expect(wrapper.findComponent(DataTable).props('loading')).toBe(false)
    expect(wrapper.get('[data-testid="purchase-empty"]').text()).toBe('lottery.admin.noPurchases')
    expect(wrapper.findComponent(Pagination).exists()).toBe(false)
  })

  it.each(['success', 'failure'])('ignores an obsolete %s after a newer email search', async outcome => {
    const pending = deferred(); server(() => pending.promise)
    const wrapper = render(); await flushPromises()
    server(() => page([{ ...record, id: 99, user_email: 'new@example.test' }]))
    await wrapper.get('[data-testid="purchase-email-filter"]').setValue('new@')
    await wrapper.get('[data-testid="purchase-filters"]').trigger('submit'); await flushPromises()
    if (outcome === 'success') pending.resolve(page())
    else pending.reject(new Error('Obsolete failure'))
    await flushPromises()
    expect(wrapper.text()).toContain('new@example.test')
    expect(wrapper.text()).not.toContain(record.user_email)
    expect(wrapper.find('[data-testid="purchase-error"]').exists()).toBe(false)
    expect(wrapper.findComponent(DataTable).props('loading')).toBe(false)
  })
})
