import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

type NavigationGuard = (
  to: Record<string, any>,
  from: Record<string, any>,
  next: ReturnType<typeof vi.fn>
) => Promise<void>

const routerHarness = vi.hoisted(() => ({
  guard: null as NavigationGuard | null,
  routes: [] as { path: string; meta?: Record<string, unknown> }[],
}))

const authStore = vi.hoisted(() => ({
  checkAuth: vi.fn(),
  isAuthenticated: true,
  isAdmin: false,
  isObserver: false,
  canManageAccounts: false,
  isSimpleMode: false,
  hasPendingAuthSession: false,
}))

const appStore = vi.hoisted(() => ({
  siteName: 'Sub2API',
  backendModeEnabled: false,
  publicSettingsLoaded: false,
  cachedPublicSettings: null as null | {
    payment_enabled?: boolean
    risk_control_enabled?: boolean
    subscription_enabled?: boolean
    shared_pool_enabled?: boolean
    video_tasks_enabled?: boolean
    invoice_enabled?: boolean
    custom_menu_items?: []
  },
  fetchPublicSettings: vi.fn(),
}))

vi.mock('vue-router', () => ({
  createWebHistory: vi.fn(() => ({})),
  createRouter: vi.fn((options) => {
    routerHarness.routes = options.routes
    return {
    beforeEach: vi.fn((guard: NavigationGuard) => {
      routerHarness.guard = guard
    }),
    afterEach: vi.fn(),
    onError: vi.fn(),
    }
  }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authStore,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => appStore,
}))

vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({ customMenuItems: [] }),
}))

vi.mock('@/stores/adminCompliance', () => ({
  useAdminComplianceStore: () => ({
    initialized: true,
    fetchStatus: vi.fn(),
    requireAcknowledgement: vi.fn(),
  }),
}))

vi.mock('@/composables/useNavigationLoading', () => ({
  useNavigationLoadingState: () => ({
    startNavigation: vi.fn(),
    endNavigation: vi.fn(),
    isLoading: { value: false },
  }),
}))

vi.mock('@/composables/useRoutePrefetch', () => ({
  useRoutePrefetch: () => ({
    triggerPrefetch: vi.fn(),
    cancelPendingPrefetch: vi.fn(),
    resetPrefetchState: vi.fn(),
  }),
}))

function createDeferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise
  })
  return { promise, resolve }
}

function runGuard(meta: Record<string, unknown>, path: string) {
  if (!routerHarness.guard) {
    throw new Error('router guard was not registered')
  }

  const next = vi.fn()
  const navigation = routerHarness.guard(
    {
      path,
      fullPath: path,
      name: 'FeatureRoute',
      params: {},
      meta: { requiresAuth: true, ...meta },
    },
    {},
    next
  )
  return { navigation, next }
}

