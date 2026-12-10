import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import apiClient from '@/api/client'
import PrizeDialog from '../PrizeDialog.vue'
import { newPrize, normalizePrize, validatePrize } from '../form'
import type { CouponTemplate } from '@/api/coupons'
import type { Prize } from '@/features/lottery/types'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const originalAdapter = apiClient.defaults.adapter
const BaseDialog = { props: ['show'], template: '<div v-if="show"><slot /></div>' }
const template = (overrides: Partial<CouponTemplate> = {}): CouponTemplate => ({ id: 7, name: '充值满减券',
  kind: 'fixed', currency: 'CNY', min_amount: 100, value: 10, max_discount: 0, valid_days: 7,
  stackable: false, enabled: true, max_issues: 10, per_user_limit: 1, issued_count: 2, ...overrides })
const render = (prize: Prize = { ...newPrize(), name: 'Coupon prize' }) => mount(PrizeDialog, {
  props: { prize, groups: [], fragmentTypes: [] }, global: { stubs: { BaseDialog } }
})
const settle = async () => { await vi.dynamicImportSettled(); await flushPromises() }
let requests: InternalAxiosRequestConfig[]
let templates: CouponTemplate[]
beforeEach(() => {
  requests = []; templates = [template(), template({ id: 8, enabled: false }), template({ id: 9, issued_count: 10 })]
  localStorage.setItem('auth_token', 'coupon-lottery-test')
  apiClient.defaults.adapter = async config => {
    requests.push(config)
    return { data: { code: 0, data: templates }, config, status: 200, statusText: 'OK', headers: {} }
  }
})
afterEach(() => { apiClient.defaults.adapter = originalAdapter; localStorage.removeItem('auth_token') })

describe('lottery coupon prize editor', () => {
  it('loads templates on demand through the authenticated adapter and saves one selected coupon', async () => {
    const wrapper = render(); await flushPromises()
    expect(requests).toHaveLength(0)
    await wrapper.get('[data-testid="prize-type"]').setValue('coupon'); await settle()
    expect(requests).toHaveLength(1)
    expect(requests[0].url).toBe('/admin/payment/coupons/templates')
    expect(requests[0].method).toBe('get')
    expect(requests[0].headers.get('Authorization')).toBe('Bearer coupon-lottery-test')
    const options = [...wrapper.get<HTMLSelectElement>('[data-testid="prize-coupon"]').element.options]
    expect(options.find(option => option.value === '7')?.disabled).toBe(false)
    expect(options.find(option => option.value === '8')?.disabled).toBe(true)
    expect(options.find(option => option.value === '9')?.disabled).toBe(true)
    await wrapper.get('[data-testid="prize-coupon"]').setValue('7')
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    expect(wrapper.emitted('save')![0][0]).toMatchObject({ type: 'coupon', coupon_template_id: 7,
      coupon_name: '充值满减券', amount: 0, group_id: null, days: 0, fragment_count: 0 })
  })

  it('retries a failed template request without losing the prize draft', async () => {
    let attempts = 0
    apiClient.defaults.adapter = async config => {
      attempts++
      if (attempts === 1) throw new AxiosError('network offline', 'ERR_NETWORK', config)
      return { data: { code: 0, data: [template()] }, config, status: 200, statusText: 'OK', headers: {} }
    }
    const wrapper = render({ ...newPrize(), type: 'coupon', name: 'Retained reward', coupon_template_id: 7 }); await settle()
    expect(wrapper.get('[data-testid="coupon-retry"]').exists()).toBe(true)
    await wrapper.get('[data-testid="coupon-retry"]').trigger('click'); await settle()
    expect(attempts).toBe(2)
    expect(wrapper.get<HTMLInputElement>('[data-testid="prize-name"]').element.value).toBe('Retained reward')
    expect(wrapper.find('[data-testid="coupon-retry"]').exists()).toBe(false)
  })

  it('rejects unavailable active templates but preserves a disabled historical prize reference', async () => {
    const value = { ...newPrize(), type: 'coupon' as const, name: 'Old prize', coupon_template_id: 8, coupon_name: 'Old coupon' }
    const wrapper = render(value); await settle()
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    expect(wrapper.emitted('save')).toBeUndefined()
    expect(wrapper.get('[role="alert"]').text()).toBe('lottery.admin.errors.couponInvalid')
    await wrapper.get('[data-testid="prize-enabled"]').setValue(false)
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    expect(wrapper.emitted('save')![0][0]).toMatchObject({ enabled: false, coupon_template_id: 8, coupon_name: 'Old coupon' })
  })

  it('shows an empty-template state and clears coupon fields after switching reward type', async () => {
    templates = []
    const value = { ...newPrize(), type: 'coupon' as const, name: 'Prize', coupon_template_id: 7, coupon_name: 'Coupon' }
    const wrapper = render(value); await settle()
    expect(wrapper.text()).toContain('lottery.admin.noCouponTemplates')
    await wrapper.get('[data-testid="prize-type"]').setValue('balance')
    await wrapper.get('[data-testid="prize-form"]').trigger('submit')
    const saved = wrapper.emitted('save')![0][0] as Prize
    expect(saved).not.toHaveProperty('coupon_template_id')
    expect(saved).not.toHaveProperty('coupon_name')
    expect(normalizePrize(value).coupon_template_id).toBe(7)
  })

  it.each([undefined, null, 0, -1, 1.5, Number.MAX_SAFE_INTEGER + 1])('rejects an invalid coupon template ID %s', coupon_template_id => {
    expect(validatePrize({ ...newPrize(), name: 'Coupon', type: 'coupon', coupon_template_id })).toBe('couponInvalid')
  })
})
