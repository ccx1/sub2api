import type { RouteLocationGeneric, RouteLocationNormalized, RouteLocationRaw } from 'vue-router'
import type { PublicSettings } from '@/types'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'

// Vue Router 接受大小写和尾斜杠变体，开关判断保持相同语义。
function normalizedBillingPath(path: string): string {
  return path.toLowerCase().replace(/\/+$/, '')
}

export function isBillingRoute(path: string): boolean {
  return ['/orders', '/redeem', '/billing'].includes(normalizedBillingPath(path))
}

export function resolveBillingRedirect(
  to: Pick<RouteLocationGeneric, 'path' | 'query' | 'hash'>,
  settings: Partial<PublicSettings> | null | undefined,
): RouteLocationRaw | null {
  const merged = resolveFeatureFlag(settings, FeatureFlags.billingRedeemMerged)
  const path = normalizedBillingPath(to.path)
  if (merged && (path === '/orders' || path === '/redeem')) {
    return {
      path: '/billing',
      query: { ...to.query, tab: path === '/orders' ? 'orders' : 'redeem' },
      hash: to.hash,
    }
  }
  if (!merged && path === '/billing') {
    return {
      path: to.query.tab !== 'redeem' && settings?.payment_enabled === true ? '/orders' : '/redeem',
      query: { ...to.query },
      hash: to.hash,
    }
  }
  return null
}

export function redirectLegacyRedeem(to: RouteLocationGeneric): RouteLocationRaw {
  return {
    path: '/billing',
    query: { ...to.query, tab: 'redeem' },
    hash: to.hash,
  }
}

export function isLegacyRedeemNavigation(
  to: Pick<RouteLocationNormalized, 'path' | 'redirectedFrom'>,
): boolean {
  return normalizedBillingPath(to.path) === '/redeem'
    || normalizedBillingPath(to.redirectedFrom?.path ?? '') === '/redeem'
}
