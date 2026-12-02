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

beforeEach(() => {
  vi.clearAllMocks()
  mocks.getConfig.mockResolvedValue(config())
  mocks.groups.mockResolvedValue([])
  mocks.saveConfig.mockImplementation(async value => ({ ...value, version: value.version + 1 }))
})

describe('lottery balance purchase configuration', () => {
  it('defaults legacy settings to disabled without mutating the source configuration', async () => {
    const original = config(), cloned = cloneConfig(original)
    expect(cloned.balance_purchase).toMatchObject({ enabled: false, unit_price: 0 })
    expect(cloned.balance_purchase?.options?.map(option => option.count)).toEqual([1, 5, 10, 20, 50, 100])
    expect(cloned.balance_purchase?.options?.every(option => option.cost === 0)).toBe(true)
    expect(original.balance_purchase).toBeUndefined()
    expect(validateConfig(cloned)).toBe('')
    const wrapper = render(); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="purchase-enabled"]').element.checked).toBe(false)
    expect(wrapper.findAll('[data-testid^="purchase-option-"]')).toHaveLength(6)
    expect(wrapper.text()).not.toContain('lottery.admin.unsaved')
  })

  it('saves custom counts and USD total prices while qualification rules are locked, then reloads them', async () => {
    mocks.getConfig.mockResolvedValue({ ...config(), balance_purchase: { enabled: true, unit_price: 0.1 } })
    const wrapper = render(); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="activity-threshold"]').element.disabled).toBe(true)
    expect(wrapper.get<HTMLInputElement>('[data-testid="purchase-cost-legacy-1"]').element.disabled).toBe(false)
    expect(wrapper.get<HTMLInputElement>('[data-testid="purchase-cost-legacy-50"]').element.value).toBe('5')
    await wrapper.get('[data-testid="purchase-count-legacy-1"]').setValue(3)
    await wrapper.get('[data-testid="purchase-cost-legacy-1"]').setValue(0.12345678)
    await wrapper.get('[data-testid="purchase-remove-legacy-5"]').trigger('click')
    await wrapper.get('[data-testid="purchase-add"]').trigger('click')
    const newRow = wrapper.findAll('[data-testid^="purchase-option-"]').at(-1)!
    const newId = newRow.attributes('data-testid').replace('purchase-option-', '')
    await wrapper.get(`[data-testid="purchase-count-${newId}"]`).setValue(250)
    await wrapper.get(`[data-testid="purchase-cost-${newId}"]`).setValue(19.99)
    await wrapper.get('[data-testid="tab-prizes"]').trigger('click')
    await wrapper.get('[data-testid="tab-activity"]').trigger('click')
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    const payload = mocks.saveConfig.mock.calls[0][0]
    expect(payload.balance_purchase).toMatchObject({ enabled: true, unit_price: 0.1 })
    expect(payload.balance_purchase.options[0]).toEqual({ id: 'legacy-1', count: 3, cost: 0.12345678 })
    expect(payload.balance_purchase.options.at(-1)).toEqual({ id: newId, count: 250, cost: 19.99 })
    expect(payload.balance_purchase.options.some((option: { id: string }) => option.id === 'legacy-5')).toBe(false)
    expect(payload.threshold_cny).toBe(50)
    expect(wrapper.get<HTMLInputElement>('[data-testid="purchase-enabled"]').element.checked).toBe(true)
    expect(wrapper.get<HTMLInputElement>('[data-testid="purchase-cost-legacy-1"]').element.value).toBe('0.12345678')
    mocks.getConfig.mockResolvedValue({ ...payload, version: 10 })
    await wrapper.get('[data-testid="reload-config"]').trigger('click'); await flushPromises()
    expect(mocks.getConfig).toHaveBeenCalledTimes(2)
    expect(wrapper.get<HTMLInputElement>(`[data-testid="purchase-count-${newId}"]`).element.value).toBe('250')
  })

  it.each([0, -1, 0.000000001, 10000000001])('rejects enabled option total price %s before sending a request', async price => {
    mocks.getConfig.mockResolvedValue({ ...config(), balance_purchase: { enabled: true, unit_price: 0,
      options: [{ id: 'custom', count: 3, cost: 1 }] } })
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="purchase-cost-custom"]').setValue(price)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="config-error"]').text()).toBe('lottery.admin.errors.purchaseOptionsInvalid')
  })

  it('preserves edits after a failed save and can disable purchase without changing options', async () => {
    mocks.getConfig.mockResolvedValue({ ...config(), balance_purchase: { enabled: true, unit_price: 0,
      options: [{ id: 'custom', count: 3, cost: 1 }] } })
    mocks.saveConfig.mockRejectedValueOnce(new Error('Save failed'))
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="purchase-enabled"]').setValue(true)
    await wrapper.get('[data-testid="purchase-cost-custom"]').setValue(1.25)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="purchase-cost-custom"]').element.value).toBe('1.25')
    expect(wrapper.get<HTMLInputElement>('[data-testid="purchase-enabled"]').element.checked).toBe(true)
    await wrapper.get('[data-testid="purchase-enabled"]').setValue(false)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig.mock.calls[1][0].balance_purchase).toEqual({ enabled: false, unit_price: 0,
      options: [{ id: 'custom', count: 3, cost: 1.25 }] })
  })

  it('preserves intentionally empty options and refuses enabling them until an option is added', async () => {
    mocks.getConfig.mockResolvedValue({ ...config(), balance_purchase: { enabled: false, unit_price: 2, options: [] } })
    const wrapper = render(); await flushPromises()
    expect(wrapper.findAll('[data-testid^="purchase-option-"]')).toHaveLength(0)
    expect(wrapper.find('[data-testid="purchase-empty"]').exists()).toBe(true)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig.mock.calls[0][0].balance_purchase.options).toEqual([])
    mocks.saveConfig.mockClear()
    await wrapper.get('[data-testid="purchase-enabled"]').setValue(true)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="config-error"]').text()).toBe('lottery.admin.errors.purchaseOptionsInvalid')
  })

  it('permits repeated counts with different option IDs and prices', () => {
    const value = { ...config(), balance_purchase: { enabled: true, unit_price: 0,
      options: [{ id: 'normal', count: 5, cost: 1 }, { id: 'special', count: 5, cost: 0.9 }] } }
    expect(validateConfig(value)).toBe('')
    value.balance_purchase.options[1].id = 'normal'
    expect(validateConfig(value)).toBe('purchaseOptionsInvalid')
  })

  it.each([0, -1, 1.5, 10001, NaN])('rejects option count %s', count => {
    expect(validateConfig({ ...config(), balance_purchase: { enabled: true, unit_price: 0,
      options: [{ id: 'custom', count, cost: 1 }] } })).toBe('purchaseOptionsInvalid')
  })

  it.each([NaN, Infinity, -1, 0.000000001, 10000000001])('rejects invalid disabled option price %s', cost => {
    expect(validateConfig({ ...config(), balance_purchase: { enabled: false, unit_price: 0,
      options: [{ id: 'custom', count: 1, cost }] } })).toBe('purchaseOptionsInvalid')
  })

  it('accepts eight decimal prices and valid boundaries while limiting the list to 100 options', async () => {
    const options = Array.from({ length: 100 }, (_, index) => ({ id: `option-${index}`, count: 10000, cost: 0.00000001 }))
    const value = { ...config(), balance_purchase: { enabled: true, unit_price: 0, options } }
    expect(validateConfig(value)).toBe('')
    mocks.getConfig.mockResolvedValue(value)
    const wrapper = render(); await flushPromises()
    expect(wrapper.get<HTMLButtonElement>('[data-testid="purchase-add"]').element.disabled).toBe(true)
    options.push({ id: 'overflow', count: 1, cost: 1 })
    expect(validateConfig(value)).toBe('purchaseOptionsInvalid')
    expect(validateConfig({ ...config(), balance_purchase: { enabled: false, unit_price: 0,
      options: [{ id: 'draft', count: 1, cost: 0 }] } })).toBe('')
  })
})
