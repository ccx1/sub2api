import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import LotteryView from '@/views/admin/LotteryView.vue'
import LotteryResultDialog from '@/components/lottery/LotteryResultDialog.vue'
import LotteryHistoryDialog from '@/components/lottery/LotteryHistoryDialog.vue'
import { cloneConfig, validateConfig } from '../form'
import type { Config, DrawBatch, DrawRecord, GuaranteeConfig, Prize } from '@/features/lottery/types'

const mocks = vi.hoisted(() => ({ getConfig: vi.fn(), saveConfig: vi.fn(), groups: vi.fn(), records: vi.fn(), error: vi.fn(), success: vi.fn() }))
vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: mocks.error, showSuccess: mocks.success }) }))
vi.mock('@/api/admin/lottery', () => ({ default: { getConfig: mocks.getConfig, saveConfig: mocks.saveConfig } }))
vi.mock('@/api/lottery', () => ({ default: { getRecords: mocks.records } }))
vi.mock('@/api/admin/groups', () => ({ default: { getAll: mocks.groups } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('../PrizePanel.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../FragmentEditor.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../GrantPanel.vue', () => ({ default: { template: '<div />' } }))
vi.mock('../RecordPanel.vue', () => ({ default: { template: '<div />' } }))
enableAutoUnmount(afterEach)

function config(): Config {
  const base: Prize = { id: 'none', name: 'No prize', type: 'none', amount: 0, group_id: null, group_name: '',
    days: 0, fragment_count: 0, description: '', probability: 100, stock: null, enabled: true, display_only: false }
  return { version: 9, enabled: true, title: 'Lucky draw', starts_at: null, ends_at: null,
    recharge_basis: 'lifetime', threshold_cny: 50, rules: '', rules_locked: true,
    fragment_rule: { version: 4, enabled: false, required: 10, balance: 1 }, prizes: [base,
      { ...base, id: 'cash', name: 'Hidden cash', type: 'balance', amount: 1, probability: 0, hide_from_pool: true },
      { ...base, id: 'gift', name: 'Gift', type: 'custom', description: 'Contact admin', probability: 0 },
      { ...base, id: 'display', name: 'Display', type: 'balance', amount: 2, probability: 0, display_only: true },
      { ...base, id: 'disabled', name: 'Disabled', type: 'balance', amount: 3, probability: 0, enabled: false }] }
}
const rule = (): GuaranteeConfig => ({ enabled: true, mode: 'interval', threshold: 50, prize_ids: ['cash'] })
const render = () => mount(LotteryView, { global: { stubs: { BaseDialog: true } } })
beforeEach(() => {
  vi.clearAllMocks()
  mocks.getConfig.mockResolvedValue(config())
  mocks.groups.mockResolvedValue([])
  mocks.saveConfig.mockImplementation(async value => ({ ...value, version: value.version + 1 }))
})

describe('lottery guarantee configuration', () => {
  it('keeps old settings disabled without mutating the input or marking a freshly loaded form dirty', async () => {
    const original = config()
    expect(cloneConfig(original).guarantee).toEqual({ enabled: false, mode: 'interval', threshold: 50, prize_ids: [] })
    expect(original.guarantee).toBeUndefined()
    const wrapper = render(); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="guarantee-enabled"]').element.checked).toBe(false)
    expect(wrapper.text()).not.toContain('lottery.admin.unsaved')
    expect(wrapper.find('[data-testid="guarantee-prize-cash"]').exists()).toBe(true)
    for (const id of ['none', 'display', 'disabled']) expect(wrapper.find(`[data-testid="guarantee-prize-${id}"]`).exists()).toBe(false)
  })

  it.each(['interval', 'miss'] as const)('edits and saves %s with hidden and zero-probability prizes while retaining the locked qualification rules', async mode => {
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="guarantee-enabled"]').setValue(true)
    await wrapper.get('[data-testid="guarantee-mode"]').setValue(mode)
    await wrapper.get('[data-testid="guarantee-threshold"]').setValue(15)
    await wrapper.get('[data-testid="guarantee-prize-cash"]').setValue(true)
    await wrapper.get('[data-testid="guarantee-prize-gift"]').setValue(true)
    await wrapper.get('[data-testid="tab-prizes"]').trigger('click')
    await wrapper.get('[data-testid="tab-activity"]').trigger('click')
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    const saved = mocks.saveConfig.mock.calls[0][0]
    expect(saved.guarantee).toEqual({ enabled: true, mode, threshold: 15, prize_ids: ['cash', 'gift'] })
    expect(saved).toMatchObject({ threshold_cny: 50, rules_locked: true })
    mocks.getConfig.mockResolvedValue(saved)
    await wrapper.get('[data-testid="reload-config"]').trigger('click'); await flushPromises()
    expect(wrapper.get<HTMLSelectElement>('[data-testid="guarantee-mode"]').element.value).toBe(mode)
    expect(wrapper.get<HTMLInputElement>('[data-testid="guarantee-prize-cash"]').element.checked).toBe(true)
  })

  it('keeps failed-save drafts and preserves configuration when disabled', async () => {
    mocks.getConfig.mockResolvedValue({ ...config(), guarantee: rule() })
    mocks.saveConfig.mockRejectedValueOnce(new Error('save failed'))
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="guarantee-threshold"]').setValue(20)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(wrapper.get<HTMLInputElement>('[data-testid="guarantee-threshold"]').element.value).toBe('20')
    await wrapper.get('[data-testid="guarantee-enabled"]').setValue(false)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig.mock.calls[1][0].guarantee).toEqual({ ...rule(), enabled: false, threshold: 20 })
  })

  it.each([0, -1, .5, 1000001, NaN, Infinity])('rejects enabled invalid thresholds %s', threshold => {
    expect(validateConfig({ ...config(), guarantee: { ...rule(), threshold } })).toBe('guaranteeInvalid')
  })
  it.each([[], ['cash', 'cash'], ['none'], ['display'], ['disabled'], ['removed']])('rejects invalid selected prizes %s', prize_ids => {
    expect(validateConfig({ ...config(), guarantee: { ...rule(), prize_ids } })).toBe('guaranteePrizesInvalid')
  })
  it('accepts both threshold bounds and retains disabled stale selections without blocking unrelated changes', () => {
    for (const threshold of [1, 1e6]) expect(validateConfig({ ...config(), guarantee: { ...rule(), threshold } })).toBe('')
    expect(validateConfig({ ...config(), guarantee: { ...rule(), enabled: false, prize_ids: ['removed'] } })).toBe('')
  })
  it('blocks stale references before saving and lets the admin remove the unavailable selection', async () => {
    mocks.getConfig.mockResolvedValue({ ...config(), guarantee: { ...rule(), prize_ids: ['removed', 'disabled'] } })
    const wrapper = render(); await flushPromises()
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="config-error"]').text()).toBe('lottery.admin.errors.guaranteePrizesInvalid')
    await wrapper.get('[data-testid="guarantee-prize-removed"]').setValue(false)
    await wrapper.get('[data-testid="guarantee-prize-disabled"]').setValue(false)
    await wrapper.get('[data-testid="guarantee-prize-cash"]').setValue(true)
    await wrapper.get('[data-testid="save-config"]').trigger('click'); await flushPromises()
    expect(mocks.saveConfig.mock.calls[0][0].guarantee.prize_ids).toEqual(['cash'])
  })
})