describe('feature route guard', () => {
  beforeAll(async () => {
    await import('@/router')
  })

  beforeEach(() => {
    authStore.isAuthenticated = true
    authStore.isAdmin = false
    authStore.isObserver = false
    appStore.backendModeEnabled = false
    authStore.isSimpleMode = false
    appStore.publicSettingsLoaded = false
    appStore.cachedPublicSettings = null
    appStore.fetchPublicSettings.mockReset()
  })

  it('allows observers own usage in backend mode without opening other user or admin pages', async () => {
    appStore.backendModeEnabled = true
    authStore.isObserver = true
    for (const simple of [false, true]) {
      authStore.isSimpleMode = simple
      const own = runGuard({}, '/usage')
      await own.navigation
      expect(own.next).toHaveBeenCalledWith()
    }
    const admin = runGuard({ requiresAdmin: true }, '/admin/usage')
    await admin.navigation
    expect(admin.next).toHaveBeenCalledWith('/dashboard')
    const other = runGuard({}, '/keys')
    await other.navigation
    expect(other.next).toHaveBeenCalledWith('/login')
    authStore.isObserver = false
    const user = runGuard({}, '/usage')
    await user.navigation
    expect(user.next).toHaveBeenCalledWith('/login')
  })

  it.each([undefined, false, true])('gates invoice access by the saved flag (%s) while keeping admin checks', async enabled => {
    const { loadLocaleMessages } = await import('@/i18n')
    await loadLocaleMessages('en')
    appStore.publicSettingsLoaded = true
    appStore.cachedPublicSettings = { invoice_enabled: enabled }
    const user = routerHarness.routes.find(item => item.path === '/invoices')!
    const admin = routerHarness.routes.find(item => item.path === '/admin/invoices')!
    const userGuard = runGuard(user.meta!, user.path)
    await userGuard.navigation
    if (enabled) expect(userGuard.next).toHaveBeenCalledWith()
    else expect(userGuard.next).toHaveBeenCalledWith('/dashboard')
    const guard = runGuard(admin.meta!, admin.path)
    await guard.navigation
    expect(guard.next).toHaveBeenCalledWith('/dashboard')
  })

  it('waits for the first public-settings request before deciding payment access', async () => {
    const deferred = createDeferred<{ payment_enabled: boolean }>()
    appStore.fetchPublicSettings.mockImplementation(async () => {
      const settings = await deferred.promise
      appStore.cachedPublicSettings = settings
      appStore.publicSettingsLoaded = true
      return settings
    })

    const { navigation, next } = runGuard({ requiresPayment: true }, '/purchase')

    await vi.waitFor(() => expect(appStore.fetchPublicSettings).toHaveBeenCalledTimes(1))
    expect(next).not.toHaveBeenCalled()

    deferred.resolve({ payment_enabled: true })
    await navigation
    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith()
  })

  it.each([
    ['payment', { requiresPayment: true }, '/purchase'],
    ['risk control', { requiresRiskControl: true }, '/admin/risk-control'],
    ['subscription', { requiresSubscription: true }, '/subscriptions'],
  ])('does not treat a failed %s settings load as explicitly disabled', async (_name, meta, path) => {
    authStore.isAdmin = meta.requiresRiskControl === true
    appStore.fetchPublicSettings.mockResolvedValue(null)

    const { navigation, next } = runGuard(meta, path)
    await navigation

    expect(appStore.publicSettingsLoaded).toBe(false)
    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith()
  })

  it.each([
    ['payment', { requiresPayment: true }, { payment_enabled: false }, '/dashboard'],
    [
      'risk control',
      { requiresRiskControl: true },
      { risk_control_enabled: false },
      '/admin/settings',
    ],
    ['subscription', { requiresSubscription: true }, { subscription_enabled: false }, '/dashboard'],
    ['shared pool', { requiresSharedPool: true }, { shared_pool_enabled: false }, '/dashboard'],
  ])('redirects when loaded settings explicitly disable %s', async (_name, meta, settings, target) => {
    authStore.isAdmin = meta.requiresRiskControl === true
    appStore.cachedPublicSettings = settings
    appStore.publicSettingsLoaded = true

    const { navigation, next } = runGuard(meta, '/feature')
    await navigation

    expect(appStore.fetchPublicSettings).not.toHaveBeenCalled()
    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith(target)
  })
})

describe('video task routes are opt-in', () => {
  beforeEach(() => {
    authStore.isAdmin = false
    authStore.isSimpleMode = false
    appStore.backendModeEnabled = false
    appStore.publicSettingsLoaded = true
    appStore.cachedPublicSettings = {}
    appStore.fetchPublicSettings.mockReset()
  })

  it.each([undefined, false, true])('uses the saved switch (%s) for direct navigation', async enabled => {
    const route = routerHarness.routes.find(item => item.path === '/video-tasks')!
    expect(route.meta?.requiresVideoTasks).toBe(true)
    appStore.cachedPublicSettings = { video_tasks_enabled: enabled }
    const { navigation, next } = runGuard(route.meta!, route.path)
    await navigation
    if (enabled === true) expect(next).toHaveBeenCalledWith()
    else expect(next).toHaveBeenCalledWith('/dashboard')
  })

  it('waits for the initial settings response before allowing an enabled panel', async () => {
    appStore.publicSettingsLoaded = false
    const deferred = createDeferred<{ video_tasks_enabled: boolean }>()
    appStore.fetchPublicSettings.mockImplementation(async () => {
      const settings = await deferred.promise
      appStore.cachedPublicSettings = settings
      appStore.publicSettingsLoaded = true
      return settings
    })
    const { navigation, next } = runGuard({ requiresVideoTasks: true }, '/video-tasks')
    await vi.waitFor(() => expect(appStore.fetchPublicSettings).toHaveBeenCalledOnce())
    expect(next).not.toHaveBeenCalled()
    deferred.resolve({ video_tasks_enabled: true })
    await navigation
    expect(next).toHaveBeenCalledWith()
  })

  it('keeps the panel closed when settings cannot be loaded', async () => {
    appStore.publicSettingsLoaded = false
    appStore.cachedPublicSettings = null
    appStore.fetchPublicSettings.mockResolvedValue(null)
    const { navigation, next } = runGuard({ requiresVideoTasks: true }, '/video-tasks')
    await navigation
    expect(next).toHaveBeenCalledWith('/dashboard')
  })

  it('also closes the personal video panel for administrators', async () => {
    authStore.isAdmin = true
    const { navigation, next } = runGuard({ requiresVideoTasks: true }, '/video-tasks')
    await navigation
    expect(next).toHaveBeenCalledWith('/admin/dashboard')
    authStore.isAdmin = false
  })
})

