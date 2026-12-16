import { describe, expect, it } from 'vitest'
import type { RouteLocationGeneric } from 'vue-router'
import { resolveBillingRedirect } from '../legacyRedeemRedirect'

const source = (path: string, tab = 'orders') => ({
  path, query: { campaign: 'test', tab }, hash: '#history',
}) as RouteLocationGeneric

describe('billing route mode', () => {
  it.each(['/orders', '/redeem'])('keeps %s independent when the switch is absent or disabled', path => {
    expect(resolveBillingRedirect(source(path), null)).toBeNull()
    expect(resolveBillingRedirect(source(path), {})).toBeNull()
    expect(resolveBillingRedirect(source(path), { billing_redeem_merged: false })).toBeNull()
  })

  it.each([['/orders', 'orders'], ['/redeem', 'redeem']])('redirects %s to the matching merged tab', (path, tab) => {
    expect(resolveBillingRedirect(source(path, 'unexpected'), { billing_redeem_merged: true })).toEqual({
      path: '/billing', query: { campaign: 'test', tab }, hash: '#history',
    })
  })

  it('keeps the merged page reachable when enabled', () => {
    expect(resolveBillingRedirect(source('/billing'), { billing_redeem_merged: true })).toBeNull()
  })

  it.each([['orders', '/orders'], ['redeem', '/redeem'], ['unexpected', '/orders']])(
    'returns a saved merged link with tab=%s to %s when disabled', (tab, path) => {
      expect(resolveBillingRedirect(source('/billing', tab), { billing_redeem_merged: false, payment_enabled: true }))
        .toEqual({ path, query: { campaign: 'test', tab }, hash: '#history' })
    },
  )

  it('keeps redemption accessible when payment is disabled or unavailable', () => {
    expect(resolveBillingRedirect(source('/billing'), { payment_enabled: false })).toMatchObject({ path: '/redeem' })
    expect(resolveBillingRedirect(source('/billing'), null)).toMatchObject({ path: '/redeem' })
  })
})
