import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { reactive, ref } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { useAppStore } from '@/stores/app'
import type { PublicSettings } from '@/types'
import AppSidebar from '../AppSidebar.vue'

const auth = reactive({ isAdmin: false, isObserver: false, isSimpleMode: false })
vi.mock('@/stores', async () => ({
  useAppStore: (await import('@/stores/app')).useAppStore,
  useAuthStore: () => auth,
  useOnboardingStore: () => ({}),
  useAdminSettingsStore: () => ({ fetch: vi.fn(), customMenuItems: [] }),
}))
vi.mock('@/api/auth', () => ({ getPublicSettings: vi.fn() }))
vi.mock('@/api/admin/system', () => ({ checkUpdates: vi.fn() }))
vi.mock('@/api/admin/vm2apiFeature', () => ({
  getVM2APIFeatureSettings: vi.fn().mockResolvedValue({ enabled: false }),
}))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: ref(false), refreshBatchImageAccess: vi.fn() }),
}))
vi.mock('@/i18n', () => ({ getLocale: () => 'en', i18n: { global: { t: (key: string) => key } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, locale: ref('en') }) }))
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/dashboard' }),
  useRouter: () => ({ push: vi.fn() }),
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  localStorage.clear()
  delete window.__APP_CONFIG__
  setActivePinia(createPinia())
  auth.isAdmin = false
  auth.isSimpleMode = false
  useAppStore().publicSettingsLoaded = true
})

describe('video task menu and feature search', () => {
  it.each([false, true])('follows the saved global switch for admin=%s', async isAdmin => {
    auth.isAdmin = isAdmin
    const app = useAppStore()
    const sidebar = mount(AppSidebar, { global: { stubs: {
      RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
      VersionBadge: true, FeatureSearch: true, Icon: true,
    } } })
    await flushPromises()
    const visible = () => sidebar.find('a[href="/video-tasks"]').exists()
    const searchable = () => {
      const search = sidebar.findComponent({ name: 'FeatureSearch' })
      return search.exists() && search.props('items').some((item: { path: string }) => item.path === '/video-tasks')
    }
    expect(visible()).toBe(false)
    expect(searchable()).toBe(false)
    app.cachedPublicSettings = { video_tasks_enabled: true } as PublicSettings
    await flushPromises()
    expect(visible()).toBe(true)
    expect(searchable()).toBe(isAdmin)
    app.cachedPublicSettings = { video_tasks_enabled: false } as PublicSettings
    await flushPromises()
    expect(visible()).toBe(false)
    expect(searchable()).toBe(false)
  })
})
