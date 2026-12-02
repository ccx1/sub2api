import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import LotteryView from '@/views/admin/LotteryView.vue'
import { cloneConfig, validateConfig } from '../form'
import type { Config } from '@/features/lottery/types'

const mocks = vi.hoisted(() => ({ getConfig: vi.fn(), saveConfig: vi.fn(), groups: vi.fn(), error: vi.fn(), success: vi.fn() }))
vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: mocks.error, showSuccess: mocks.success }) }))
vi.mock('@/api/admin/lottery', () => ({ default: { getConfig: mocks.getConfig, saveConfig: mocks.saveConfig } }))
vi.mock('@/api/admin/groups', () => ({ default: { getAll: mocks.groups } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('../PrizePanel.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../FragmentEditor.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../GrantPanel.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../RecordPanel.vue', () => ({ default: { template: '<div />' } }))
enableAutoUnmount(afterEach)

function config(): Config {
  return { version: 9, enabled: true, title: 'Lucky draw', starts_at: null, ends_at: null,
    recharge_basis: 'lifetime', threshold_cny: 50, rules: '', rules_locked: true,
    fragment_rule: { version: 4, enabled: false, required: 10, balance: 1 },
    prizes: [{ id: 'none', name: 'No prize', type: 'none', amount: 0, group_id: null, group_name: '',
      days: 0, fragment_count: 0, description: '', probability: 100, stock: null, enabled: true, display_only: false }] }
}
const render = () => mount(LotteryView, { global: { stubs: { BaseDialog: true } } })
const rules = () => ({ enabled: true, required_invitees: 3, reward_chances: 5, min_recharge_cny: 10.01 })

beforeEach(() => {
  vi.clearAllMocks()
  mocks.getConfig.mockResolvedValue(config())
  mocks.groups.mockResolvedValue([])
  mocks.saveConfig.mockImplementation(async value => ({ ...value, version: value.version + 1 }))
})

describe('lottery invitation reward configuration', () => {
  it('hydrates missing legacy settings without enabling rewards or changing the source', async () => {
    const original = config(), cloned = cloneConfig(original)
    expect(cloned.invitation).toEqual({ enabled: false, required_invitees: 1, reward_chances: 1, min_recharge_cny: 1 })
    expect(original.invitation).toBeUndefined()
    const wrapper = render(); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="invitation-enabled"]').element.checked).toBe(false)
    for (const field of ['required', 'reward', 'min-recharge']) {
      expect(wrapper.get<HTMLInputElement>(`[data-testid="invitation-${field}"]`).element.value).toBe('1')
    }
    expect(wrapper.text()).not.toContain('lottery.admin.unsaved')
  })

  it('edits, saves and reloads all invitation settings after activity qualification is locked', async () => {
    const wrapper = render(); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="activity-threshold"]').element.disabled).toBe(true)
    for (const field of ['enabled', 'required', 'reward', 'min-recharge']) {
      expect(wrapper.get<HTMLInputElement>(`[data-testid="invitation-${field}"]`).element.disabled).toBe(false)
    }
    await wrapper.get('[data-testid="invitation-enabled"]').setValue(true)
    await wrapper.get('[data-testid="invitation-required"]').setValue(3)
    await wrapper.get('[data-testid="invitation-reward"]').setValue(5)
    await wrapper.get('[data-testid="invitation-min-recharge"]').setValue(10.01)
    await wrapper.get('[data-testid="tab-prizes"]').trigger('click')
    await wrapper.get('[data-testid="tab-activity"]').trigger('click')
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    const saved = mocks.saveConfig.mock.calls[0][0]
    expect(saved.invitation).toEqual(rules())
    expect(saved.threshold_cny).toBe(50)
    expect(saved.rules_locked).toBe(true)
    mocks.getConfig.mockResolvedValue({ ...saved, version: 10 })
    await wrapper.get('[data-testid="reload-config"]').trigger('click'); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="invitation-required"]').element.value).toBe('3')
    expect(wrapper.get<HTMLInputElement>('[data-testid="invitation-reward"]').element.value).toBe('5')
    expect(wrapper.get<HTMLInputElement>('[data-testid="invitation-min-recharge"]').element.value).toBe('10.01')
    expect(wrapper.get<HTMLInputElement>('[data-testid="invitation-enabled"]').element.checked).toBe(true)
  })
  it('preserves and saves the real zero-valued legacy response without blocking unrelated edits', async () => {
    const legacy = { enabled: false, required_invitees: 0, reward_chances: 0, min_recharge_cny: 0 }
    mocks.getConfig.mockResolvedValue({ ...config(), invitation: legacy })
    expect(cloneConfig({ ...config(), invitation: legacy }).invitation).toEqual(legacy)
    expect(validateConfig({ ...config(), invitation: legacy })).toBe('')
    const wrapper = render(); await flushPromises()
    for (const field of ['required', 'reward', 'min-recharge']) {
      expect(wrapper.get<HTMLInputElement>(`[data-testid="invitation-${field}"]`).element.value).toBe('0')
    }
    await wrapper.get('[data-testid="activity-title"]').setValue('Unrelated title change')
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig).toHaveBeenCalledOnce()
    expect(mocks.saveConfig.mock.calls[0][0]).toMatchObject({ title: 'Unrelated title change', invitation: legacy })
    await wrapper.get('[data-testid="invitation-enabled"]').setValue(true)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig).toHaveBeenCalledOnce()
    expect(wrapper.get('[data-testid="config-error"]').text()).toBe('lottery.admin.errors.invitationInvalid')
  })

  it('preserves failed-save drafts and retains reward settings when disabled', async () => {
    mocks.getConfig.mockResolvedValue({ ...config(), invitation: rules() })
    mocks.saveConfig.mockRejectedValueOnce(new Error('save failed'))
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="invitation-reward"]').setValue(7)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="invitation-reward"]').element.value).toBe('7')
    expect(wrapper.get<HTMLInputElement>('[data-testid="invitation-enabled"]').element.checked).toBe(true)
    await wrapper.get('[data-testid="invitation-enabled"]').setValue(false)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig.mock.calls[1][0].invitation).toEqual({ ...rules(), enabled: false, reward_chances: 7 })
  })

  it.each(['required_invitees', 'reward_chances'] as const)('requires bounded whole numbers for %s and permits disabled legacy zero', field => {
    for (const value of [-1, 1.5, 10001, NaN, Infinity]) {
      expect(validateConfig({ ...config(), invitation: { ...rules(), enabled: false, [field]: value } })).toBe('invitationInvalid')
    }
    for (const value of [1, 10000]) {
      expect(validateConfig({ ...config(), invitation: { ...rules(), [field]: value } })).toBe('')
    }
    expect(validateConfig({ ...config(), invitation: { ...rules(), enabled: false, [field]: 0 } })).toBe('')
    expect(validateConfig({ ...config(), invitation: { ...rules(), enabled: true, [field]: 0 } })).toBe('invitationInvalid')
  })

  it.each([0, -1, 0.001, 0.000000001, 1e12 + 0.01, NaN, Infinity])('rejects invalid minimum qualifying recharge %s', minimum => {
    expect(validateConfig({ ...config(), invitation: { ...rules(), min_recharge_cny: minimum } })).toBe('invitationInvalid')
  })

  it.each([0.01, 10.01, 1e12])('accepts exact CNY minimum %s', minimum => {
    expect(validateConfig({ ...config(), invitation: { ...rules(), min_recharge_cny: minimum } })).toBe('')
  })
  it('accepts a disabled zero minimum while still rejecting negative or excessive precision', () => {
    expect(validateConfig({ ...config(), invitation: { ...rules(), enabled: false, min_recharge_cny: 0 } })).toBe('')
    for (const minimum of [-1, .001, .000000001]) {
      expect(validateConfig({ ...config(), invitation: { ...rules(), enabled: false, min_recharge_cny: minimum } })).toBe('invitationInvalid')
    }
  })

  it('blocks invalid edits before issuing a save request', async () => {
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="invitation-enabled"]').setValue(true)
    await wrapper.get('[data-testid="invitation-min-recharge"]').setValue(0.001)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="config-error"]').text()).toBe('lottery.admin.errors.invitationInvalid')
  })
})