describe('observer and proxy-quality route boundaries', () => {
  beforeEach(() => {
    authStore.isAuthenticated = true
    authStore.isAdmin = false
    authStore.isObserver = false
    authStore.canManageAccounts = false
    authStore.isSimpleMode = false
    appStore.backendModeEnabled = false
    appStore.publicSettingsLoaded = true
    appStore.cachedPublicSettings = {}
  })

  it.each(['user', 'observer', 'admin'])('limits proxy-quality administration for %s', async (role) => {
    authStore.isAdmin = role === 'admin'
    authStore.isObserver = role === 'observer'
    authStore.canManageAccounts = role !== 'user'
    const route = routerHarness.routes.find((item) => item.path === '/admin/proxy-quality')
    expect(route?.meta?.requiresAdmin).toBe(true)
    const { navigation, next } = runGuard(route!.meta!, route!.path)
    await navigation
    if (role === 'admin') expect(next).toHaveBeenCalledWith()
    else expect(next).toHaveBeenCalledWith('/dashboard')
  })

  it.each(['user', 'observer', 'admin'])('limits the independent borrowing policy to administrators for %s', async role => {
    authStore.isAdmin = role === 'admin'
    authStore.isObserver = role === 'observer'
    authStore.canManageAccounts = role !== 'user'
    const route = routerHarness.routes.find(item => item.path === '/admin/borrowing-policy')
    expect(route?.meta?.requiresAuth).toBe(true)
    expect(route?.meta?.requiresAdmin).toBe(true)
    const { navigation, next } = runGuard(route!.meta!, route!.path)
    await navigation
    if (role === 'admin') expect(next).toHaveBeenCalledWith()
    else expect(next).toHaveBeenCalledWith('/dashboard')
  })

  it.each(['user', 'observer', 'admin'])('limits VM management to administrators for %s', async role => {
    authStore.isAdmin = role === 'admin'
    authStore.isObserver = role === 'observer'
    authStore.canManageAccounts = role !== 'user'
    const route = routerHarness.routes.find(item => item.path === '/admin/vm-management')
    expect(route?.meta?.requiresAuth).toBe(true)
    expect(route?.meta?.requiresAdmin).toBe(true)
    const { navigation, next } = runGuard(route!.meta!, route!.path)
    await navigation
    if (role === 'admin') expect(next).toHaveBeenCalledWith()
    else expect(next).toHaveBeenCalledWith('/dashboard')
  })

  it('keeps account management available to observers in backend mode', async () => {
    authStore.isObserver = true
    authStore.canManageAccounts = true
    appStore.backendModeEnabled = true
    const route = routerHarness.routes.find((item) => item.path === '/admin/accounts')
    expect(route?.meta?.requiresAccountManagement).toBe(true)
    const { navigation, next } = runGuard(route!.meta!, route!.path)
    await navigation
    expect(next).toHaveBeenCalledWith()
    appStore.backendModeEnabled = false
    authStore.isObserver = false
    authStore.canManageAccounts = false
  })
})

describe('subscription route guard (opt-out flag)', () => {
  beforeEach(() => {
    authStore.isAdmin = false
    authStore.isSimpleMode = false
    appStore.publicSettingsLoaded = true
    appStore.fetchPublicSettings.mockReset()
  })

  it.each([
    ['missing key', {}],
    ['explicit true', { subscription_enabled: true }],
  ])('lets /subscriptions through when the flag is %s', async (_name, settings) => {
    appStore.cachedPublicSettings = settings

    const { navigation, next } = runGuard({ requiresSubscription: true }, '/subscriptions')
    await navigation

    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith()
  })

  it('sends admins to the admin dashboard when subscriptions are disabled', async () => {
    authStore.isAdmin = true
    appStore.cachedPublicSettings = { subscription_enabled: false }

    const { navigation, next } = runGuard({ requiresSubscription: true }, '/subscriptions')
    await navigation

    expect(next).toHaveBeenCalledWith('/admin/dashboard')
  })
})