describe('guaranteed result markers', () => {
  const record = { id: 7, drawn_at: '2026-11-29T00:00:00Z', prize: { id: 'cash', name: 'Cash', type: 'balance', guarantee_mode: 'miss' }, status: 'fulfilled' } as DrawRecord
  const BaseDialog = { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }
  it('marks only guaranteed results without changing the batch count or repeat action', () => {
    const wrapper = mount(LotteryResultDialog, { props: { show: true, batch: { count: 1, results: [record] } as DrawBatch, canRepeat: true }, global: { stubs: { BaseDialog } } })
    expect(wrapper.get('[data-testid="guaranteed-result"]').text()).toBe('lottery.user.guaranteed')
    expect(wrapper.get('[data-test="lottery-repeat"]').text()).toBe('lottery.user.again')
  })
  it('preserves the marker when viewing history', async () => {
    mocks.records.mockResolvedValue({ items: [record], total: 1, page: 1 })
    const wrapper = mount(LotteryHistoryDialog, { props: { show: false, refreshToken: '' }, global: { stubs: { BaseDialog, Pagination: true } } })
    await wrapper.setProps({ show: true }); await flushPromises()
    expect(wrapper.get('[data-testid="guaranteed-history"]').text()).toBe('lottery.user.guaranteed')
    expect(mocks.records).toHaveBeenCalledWith({ page: 1, page_size: 20, wins_only: false })
  })
})
