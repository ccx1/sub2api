import { beforeEach, describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import type { PublicSettings } from '@/types'
import router from '../index'

const auth = reactive({
  isAuthenticated: true, isAdmin: false, isObserver: false,
  isSimpleMode: false, canManageAccounts: false, checkAuth: vi.fn(),
})
const app = reactive({
  cachedPublicSettings: {} as Partial<PublicSettings> | null,
  publicSettingsLoaded: true, backendModeEnabled: false, siteName: 'Test',
  fetchPublicSettings: vi.fn(),
})
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({ customMenuItems: [] }) }))
vi.mock('@/stores/adminCompliance', () => ({ useAdminComplianceStore: () => ({ initialized: true }) }))
vi.mock('../title', () => ({ resolveRouteDocumentTitle: () => 'Test' }))
vi.mock('@/utils/settingsSearch', () => ({ settingsLocation: () => ({ linked: false }) }))
vi.mock('@/composables/useNavigationLoading', () => ({
  useNavigationLoadingState: () => ({ startNavigation: vi.fn(), endNavigation: vi.fn() }),
}))
vi.mock('@/composables/useRoutePrefetch', () => ({
  useRoutePrefetch: () => ({ triggerPrefetch: vi.fn() }),
}))
vi.mock('vue-router', async importOriginal => {
  const original = await importOriginal<typeof import('vue-router')>()
  return { ...original, createWebHistory: original.createMemoryHistory }
})
vi.mock('@/views/user/DashboardView.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/views/admin/DashboardView.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/views/user/BillingView.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/views/user/RedeemView.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/views/user/UserOrdersView.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/views/auth/LoginView.vue', () => ({ default: { template: '<div />' } }))

beforeEach(async () => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => undefined)
  auth.isAuthenticated = true
  auth.isAdmin = auth.isSimpleMode = false
  app.cachedPublicSettings = { payment_enabled: true, billing_redeem_merged: false }
  app.publicSettingsLoaded = true
  app.fetchPublicSettings.mockReset()
  await router.replace('/dashboard')
})

describe('real billing navigation guard', () => {
  it.each(['/orders', '/redeem'])('keeps standalone %s when merging is disabled', async path => {
    await router.push(path)
    expect(router.currentRoute.value.path).toBe(path)
  })

  it.each([['/orders', 'orders'], ['/redeem', 'redeem']])('merges old %s links after loading settings', async (path, tab) => {
    app.publicSettingsLoaded = false
    app.cachedPublicSettings = null
    app.fetchPublicSettings.mockImplementationOnce(async () => {
      app.cachedPublicSettings = { payment_enabled: true, billing_redeem_merged: true }
      app.publicSettingsLoaded = true
    })
    await router.push({ path, query: { campaign: 'retained' }, hash: '#history' })
    expect(app.fetchPublicSettings).toHaveBeenCalledTimes(1)
    expect(router.currentRoute.value).toMatchObject({
      path: '/billing', query: { campaign: 'retained', tab }, hash: '#history',
    })
  })

  it('restores old merged bookmarks to standalone orders after disabling', async () => {
    await router.push('/billing?tab=orders&campaign=retained#history')
    expect(router.currentRoute.value).toMatchObject({
      path: '/orders', query: { tab: 'orders', campaign: 'retained' }, hash: '#history',
    })
  })

  it.each([false, true])('allows redemption when payment is disabled, merged=%s', async merged => {
    app.cachedPublicSettings = { payment_enabled: false, billing_redeem_merged: merged }
    await router.push('/redeem?coupon=test#history')
    expect(router.currentRoute.value.path).toBe(merged ? '/billing' : '/redeem')
    expect(router.currentRoute.value.query.coupon).toBe('test')
  })

  it.each([false, true])('preserves the simple-mode redemption restriction, merged=%s', async merged => {
    auth.isSimpleMode = true
    app.cachedPublicSettings = { payment_enabled: true, billing_redeem_merged: merged }
    await router.push('/redeem')
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })

  it('keeps merged links out of simple mode', async () => {
    auth.isSimpleMode = true
    await router.push('/billing?tab=orders')
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })

  it.each(['/redeem/', '/REDEEM', '/billing/', '/BILLING'])('blocks alternate %s addresses in simple mode', async path => {
    auth.isSimpleMode = true
    await router.push(path)
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })

  it.each(['/redeem/', '/REDEEM', '/orders/', '/ORDERS'])('merges alternate %s addresses', async path => {
    app.cachedPublicSettings = { payment_enabled: true, billing_redeem_merged: true }
    await router.push(path)
    expect(router.currentRoute.value.path).toBe('/billing')
  })

  it.each(['/billing/', '/BILLING'])('restores alternate %s addresses when merging is disabled', async path => {
    await router.push({ path, query: { tab: 'orders' } })
    expect(router.currentRoute.value.path).toBe('/orders')
  })

  it('requires authentication before resolving the billing mode', async () => {
    auth.isAuthenticated = false
    await router.push('/billing?tab=redeem#history')
    expect(router.currentRoute.value.path).toBe('/login')
    expect(router.currentRoute.value.query.redirect).toBe('/billing?tab=redeem#history')
  })
})
