import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import TokenGuardView from '../ops/TokenGuardView.vue'
import * as guard from '@/api/admin/accountTokenGuard'
import { groupsAPI } from '@/api/admin/groups'
import type { TokenGuardJob, TokenGuardLoginJob, TokenGuardStats, TokenGuardStatus } from '@/api/admin/accountTokenGuard'

vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/admin/operations/SmartOpsNav.vue', () => ({ default: { template: '<nav />' } }))
vi.mock('@/components/common/Select.vue', () => ({ default: { props: ['modelValue', 'options'], template: '<div />' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/accountTokenGuard', () => ({
  getTokenGuardStatus: vi.fn(), getTokenGuardJob: vi.fn(), cancelTokenGuardJob: vi.fn(),
  startTokenGuardRun: vi.fn(), saveTokenGuardConfig: vi.fn(), reloginTokenGuardAccount: vi.fn(),
  startTokenGuardLogin: vi.fn(), getTokenGuardLoginJob: vi.fn(), cancelTokenGuardLoginJob: vi.fn()
}))
vi.mock('@/api/admin/groups', () => ({ groupsAPI: { getAll: vi.fn() } }))

const stats = (): TokenGuardStats => ({ probed: 0, healthy: 0, auth_failed: 0, transient: 0,
  repaired: 0, state_fixed: 0, failed: 0, duration_ms: 0, started_at: 0 })
const job = (status = 'pending', completed = 0): TokenGuardJob => ({ id: 'job-1', status, manual: true,
  started_at: null, finished_at: null, total: 3, completed, stats: { ...stats(), probed: completed } })
const status = (): TokenGuardStatus => ({
  config: { enabled: true, activation_mode: 'builtin', group_ids: [21, 99], interval_seconds: 60,
    probe_endpoint: '', probe_model: 'test-model', probe_headers: {}, probe_timeout_seconds: 30,
    probe_concurrency: 2, max_probe_per_cycle: 20, auto_relogin: true, relogin_endpoint: '',
    relogin_headers: {}, relogin_accounts: [{ email: 'USER@example.com', password: 'test-password',
      mfa_secret: 'test-secret', disabled: true, expires_at: 2_000_000_000 }],
    restore_schedulable: true, fail_streak_threshold: 2, bark_key: '', notify_on_fix: false, notify_on_fail: false },
  accounts: [], events: [], runtime: { running: false, last_run: null, last_message: '', stats: stats() }
})
let wrapper: VueWrapper
async function mountView() { wrapper = mount(TokenGuardView); await flushPromises(); return wrapper.vm as any }
async function tick(ms = 1000) { await vi.advanceTimersByTimeAsync(ms); await flushPromises() }

beforeEach(() => {
  vi.useFakeTimers(); vi.resetAllMocks()
  vi.mocked(guard.getTokenGuardStatus).mockResolvedValue(status())
  vi.mocked(guard.startTokenGuardRun).mockResolvedValue(job())
  vi.mocked(guard.saveTokenGuardConfig).mockImplementation(async config => config)
  vi.mocked(groupsAPI.getAll).mockResolvedValue([])
})
afterEach(() => { wrapper?.unmount(); vi.useRealTimers() })

describe('token guard background jobs', () => {
  it('starts once, follows the returned job ID and reports progress and completion', async () => {
    vi.mocked(guard.getTokenGuardJob).mockResolvedValueOnce(job('running', 1)).mockResolvedValueOnce(job('succeeded', 3))
    const vm = await mountView(); const task = vm.run(); await flushPromises()
    await vm.run(); expect(guard.startTokenGuardRun).toHaveBeenCalledTimes(1)
    await tick()
    expect(guard.getTokenGuardJob).toHaveBeenCalledWith('job-1', expect.any(AbortSignal))
    expect(wrapper.get('[data-testid="guard-progress"]').text()).toBe('1/3')
    await tick(); await task
    expect(vm.running).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toBe('tokenGuard.runDone')
  })

  it('retains cancellation intent through stale polls and submits cancellation only once', async () => {
    vi.mocked(guard.cancelTokenGuardJob).mockResolvedValue({ ...job('running'), cancel_requested: true })
    vi.mocked(guard.getTokenGuardJob).mockResolvedValueOnce(job('running', 1)).mockResolvedValueOnce(job('canceled', 1))
    const vm = await mountView(); const task = vm.run(); await flushPromises()
    await vm.cancelRun(); await vm.cancelRun()
    expect(guard.cancelTokenGuardJob).toHaveBeenCalledOnce()
    await tick()
    expect(wrapper.get('[data-testid="cancel-guard-run"]').attributes('disabled')).toBeDefined()
    await tick(); await task
    expect(vm.running).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toBe('tokenGuard.runCanceled')
  })

  it('does not replace terminal cancellation with a previously requested running response', async () => {
    let resolvePoll!: (value: TokenGuardJob) => void
    vi.mocked(guard.getTokenGuardJob).mockImplementationOnce(() => new Promise(resolve => { resolvePoll = resolve }))
    vi.mocked(guard.cancelTokenGuardJob).mockResolvedValue(job('canceled', 1))
    const vm = await mountView(); const task = vm.run(); await flushPromises(); await tick()
    await vm.cancelRun(); resolvePoll(job('running', 1)); await flushPromises(); await task
    expect(vm.currentJob.status).toBe('canceled')
    expect(vm.notice).toBe('tokenGuard.runCanceled')
  })

  it.each(['missing', 'wrong-id'])('stops tracking a %s job and avoids restarting it from stale status', async reason => {
    const snapshot = status(); snapshot.runtime.job = job(); snapshot.runtime.running = true
    vi.mocked(guard.getTokenGuardStatus).mockResolvedValue(snapshot)
    if (reason === 'missing') vi.mocked(guard.getTokenGuardJob).mockRejectedValue({ response: { status: 404 } })
    else vi.mocked(guard.getTokenGuardJob).mockResolvedValue({ ...job(), id: 'other-job' })
    const vm = await mountView(); await tick()
    expect(vm.error).toBe('tokenGuard.jobUnavailable')
    expect(vm.running).toBe(false)
    await tick(30_000)
    expect(guard.getTokenGuardJob).toHaveBeenCalledTimes(1)
    expect(guard.startTokenGuardRun).not.toHaveBeenCalled()
  })

  it('stops after three consecutive polling failures without blocking further runs', async () => {
    vi.mocked(guard.getTokenGuardJob).mockRejectedValue(new Error('temporary network failure'))
    const vm = await mountView(); const task = vm.run(); await flushPromises()
    await tick(3000); await task
    expect(guard.getTokenGuardJob).toHaveBeenCalledTimes(3)
    expect(vm.running).toBe(false)
    expect(vm.error).toBe('tokenGuard.jobPollingFailed')
  })

  it('recovers a running job from status without starting another job', async () => {
    const snapshot = status(); snapshot.runtime.job = job('running', 1)
    vi.mocked(guard.getTokenGuardStatus).mockResolvedValue(snapshot)
    vi.mocked(guard.getTokenGuardJob).mockResolvedValue(job('succeeded', 3))
    const vm = await mountView()
    expect(vm.running).toBe(true); expect(guard.startTokenGuardRun).not.toHaveBeenCalled()
    await tick()
    expect(vm.notice).toBe('tokenGuard.runDone')
    expect(guard.getTokenGuardJob).toHaveBeenCalledTimes(1)
  })

  it('shows terminal and startup errors and releases the run lock', async () => {
    const vm = await mountView()
    vi.mocked(guard.startTokenGuardRun).mockRejectedValueOnce(new Error('start failed'))
    await vm.run(); expect(vm.error).toBe('start failed'); expect(vm.running).toBe(false)
    vi.mocked(guard.startTokenGuardRun).mockResolvedValueOnce({ ...job('failed'), error: 'inspection failed' })
    await vm.run(); expect(vm.error).toBe('inspection failed'); expect(vm.running).toBe(false)
  })

  it('refreshes summary statistics after another completed background round', async () => {
    const vm = await mountView()
    vi.mocked(guard.startTokenGuardRun).mockResolvedValueOnce(job('succeeded', 3))
    await vm.run(); await flushPromises()
    const next = status()
    next.runtime.stats = { ...stats(), probed: 9, repaired: 4, state_fixed: 2 }
    next.runtime.job = { ...job('succeeded', 9), id: 'job-2', stats: next.runtime.stats }
    vi.mocked(guard.getTokenGuardStatus).mockResolvedValueOnce(next)
    await vm.load(true); await flushPromises()
    expect(wrapper.findAll('.summary-card strong')[0].text()).toBe('9')
    expect(wrapper.findAll('.summary-card strong')[2].text()).toBe('4')
    expect(wrapper.findAll('.summary-card small')[2].text()).toBe('tokenGuard.stateFixed 2')
    expect(guard.getTokenGuardJob).not.toHaveBeenCalled()
  })

  it('aborts an in-flight poll and clears polling and refresh timers on unmount', async () => {
    vi.mocked(guard.getTokenGuardJob).mockImplementationOnce((_id, signal) => new Promise((_resolve, reject) => {
      signal?.addEventListener('abort', () => reject(new Error('aborted')), { once: true })
    }))
    const vm = await mountView(); const task = vm.run(); await flushPromises(); await tick()
    const signal = vi.mocked(guard.getTokenGuardJob).mock.calls[0][1]!
    wrapper.unmount(); await flushPromises(); await task
    expect(signal.aborted).toBe(true)
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('token guard local configuration', () => {
  it.each([true, false])('shows a read-only scheduling policy and preserves the legacy flag %s when saving', async restoreSchedulable => {
    const snapshot = status(); snapshot.config.restore_schedulable = restoreSchedulable
    vi.mocked(guard.getTokenGuardStatus).mockResolvedValue(snapshot)
    const vm = await mountView()
    const policy = wrapper.get('[data-testid="guard-scheduling-policy"]')
    expect(policy.text()).toContain('tokenGuard.schedulingPolicyHint')
    expect(policy.find('input, select, textarea, button').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('tokenGuard.restoreSchedulable')
    expect(wrapper.findAll('.settings-form input[type="checkbox"]')).toHaveLength(4)
    vm.draft.interval_seconds = 120
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(guard.saveTokenGuardConfig).toHaveBeenCalledWith(expect.objectContaining({
      interval_seconds: 120, restore_schedulable: restoreSchedulable
    }))
  })

  it('preserves dirty drafts, unknown selected groups and credential lifecycle fields', async () => {
    vi.mocked(groupsAPI.getAll).mockRejectedValue(new Error('group lookup failed'))
    const vm = await mountView()
    expect(vm.groupOptions).toEqual([{ value: 21, label: '#21' }, { value: 99, label: '#99' }])
    expect(vm.groupsLoadError).toBe(true)
    vm.draft.interval_seconds = 120
    const refresh = status(); refresh.config.activation_mode = 'external'; refresh.config.group_ids = []
    vi.mocked(guard.getTokenGuardStatus).mockResolvedValue(refresh)
    await vm.load(true)
    expect(vm.draft.activation_mode).toBe('builtin'); expect(vm.draft.interval_seconds).toBe(120)
    await vm.save()
    expect(guard.saveTokenGuardConfig).toHaveBeenCalledWith(expect.objectContaining({
      activation_mode: 'builtin', interval_seconds: 120, group_ids: [21, 99],
      relogin_accounts: [{ email: 'user@example.com', password: 'test-password', mfa_secret: 'test-secret',
        disabled: true, expires_at: 2_000_000_000 }]
    }))
  })
})

const loginJob = (state: TokenGuardLoginJob['status'] = 'running', created = true): TokenGuardLoginJob => ({
  id: 'login-1', email: 'user@example.com', status: state, account_id: 42, created
})
async function mountCredentials() {
  const snapshot = status()
  snapshot.config.enabled = false
  snapshot.config.relogin_accounts = [{ email: 'user@example.com', password: 'test-password', mfa_secret: '' }]
  vi.mocked(guard.getTokenGuardStatus).mockResolvedValue(snapshot)
  const vm = await mountView()
  vm.openCredsModal(); await flushPromises()
  return vm
}

describe('token guard credential login', () => {
  it.each([true, false])('shows a local success result for created=%s without changing guard settings', async created => {
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.getTokenGuardLoginJob).mockResolvedValue(loginJob('succeeded', created))
    const vm = await mountCredentials()
    await wrapper.get('[data-testid="credential-login"]').trigger('click'); await flushPromises()
    await tick()
    expect(guard.startTokenGuardLogin).toHaveBeenCalledWith('user@example.com')
    expect(guard.getTokenGuardLoginJob).toHaveBeenCalledWith('login-1', expect.any(AbortSignal))
    const modal = wrapper.get('[role="dialog"]')
    expect(modal.text()).toContain(created ? 'tokenGuard.loginCreated' : 'tokenGuard.loginUpdated')
    expect(vm.credentialLoginBusy).toBe(false)
    expect(vm.draft.enabled).toBe(false); expect(vm.draft.group_ids).toEqual([21, 99])
    expect(guard.saveTokenGuardConfig).not.toHaveBeenCalled()
  })

  it('requires saving dirty credentials explicitly and keeps save feedback in the modal', async () => {
    const vm = await mountCredentials()
    vm.credentials[0].password = 'updated-password'; await flushPromises()
    expect(wrapper.get('[data-testid="credential-login"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="credential-login-all"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="credential-login-save-hint"]').text()).toBe('tokenGuard.loginSaveFirst')
    await vm.loginCredential(vm.credentials[0]); await vm.loginAllCredentials()
    expect(guard.startTokenGuardLogin).not.toHaveBeenCalled()
    expect(guard.saveTokenGuardConfig).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="save-credential-config"]').trigger('click'); await flushPromises()
    expect(guard.saveTokenGuardConfig).toHaveBeenCalledOnce()
    expect(wrapper.get('[role="dialog"]').text()).toContain('tokenGuard.saved')
    expect(wrapper.get('[data-testid="credential-login"]').attributes('disabled')).toBeUndefined()
  })

  it('shows save errors inside the credential modal', async () => {
    const vm = await mountCredentials()
    vm.credentials[0].password = 'updated-password'
    vi.mocked(guard.saveTokenGuardConfig).mockRejectedValueOnce(new Error('save failed'))
    await vm.save(); await flushPromises()
    expect(wrapper.get('[role="dialog"]').text()).toContain('save failed')
    expect(vm.dirty).toBe(true)
  })

  it('disables login for disabled and expired credentials', async () => {
    const vm = await mountCredentials()
    vm.credentials = [
      { email: 'disabled@example.com', password: 'p', mfa_secret: '', disabled: true },
      { email: 'expired@example.com', password: 'p', mfa_secret: '', expires_at: 1 }
    ]
    vm.remote.config.relogin_accounts = vm.credentials.map((cred: object) => ({ ...cred }))
    await flushPromises()
    for (const button of wrapper.findAll('[data-testid="credential-login"]')) expect(button.attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="credential-login-all"]').attributes('disabled')).toBeDefined()
    for (const cred of vm.credentials) await vm.loginCredential(cred)
    await vm.loginAllCredentials()
    expect(guard.startTokenGuardLogin).not.toHaveBeenCalled()
  })

  it('locks submissions from the initial request through polling and shows terminal errors locally', async () => {
    let resolveStart!: (job: TokenGuardLoginJob) => void
    vi.mocked(guard.startTokenGuardLogin).mockImplementationOnce(() => new Promise(resolve => { resolveStart = resolve }))
    vi.mocked(guard.getTokenGuardLoginJob).mockResolvedValue({ ...loginJob('failed'), error: 'login rejected' })
    const vm = await mountCredentials()
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises()
    await vm.loginAllCredentials(); await vm.loginCredential(vm.credentials[0])
    expect(guard.startTokenGuardLogin).toHaveBeenCalledOnce()
    expect(wrapper.get('[data-testid="credential-login"]').attributes('disabled')).toBeDefined()
    resolveStart(loginJob()); await flushPromises(); await tick(); await task
    expect(wrapper.get('[role="dialog"] [role="alert"]').text()).toBe('login rejected')
    expect(vm.credentialLoginBusy).toBe(false)
  })

  it('shows startup failure and lets a closed modal reopen while login is running', async () => {
    const vm = await mountCredentials()
    vi.mocked(guard.startTokenGuardLogin).mockRejectedValueOnce(new Error('login start failed'))
    await vm.loginCredential(vm.credentials[0]); await flushPromises()
    expect(wrapper.get('[role="dialog"] [role="alert"]').text()).toBe('login start failed')
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValueOnce(loginJob())
    vi.mocked(guard.getTokenGuardLoginJob).mockResolvedValueOnce(loginJob('succeeded'))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises()
    vm.closeCredsModal(); await flushPromises()
    expect(wrapper.get('.creds-open').attributes('disabled')).toBeUndefined()
    await wrapper.get('.creds-open').trigger('click')
    expect(wrapper.get('[data-testid="credential-login-progress"]').exists()).toBe(true)
    await tick(); await task
  })

  it('continues a batch after a failed login and skips inactive credentials', async () => {
    const vm = await mountCredentials()
    vm.credentials.push({ email: 'next@example.com', password: 'p', mfa_secret: '' },
      { email: 'disabled@example.com', password: 'p', mfa_secret: '', disabled: true },
      { email: 'expired@example.com', password: 'p', mfa_secret: '', expires_at: 1 })
    vm.remote.config.relogin_accounts = vm.credentials.map((cred: object) => ({ ...cred }))
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValueOnce({ ...loginJob('failed'), error: 'first failed' })
      .mockResolvedValueOnce({ ...loginJob('succeeded'), email: 'next@example.com', id: 'login-2' })
    await vm.loginAllCredentials(); await flushPromises()
    expect(vi.mocked(guard.startTokenGuardLogin).mock.calls).toEqual([['user@example.com'], ['next@example.com']])
    expect(vm.loginProgress).toEqual({ total: 2, completed: 2, succeeded: 1, failed: 1 })
    expect(wrapper.get('[role="dialog"]').text()).toContain('first failed')
    expect(wrapper.get('[role="dialog"]').text()).toContain('tokenGuard.loginBatchDone')
  })

  it.each(['missing', 'wrong-id', 'wrong-email'])('stops following a %s login job', async reason => {
    const vm = await mountCredentials()
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    if (reason === 'missing') vi.mocked(guard.getTokenGuardLoginJob).mockRejectedValue({ response: { status: 404 } })
    else vi.mocked(guard.getTokenGuardLoginJob).mockResolvedValue({ ...loginJob(),
      ...(reason === 'wrong-id' ? { id: 'other-job' } : { email: 'other@example.com' }) })
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises(); await tick(); await task
    expect(vm.loginError).toBe('tokenGuard.loginJobUnavailable')
    expect(vm.credentialLoginBusy).toBe(false)
    await tick(10_000)
    expect(guard.getTokenGuardLoginJob).toHaveBeenCalledOnce()
  })

  it('stops after three consecutive login poll errors and permits a later retry', async () => {
    const vm = await mountCredentials()
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.getTokenGuardLoginJob).mockRejectedValue(new Error('network failure'))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises(); await tick(3000); await task
    expect(guard.getTokenGuardLoginJob).toHaveBeenCalledTimes(3)
    expect(vm.loginError).toBe('tokenGuard.loginPollingFailed')
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValueOnce(loginJob('succeeded'))
    await vm.loginCredential(vm.credentials[0])
    expect(vm.loginError).toBe(''); expect(vm.loginProgress.succeeded).toBe(1)
  })

  it('resets consecutive polling errors after a successful response', async () => {
    const vm = await mountCredentials()
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.getTokenGuardLoginJob).mockRejectedValueOnce(new Error('network failure'))
      .mockRejectedValueOnce(new Error('network failure')).mockResolvedValueOnce(loginJob())
      .mockRejectedValueOnce(new Error('network failure')).mockResolvedValueOnce(loginJob('succeeded'))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises(); await tick(5000); await task
    expect(vm.loginProgress.succeeded).toBe(1); expect(vm.loginError).toBe('')
  })

  it('cancels only the active login job, retains finished rows and stops the batch', async () => {
    const vm = await mountCredentials()
    vm.credentials.push({ email: 'next@example.com', password: 'p', mfa_secret: '' })
    vm.remote.config.relogin_accounts = vm.credentials.map((cred: object) => ({ ...cred }))
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.cancelTokenGuardLoginJob).mockResolvedValue(loginJob('canceled'))
    const task = vm.loginAllCredentials(); await flushPromises()
    await wrapper.get('[data-testid="cancel-credential-login"]').trigger('click'); await flushPromises(); await task
    expect(guard.cancelTokenGuardLoginJob).toHaveBeenCalledWith('login-1')
    expect(guard.startTokenGuardLogin).toHaveBeenCalledOnce()
    expect(vm.loginNotice).toBe('tokenGuard.loginCanceled')
    expect(vm.credentialLoginBusy).toBe(false)
    expect(guard.getTokenGuardLoginJob).not.toHaveBeenCalled()
  })

  it('keeps cancellation terminal when an earlier poll returns a stale running job', async () => {
    const vm = await mountCredentials()
    let resolvePoll!: (job: TokenGuardLoginJob) => void
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.getTokenGuardLoginJob).mockImplementationOnce(() => new Promise(resolve => { resolvePoll = resolve }))
    vi.mocked(guard.cancelTokenGuardLoginJob).mockResolvedValue(loginJob('canceled'))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises(); await tick()
    await vm.cancelCredentialLogin(); resolvePoll(loginJob()); await flushPromises(); await task
    expect(vm.loginResults[0].status).toBe('canceled')
    expect(vm.loginNotice).toBe('tokenGuard.loginCanceled')
  })

  it('remembers cancellation while the startup request is still pending', async () => {
    const vm = await mountCredentials()
    let resolveStart!: (job: TokenGuardLoginJob) => void
    vi.mocked(guard.startTokenGuardLogin).mockImplementationOnce(() => new Promise(resolve => { resolveStart = resolve }))
    vi.mocked(guard.cancelTokenGuardLoginJob).mockResolvedValue(loginJob('canceled'))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises()
    await vm.cancelCredentialLogin(); expect(guard.cancelTokenGuardLoginJob).not.toHaveBeenCalled()
    resolveStart(loginJob()); await flushPromises(); await task
    expect(guard.cancelTokenGuardLoginJob).toHaveBeenCalledWith('login-1')
    expect(vm.loginResults[0].status).toBe('canceled')
  })

  it('shows cancellation failure locally and continues polling the job', async () => {
    const vm = await mountCredentials()
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.getTokenGuardLoginJob).mockResolvedValueOnce(loginJob('succeeded'))
    vi.mocked(guard.cancelTokenGuardLoginJob).mockRejectedValueOnce(new Error('cancel failed'))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises()
    await vm.cancelCredentialLogin(); await flushPromises()
    expect(wrapper.get('[role="dialog"] [role="alert"]').text()).toBe('cancel failed')
    expect(vm.loginStopRequested).toBe(false)
    await tick(); await task
    expect(vm.loginProgress.succeeded).toBe(1)
  })

  it('aborts an in-flight poll after manual cancellation without treating it as login failure', async () => {
    const vm = await mountCredentials()
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.cancelTokenGuardLoginJob).mockResolvedValue(loginJob('canceled'))
    vi.mocked(guard.getTokenGuardLoginJob).mockImplementationOnce((_id, signal) => new Promise((_resolve, reject) => {
      signal?.addEventListener('abort', () => reject(new Error('aborted')), { once: true })
    }))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises(); await tick()
    await vm.cancelCredentialLogin(); await flushPromises(); await task
    expect(vm.loginError).toBe(''); expect(vm.loginProgress.failed).toBe(0)
    expect(vm.loginResults[0].status).toBe('canceled')
  })

  it('stops polling on unmount without canceling the server login', async () => {
    const vm = await mountCredentials()
    vi.mocked(guard.startTokenGuardLogin).mockResolvedValue(loginJob())
    vi.mocked(guard.getTokenGuardLoginJob).mockImplementationOnce((_id, signal) => new Promise((_resolve, reject) => {
      signal?.addEventListener('abort', () => reject(new Error('aborted')), { once: true })
    }))
    const task = vm.loginCredential(vm.credentials[0]); await flushPromises(); await tick()
    const signal = vi.mocked(guard.getTokenGuardLoginJob).mock.calls[0][1]!
    wrapper.unmount(); await flushPromises(); await task
    expect(signal.aborted).toBe(true); expect(vi.getTimerCount()).toBe(0)
    expect(guard.cancelTokenGuardLoginJob).not.toHaveBeenCalled()
  })
})
