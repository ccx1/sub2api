import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import UserBalanceModal from '../UserBalanceModal.vue'
import type { AdminUser } from '@/types'
import { setCreditDisplayAudience, setCreditDisplaySettings } from '@/utils/creditDisplay'
const mocks = vi.hoisted(() => ({ updateBalance: vi.fn(), showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { users: mocks } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => mocks }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => { vi.clearAllMocks(); vi.spyOn(console, 'error').mockImplementation(() => {}) })
afterEach(() => { vi.restoreAllMocks(); setCreditDisplaySettings(); setCreditDisplayAudience('user') })
describe('balance operation error feedback', () => {
  it('keeps the admin dollar prefix for user-only scope and reacts to global prefix/suffix changes', async () => {
    setCreditDisplayAudience('admin')
    setCreditDisplaySettings({ mode: 'diamond', scope: 'users' })
    mocks.updateBalance.mockResolvedValueOnce({})
    const wrapper = mount(UserBalanceModal, {
      props: { show: true, operation: 'add', user: { id: 1, email: 'a@example.com', balance: 5 } as AdminUser },
      global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' } } },
    })
    expect(wrapper.get('[data-testid="balance-input-prefix"]').text()).toBe('$')
    expect(wrapper.get('input[type="number"]').classes()).toContain('pl-8')
    expect(wrapper.find('[data-testid="balance-input-suffix"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('💎')
    setCreditDisplaySettings({ mode: 'diamond', scope: 'all' }); await nextTick()
    expect(wrapper.get('[data-testid="balance-input-prefix"]').text()).toBe('💎')
    expect(wrapper.get('input[type="number"]').classes()).not.toContain('pl-8')
    setCreditDisplaySettings({ mode: 'custom', scope: 'all', name: 'Stars', symbol: '★', position: 'prefix' }); await nextTick()
    expect(wrapper.get('[data-testid="balance-input-prefix"]').text()).toBe('★')
    setCreditDisplaySettings({ mode: 'custom', scope: 'all', name: 'Stars', symbol: '★', position: 'suffix' }); await nextTick()
    expect(wrapper.find('[data-testid="balance-input-prefix"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="balance-input-suffix"]').text()).toBe('★')
    await wrapper.get('input[type="number"]').setValue('0.00000002')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.updateBalance).toHaveBeenCalledWith(1, 0.00000002, 'add', '')
  })

  it('keeps eight decimal places and submits raw values with a custom suffix unit', async () => {
    setCreditDisplaySettings({ mode: 'custom', name: '能量', symbol: '⚡', position: 'suffix' })
    mocks.updateBalance.mockResolvedValueOnce({})
    const wrapper = mount(UserBalanceModal, {
      props: { show: true, operation: 'add', user: { id: 1, email: 'a@example.com', balance: 0.00000001 } as AdminUser },
      global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' } } },
    })
    expect(wrapper.text()).toContain('0.00000001 ⚡')
    expect(wrapper.text()).toContain('能量')
    await wrapper.get('input[type="number"]').setValue('0.00000002')
    expect(wrapper.text()).toContain('0.00000003 ⚡')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.updateBalance).toHaveBeenCalledWith(1, 0.00000002, 'add', '')
    expect(wrapper.emitted('success')).toHaveLength(1)
  })

  it('emits the server balance and prevents duplicate submissions while a deposit is pending', async () => {
    const committed = { id: 1, email: 'a@example.com', balance: 5.75 } as AdminUser
    let finish!: (user: AdminUser) => void
    mocks.updateBalance.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const w = mount(UserBalanceModal, { props: { show: true, operation: 'add', user: { ...committed, balance: 5 } },
      global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' } } } })
    await w.get('input[type="number"]').setValue('1')
    await w.get('form').trigger('submit')
    await w.get('form').trigger('submit')
    expect(mocks.updateBalance).toHaveBeenCalledOnce()
    finish(committed)
    await flushPromises()
    expect(w.emitted('success')).toEqual([[committed]])
    expect(w.emitted('close')).toHaveLength(1)
  })
  it.each([
    [{ message: 'User balance changed; retry' }, 'User balance changed; retry'],
    [{ response: { data: { detail: 'Legacy detail' } } }, 'Legacy detail'],
    [{}, 'common.error'],
  ])('shows the available API error and keeps the dialog open', async (error, message) => {
    mocks.updateBalance.mockRejectedValueOnce(error)
    const w = mount(UserBalanceModal, { props: { show: true, operation: 'add', user: { id: 1, email: 'a@example.com', balance: 5 } as AdminUser },
      global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' } } } })
    await w.get('input[type="number"]').setValue('1')
    await w.get('form').trigger('submit'); await flushPromises()
    expect(mocks.showError).toHaveBeenCalledWith(message)
    expect(w.emitted('success')).toBeUndefined(); expect(w.emitted('close')).toBeUndefined()
    expect(w.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
  })
})
