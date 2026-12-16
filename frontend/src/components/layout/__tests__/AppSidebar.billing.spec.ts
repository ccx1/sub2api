import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { reactive, ref } from 'vue'
import type { PublicSettings } from '@/types'
import AppSidebar from '../AppSidebar.vue'

const auth = reactive({ isAdmin: false, isObserver: false, isSimpleMode: false })
const app = reactive({
  sidebarCollapsed: false, mobileOpen: false, sidebarScrollTop: 0,
  siteName: 'Test', siteLogo: '', siteVersion: '', publicSettingsLoaded: true,
  cachedPublicSettings: {} as Partial<PublicSettings>, backendModeEnabled: false,
})
vi.mock('@/stores', () => ({
  useAuthStore: () => auth, useAppStore: () => app,
  useOnboardingStore: () => ({}),
  useAdminSettingsStore: () => ({ fetch: vi.fn(), customMenuItems: [] }),
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/vm2apiFeature', () => ({
  useVM2APIFeatureStore: () => ({ enabled: false, fetch: vi.fn().mockResolvedValue(undefined) }),
}))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: ref(false), refreshBatchImageAccess: vi.fn() }),
}))
vi.mock('@/i18n', () => ({ getLocale: () => 'en', i18n: { global: { t: (key: string) => key } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: ref('en') }) }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/dashboard' }), useRouter: () => ({ push: vi.fn() }),
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  auth.isAdmin = auth.isObserver = auth.isSimpleMode = false
  app.sidebarCollapsed = false
  app.cachedPublicSettings = { payment_enabled: true }
  localStorage.clear()
})
const mountSidebar = () => mount(AppSidebar, {
  global: { stubs: {
    RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
    VersionBadge: true, FeatureSearch: true, Icon: true,
  } },
})

describe('billing menu follows the global merge setting', () => {
  it('keeps invoice administration available and gates user navigation and feature search', async () => {
    auth.isAdmin = true
    const sidebar = mountSidebar()
    expect(sidebar.find('a[href="/admin/invoices"]').exists()).toBe(true)
    for (const enabled of [false, true, false]) {
      app.cachedPublicSettings.invoice_enabled = enabled
      await flushPromises()
      expect(sidebar.find('a[href="/invoices"]').exists()).toBe(enabled)
      const items = sidebar.getComponent({ name: 'FeatureSearch' }).props('items')
      expect(items.some((item: { path: string }) => item.path === '/invoices')).toBe(enabled)
    }
  })

  it.each([false, true])('uses separate entries by default for admin=%s', async isAdmin => {
    auth.isAdmin = isAdmin
    const sidebar = mountSidebar()
    await flushPromises()
    expect(sidebar.find('a[href="/orders"]').exists()).toBe(true)
    expect(sidebar.get('a[href="/redeem"]').text()).toBe('nav.redeem')
    expect(sidebar.find('a[href="/billing"]').exists()).toBe(false)
  })

  it.each([false, true])('merges both entries and restores them after disabling for admin=%s', async isAdmin => {
    auth.isAdmin = isAdmin
    const sidebar = mountSidebar()
    app.cachedPublicSettings.billing_redeem_merged = true
    await flushPromises()
    expect(sidebar.get('a[href="/billing"]').text()).toBe('billing.title')
    expect(sidebar.find('a[href="/orders"]').exists()).toBe(false)
    expect(sidebar.find('a[href="/redeem"]').exists()).toBe(false)
    if (isAdmin) {
      const items = sidebar.getComponent({ name: 'FeatureSearch' }).props('items')
      expect(items.some((item: { path: string }) => item.path === '/billing')).toBe(true)
      expect(items.some((item: { path: string }) => item.path === '/orders')).toBe(false)
    }
    app.cachedPublicSettings.billing_redeem_merged = false
    await flushPromises()
    expect(sidebar.find('a[href="/orders"]').exists()).toBe(true)
    expect(sidebar.find('a[href="/redeem"]').exists()).toBe(true)
    expect(sidebar.find('a[href="/billing"]').exists()).toBe(false)
  })

  it.each([false, true])('keeps redemption available with payment disabled, merged=%s', async merged => {
    app.cachedPublicSettings = { payment_enabled: false, billing_redeem_merged: merged }
    const sidebar = mountSidebar()
    await flushPromises()
    expect(sidebar.find('a[href="/orders"]').exists()).toBe(false)
    expect(sidebar.find('a[href="/billing"]').exists()).toBe(merged)
    expect(sidebar.find('a[href="/redeem"]').exists()).toBe(!merged)
  })

  it.each([false, true])('keeps financial menus hidden in simple mode, merged=%s', async merged => {
    auth.isSimpleMode = true
    app.cachedPublicSettings.billing_redeem_merged = merged
    const sidebar = mountSidebar()
    await flushPromises()
    expect(sidebar.find('a[href="/orders"], a[href="/billing"], a[href="/redeem"]').exists()).toBe(false)
  })
})
