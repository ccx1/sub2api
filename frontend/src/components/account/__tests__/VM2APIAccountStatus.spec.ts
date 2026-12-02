import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { baseCompile } from '@intlify/message-compiler'
import VM2APIAccountStatus from '../VM2APIAccountStatus.vue'
import zh from '@/i18n/locales/zh/vm2api'
import en from '@/i18n/locales/en/vm2api'
import type { VM2APIStatus } from '@/api/admin/vm2api'

const { status, reconcile } = vi.hoisted(() => ({ status: vi.fn(), reconcile: vi.fn() }))
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: { status, reconcile } }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => `date:${value}` }))
enableAutoUnmount(afterEach)

function compileMessages(messages: Record<string, unknown>): Record<string, unknown> {
  return Object.fromEntries(Object.entries(messages).map(([key, value]) => [key,
    typeof value === 'string' ? new Function(`return ${baseCompile(value, { mode: 'arrow' }).code}`)()
      : compileMessages(value as Record<string, unknown>)
  ]))
}
const messages = {
  zh: { vm2api: compileMessages(zh), common: compileMessages({ loading: '加载中' }) },
  en: { vm2api: compileMessages(en), common: compileMessages({ loading: 'Loading' }) }
}
const render = (locale = 'zh') => mount(VM2APIAccountStatus, {
  props: { accountId: 7 },
  global: { plugins: [createI18n({ legacy: false, locale, messages })] }
})
const rateLimited = (): VM2APIStatus => ({
  vm_id: 'vm-7', observed_state: 'ready', sync_status: 'retrying', attempts: 2,
  last_error: 'vm2api 管理接口返回 HTTP 429', last_sync_at: '2026-10-13T08:00:00Z',
  sync_error: { code: 'rate_limited', stage: 'inspect_vm', message: 'Management API throttled', http_status: 429,
    occurred_at: '2026-10-13T08:01:00Z', next_retry_at: '2026-10-13T08:02:00Z', retryable: true }
})
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (cause: unknown) => void
  const promise = new Promise<T>((accept, fail) => { resolve = accept; reject = fail })
  return { promise, resolve, reject }
}

