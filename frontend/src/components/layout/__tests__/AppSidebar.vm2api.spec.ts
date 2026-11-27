import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { reactive, ref } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { apiClient } from '@/api/client'
import AppSidebar from '../AppSidebar.vue'
import VM2APIFeatureSettings from '@/components/admin/settings/VM2APIFeatureSettings.vue'

const auth = reactive({ isAdmin: true, isObserver: false, isSimpleMode: false })
const app = reactive({
  sidebarCollapsed: false, mobileOpen: false, sidebarScrollTop: 0,
  siteName: 'Test', siteLogo: '', siteVersion: '', publicSettingsLoaded: true,
  cachedPublicSettings: {}, backendModeEnabled: false,
})
vi.mock('@/stores', () => ({
  useAuthStore: () => auth,
  useAppStore: () => app,
  useOnboardingStore: () => ({}),
  useAdminSettingsStore: () => ({ fetch: vi.fn(), customMenuItems: [] }),
}))
vi.mock('@/utils/featureFlags', () => ({
  FeatureFlags: {}, makeSidebarFlag: () => () => true, resolveFeatureFlag: () => true,
}))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: ref(false), refreshBatchImageAccess: vi.fn() }),
}))
vi.mock('@/i18n', () => ({ getLocale: () => 'en', i18n: { global: { t: (key: string) => key } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: ref('en') }) }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/admin/settings' }),
  useRouter: () => ({ push: vi.fn() }),
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))

const originalAdapter = apiClient.defaults.adapter
let serverEnabled: boolean
let failSave: boolean
let failRead: boolean
const requests: Array<{ method: string; url: string; data?: unknown }> = []
enableAutoUnmount(afterEach)

beforeEach(() => {
  setActivePinia(createPinia())
  auth.isAdmin = true
  auth.isObserver = false
  auth.isSimpleMode = false
  app.sidebarCollapsed = false
  localStorage.clear()
  requests.length = 0
  serverEnabled = true
  failSave = failRead = false
  apiClient.defaults.adapter = async config => {
    const data = config.data ? JSON.parse(config.data) : undefined
    requests.push({ method: config.method!, url: config.url!, data })
    if (config.url !== '/admin/settings/vm2api') throw new Error('Unexpected request')
    if (config.method === 'put' && !failSave) serverEnabled = data.enabled
    return {
      config, status: 200, statusText: 'OK', headers: {},
      data: config.method === 'get' && failRead
        ? { code: 500, message: 'Read failed' }
        : config.method === 'put' && failSave
          ? { code: 500, message: 'Save failed' }
          : { code: 0, data: { enabled: serverEnabled } },
    }
  }
})
afterEach(() => { apiClient.defaults.adapter = originalAdapter })

const stubs = {
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
  VersionBadge: true, FeatureSearch: true, Icon: true,
}
const mountSidebar = () => mount(AppSidebar, { global: { stubs } })
const mountSettings = () => mount(VM2APIFeatureSettings, { global: { stubs } })
const vmLink = 'a[href="/admin/vm-management"]'
const toggle = '[data-testid="vm-feature-toggle"]'
const save = '[data-testid="vm-feature-save"]'

describe('VM menu follows the saved feature switch', () => {
  it.each([true, false])('loads saved enabled=%s for the menu and feature search', async enabled => {
    serverEnabled = enabled
    const sidebar = mountSidebar()
    expect(sidebar.find(vmLink).exists()).toBe(false)
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(enabled)
    const items = sidebar.getComponent({ name: 'FeatureSearch' }).props('items')
    expect(items.some((item: { path: string }) => item.path === '/admin/vm-management')).toBe(enabled)
    expect(requests).toEqual([{ method: 'get', url: '/admin/settings/vm2api', data: undefined }])
  })

  it('hides only after a successful save and restores immediately when re-enabled', async () => {
    const sidebar = mountSidebar()
    const settings = mountSettings()
    await flushPromises()
    expect(requests.filter(r => r.method === 'get')).toHaveLength(1)
    expect(sidebar.find(vmLink).exists()).toBe(true)
    await settings.get(toggle).trigger('click')
    expect(sidebar.find(vmLink).exists()).toBe(true)
    await settings.get(save).trigger('click')
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(false)
    expect(serverEnabled).toBe(false)
    expect(requests.filter(r => r.method === 'put')).toEqual([
      { method: 'put', url: '/admin/settings/vm2api', data: { enabled: false } },
    ])
    await settings.get(toggle).trigger('click')
    await settings.get(save).trigger('click')
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(true)
    expect(serverEnabled).toBe(true)
  })

  it('retains the menu when saving fails, then hides it on retry', async () => {
    const sidebar = mountSidebar()
    const settings = mountSettings()
    await flushPromises()
    failSave = true
    await settings.get(toggle).trigger('click')
    await settings.get(save).trigger('click')
    await flushPromises()
    expect(settings.get('[role="alert"]').text()).toContain('Save failed')
    expect(sidebar.find(vmLink).exists()).toBe(true)
    expect(serverEnabled).toBe(true)
    failSave = false
    await settings.get(save).trigger('click')
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(false)
  })

  it('keeps a disabled VM hidden after a new frontend session', async () => {
    const settings = mountSettings()
    await flushPromises()
    await settings.get(toggle).trigger('click')
    await settings.get(save).trigger('click')
    await flushPromises()
    settings.unmount()
    setActivePinia(createPinia())
    const sidebar = mountSidebar()
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(false)
  })

  it('keeps the last confirmed menu state when a settings reload fails', async () => {
    const sidebar = mountSidebar()
    await flushPromises()
    failRead = true
    const settings = mountSettings()
    await flushPromises()
    expect(settings.get('[role="alert"]').text()).toContain('Read failed')
    expect(sidebar.find(vmLink).exists()).toBe(true)
  })

  it('also updates the collapsed simple-mode menu', async () => {
    auth.isSimpleMode = true
    app.sidebarCollapsed = true
    serverEnabled = false
    const sidebar = mountSidebar()
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(false)
    const settings = mountSettings()
    await flushPromises()
    await settings.get(toggle).trigger('click')
    await settings.get(save).trigger('click')
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(true)
  })

  it('does not fetch admin feature settings for non-admin users', async () => {
    auth.isAdmin = false
    const sidebar = mountSidebar()
    await flushPromises()
    expect(sidebar.find(vmLink).exists()).toBe(false)
    expect(requests).toEqual([])
  })
})
