import { describe, expect, it, vi } from 'vitest'

const seen: Array<{ path?: string; method?: string; payload?: unknown; params?: unknown }> = []
vi.mock('../client', async () => {
  const { default: client } = await import('axios')
  return { apiClient: client.create({ adapter: async config => {
    seen.push({ method: config.method, path: config.url, params: config.params, payload: config.data && JSON.parse(config.data) })
    return { config, data: {}, headers: {}, status: 200, statusText: 'OK' }
  } }) }
})
import { adminCouponAPI, couponAPI, type CouponTemplate } from '../coupons'

describe('recharge coupon HTTP contract', () => {
  it('uses the authenticated wallet, quotes the selected payment subtype and keeps issuance under admin routes', async () => {
    seen.length = 0
    const template: CouponTemplate = {
      id: 0, name: 'Recharge', kind: 'fixed', currency: 'USD', min_amount: 100, value: 10,
      max_discount: 10, valid_days: 7, stackable: false, enabled: true, max_issues: 9, per_user_limit: 1, issued_count: 0,
    }
    const filters = { page: 1, page_size: 20, status: 'available' }
    const batch = { template_id: 8, user_ids: [11], quantity: 1, request_id: 'one-batch' }
    await couponAPI.mine(filters)
    await couponAPI.quote(7, 100, 'stripe', 'card')
    await couponAPI.usage(filters)
    await adminCouponAPI.templates()
    await adminCouponAPI.save(template)
    await adminCouponAPI.save({ ...template, id: 8, enabled: false })
    await adminCouponAPI.issue(batch)
    await adminCouponAPI.list(filters)
    await adminCouponAPI.revoke(7)
    await adminCouponAPI.usage(filters)
    expect(seen.map(({method, path}) => [method, path])).toEqual([
      ['get', '/payment/coupons'], ['post', '/payment/coupons/7/quote'], ['get', '/payment/coupons/usage'],
      ['get', '/admin/payment/coupons/templates'], ['post', '/admin/payment/coupons/templates'],
      ['put', '/admin/payment/coupons/templates/8'], ['post', '/admin/payment/coupons/issue'],
      ['get', '/admin/payment/coupons'], ['post', '/admin/payment/coupons/7/revoke'], ['get', '/admin/payment/coupons/usage'],
    ])
    expect(seen[0].params).toEqual(filters)
    expect(seen[1].payload).toEqual({ amount: 100, payment_type: 'stripe', payment_subtype: 'card' })
    expect(seen[5].payload).toMatchObject({ id: 8, enabled: false })
    expect(seen[6].payload).toEqual(batch)
  })
})