describe('VM account synchronization status', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    status.mockResolvedValue({ observed_state: 'ready', sync_status: 'ok' })
    reconcile.mockResolvedValue({ queued: true })
  })
  it('shows CPS type and remote account UUID while keeping the stable binding ID private', async () => {
    status.mockResolvedValue({ provider: 'cps', vm_id: 'stable-binding-id', remote_account_id: 'remote-account-uuid', observed_state: 'ready', sync_status: 'ok' })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="hosting-status-provider"]').text()).toBe('CPS（codex-proxy-rs）')
    expect(wrapper.get('[data-testid="hosting-resource-id"]').text()).toBe('remote-account-uuid')
    expect(wrapper.text()).not.toContain('stable-binding-id')
    expect(wrapper.text()).toContain('外部托管状态')
  })
  it('translates the CPS confirmation state without describing its account as a VM', async () => {
    status.mockResolvedValue({ provider: 'cps', sync_status: 'retrying', sync_error: { code: 'sync_pending', stage: 'inspect_vm', message: 'Awaiting confirmation', retryable: true } })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-sync-reason"]').text()).toContain('检查 CPS 账号')
    expect(wrapper.get('[data-testid="vm-error-code"]').text()).toContain('远端变更待确认')
  })

  it.each([
    ['zh', '已就绪', '暂时受阻，等待重试', '检查 VM', '管理接口限流'],
    ['en', 'Ready', 'Temporarily blocked, awaiting retry', 'Inspect VM', 'Management API rate limited']
  ])('keeps a ready account separate from a temporary 429 and translates the diagnostics (%s)', async (locale, ready, retrying, step, code) => {
    status.mockResolvedValue(rateLimited())
    const wrapper = render(locale)
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-observed-state"]').text()).toBe(ready)
    expect(wrapper.get('[data-testid="vm-sync-state"]').text()).toBe(retrying)
    expect(wrapper.get('[data-testid="vm-sync-state"]').classes()).toContain('badge-warning')
    const reason = wrapper.get('[data-testid="vm-sync-reason"]')
    expect(reason.classes()).toContain('text-amber-700')
    expect(reason.text()).toContain(step)
    expect(reason.text()).toContain(code)
    expect(reason.text()).toContain('HTTP 429')
    expect(reason.text()).toContain('Management API throttled')
    expect(reason.text()).toContain('date:2026-10-13T08:01:00Z')
    expect(wrapper.get('[data-testid="vm-next-retry"]').text()).toContain('date:2026-10-13T08:02:00Z')
    expect(wrapper.text()).toContain('date:2026-10-13T08:00:00Z')
  })

  it('marks a recovered failure as history and hides stale retry metadata', async () => {
    status.mockResolvedValue({ ...rateLimited(), sync_status: 'ok' })
    const wrapper = render()
    await flushPromises()
    const reason = wrapper.get('[data-testid="vm-sync-reason"]')
    expect(reason.text()).toContain('历史原因（已恢复）')
    expect(reason.classes()).toContain('text-gray-500')
    expect(reason.attributes('role')).toBe('status')
    expect(wrapper.find('[data-testid="vm-next-retry"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('连续失败次数')
  })

  it('shows a permanent failure with an actionable synchronization state', async () => {
    status.mockResolvedValue({ observed_state: 'error', sync_status: 'blocked',
      sync_error: { code: 'unauthorized', stage: 'validate_tenant', message: 'Key denied', http_status: 401, retryable: false } })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-observed-state"]').text()).toBe('未就绪，需要处理')
    expect(wrapper.get('[data-testid="vm-sync-state"]').text()).toBe('同步受阻，需要处理')
    expect(wrapper.get('[data-testid="vm-sync-reason"]').classes()).toContain('text-red-600')
    expect(wrapper.text()).toContain('管理密钥验证失败')
  })

  it('keeps recovered history distinct while a new synchronization is pending', async () => {
    const previous = rateLimited()
    status.mockResolvedValue({ ...previous, observed_state: 'pending', sync_status: 'pending',
      sync_error: { ...previous.sync_error!, recovered: true } })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-sync-state"]').text()).toBe('等待同步')
    expect(wrapper.get('[data-testid="vm-sync-reason"]').text()).toContain('历史原因（已恢复）')
    expect(wrapper.find('[data-testid="vm-next-retry"]').exists()).toBe(false)
  })

  it('keeps legacy errors readable and renders missing bindings as awaiting synchronization', async () => {
    status.mockResolvedValueOnce({ observed_state: 'error', last_error: 'Legacy error detail' }).mockResolvedValueOnce(null)
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-sync-reason"]').text()).toContain('Legacy error detail')
    await wrapper.get('[data-testid="vm-status-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-sync-state"]').text()).toBe('等待同步')
    expect(wrapper.find('[data-testid="vm-sync-reason"]').exists()).toBe(false)
  })

  it('displays unknown states, stages and codes without printing translation keys', async () => {
    status.mockResolvedValue({ observed_state: 'warming', sync_status: 'retrying',
      sync_error: { code: 'custom_code', stage: 'custom_step', message: 'Custom failure', retryable: true } })
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-observed-state"]').text()).toBe('warming')
    expect(wrapper.text()).toContain('custom_code')
    expect(wrapper.text()).toContain('custom_step')
    expect(wrapper.text()).not.toContain('vm2api.syncStages')
  })

  it('shows refresh and reconciliation request errors independently of the previous failure', async () => {
    status.mockResolvedValueOnce(rateLimited()).mockRejectedValueOnce(new Error('Status unavailable'))
    reconcile.mockRejectedValueOnce(new Error('Queue unavailable'))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid="vm-status-refresh"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="vm-status-reconcile"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-sync-reason"]').text()).toContain('Management API throttled')
    expect(wrapper.get('[data-testid="vm-status-load-error"]').text()).toContain('Status unavailable')
    expect(wrapper.get('[data-testid="vm-status-queue-error"]').text()).toContain('Queue unavailable')
  })

  it('queues reconciliation once and provides a pending hint without claiming synchronization succeeded', async () => {
    const request = deferred<{ queued: boolean }>()
    reconcile.mockReturnValueOnce(request.promise)
    const wrapper = render()
    await flushPromises()
    const button = wrapper.get('[data-testid="vm-status-reconcile"]')
    await button.trigger('click')
    await button.trigger('click')
    expect(reconcile).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-testid="vm-status-refresh"]').attributes('disabled')).toBeDefined()
    request.resolve({ queued: true })
    await flushPromises()
    expect(wrapper.get('[data-testid="vm-status-queued"]').text()).toContain('同步已排队')
    expect(wrapper.get('[data-testid="vm-sync-state"]').text()).toBe('等待同步')
    expect(wrapper.get('[data-testid="vm-observed-state"]').text()).toBe('已就绪')
    expect(status).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-testid="vm-status-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="vm-status-queued"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="vm-sync-state"]').text()).toBe('同步正常')
  })

  it('discards a late status response when the selected account changes', async () => {
    const previous = deferred<VM2APIStatus>()
    status.mockReturnValueOnce(previous.promise).mockResolvedValueOnce({ vm_id: 'vm-8', observed_state: 'stopped', sync_status: 'ok' })
    const wrapper = render()
    await wrapper.setProps({ accountId: 8 })
    await flushPromises()
    previous.resolve(rateLimited())
    await flushPromises()
    expect(status).toHaveBeenNthCalledWith(2, 8)
    expect(wrapper.text()).toContain('vm-8')
    expect(wrapper.text()).not.toContain('vm-7')
    expect(wrapper.find('[data-testid="vm-sync-reason"]').exists()).toBe(false)
  })

  it('discards a previous account reconciliation error and unlocks the new account', async () => {
    const previous = deferred<{ queued: boolean }>()
    reconcile.mockReturnValueOnce(previous.promise)
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid="vm-status-reconcile"]').trigger('click')
    await wrapper.setProps({ accountId: 8 })
    await flushPromises()
    previous.reject(new Error('Old account error'))
    await flushPromises()
    expect(wrapper.find('[data-testid="vm-status-queue-error"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="vm-status-refresh"]').attributes('disabled')).toBeUndefined()
  })
})
