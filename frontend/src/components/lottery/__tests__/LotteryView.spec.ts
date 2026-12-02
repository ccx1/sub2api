import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import LotteryView from '@/views/user/LotteryView.vue'
import LotteryHistoryDialog from '../LotteryHistoryDialog.vue'
import LotteryExchangeDialog from '../LotteryExchangeDialog.vue'
import LotteryExchangeHistory from '../LotteryExchangeHistory.vue'
import LotteryPrizeGrid from '../LotteryPrizeGrid.vue'
import LotteryPrizeCarousel from '../LotteryPrizeCarousel.vue'
import LotteryResultDialog from '../LotteryResultDialog.vue'
import LotteryPurchaseDialog from '../LotteryPurchaseDialog.vue'
import LotteryInvitationPanel from '../LotteryInvitationPanel.vue'
import type { DrawBatch, UserState } from '@/features/lottery/types'

const { api, play, refreshUser, showSuccess, user } = vi.hoisted(() => ({
  api: { getCurrent: vi.fn(), draw: vi.fn(), getWinners: vi.fn(), getRecords: vi.fn(), getExchanges: vi.fn(), exchange: vi.fn(), purchaseChances: vi.fn() },
  play: vi.fn(), refreshUser: vi.fn(), showSuccess: vi.fn(), user: { id: 9, balance: 100 }
}))
vi.mock('@/api/lottery', () => ({ default: api, createLotteryRequestKey: () => crypto.randomUUID() }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user, refreshUser }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess }) }))
vi.mock('vue-i18n', async importOriginal => ({ ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => params ? `${key} ${JSON.stringify(params)}` : key }) }))
vi.mock('../LotteryMachine.vue', () => ({ default: {
  template: '<div data-test="machine" />', setup(_: unknown, { expose }: { expose: (api: object) => void }) { expose({ play }) }
} }))
vi.mock('../LotteryTicker.vue', () => ({ default: { props: ['suspended'], template: '<div data-test="ticker" :data-paused="suspended" />' } }))
enableAutoUnmount(afterEach)
const state = (available = 12, fragments = 20): UserState => ({
  config: { version: 1, enabled: true, title: 'Lucky', starts_at: null, ends_at: null, recharge_basis: 'lifetime',
    threshold_cny: 50, rules: 'Rules', fragment_rule: { version: 7, enabled: true, required: 20, balance: 1 }, prizes: [] },
  account: { effective_recharge_cny: 1280, earned_chances: 25, granted_chances: 0, used_chances: 25 - available,
    available_chances: available, recharge_progress_cny: 30, next_chance_cny: 20, fragments, exchanged_balance: 0, pending_recharge_orders: 0 },
  server_time: '2026-11-27T00:00:00Z'
})
const result = (count: 1 | 10): DrawBatch => ({ id: `server-batch-${count}`, count, replayed: false, account: state(12 - count).account,
  results: Array.from({ length: count }, (_, index) => ({ id: 101 + index, batch_id: `server-batch-${count}`, masked_account: 'u***@***.com',
    drawn_at: '2026-11-27T00:00:00Z', prize: { id: 'gift', name: `Gift ${index}`, type: 'custom' as const,
      amount: 0, group_id: null, group_name: '', days: 0, fragment_count: 0, description: 'Contact support' }, won: true, status: 'pending' as const, config_version: 1 })) })
const global = { stubs: { AppLayout: { template: '<main><slot /></main>' }, Icon: true, Pagination: true } }
function typedState(): UserState {
  const value = state(12, 1000)
  value.config.fragment_types = [{ id: 'silver', name: '银片', description: '', enabled: true }, { id: 'gold', name: '金片', description: '', enabled: true },
    { id: 'retired', name: '旧片', description: '', enabled: false }]
  value.config.fragment_rules = [
    { id: 'silver-gold', name: '银换金', version: 8, enabled: true, source_fragment_id: 'silver', required: 20, reward_type: 'fragment', balance: 0, target_fragment_id: 'gold', target_fragment_count: 2 },
    { id: 'gold-cash', name: '金换余额', version: 9, enabled: true, source_fragment_id: 'gold', required: 5, reward_type: 'balance', balance: 1, target_fragment_id: null, target_fragment_count: 0 }]
  value.account.fragment_wallets = [{ fragment_id: 'silver', fragment_name: '银片', balance: 20, enabled: true },
    { fragment_id: 'gold', fragment_name: '金片', balance: 1, enabled: true }, { fragment_id: 'retired', fragment_name: '旧片', balance: 99, enabled: false }]
  return value
}

describe('lottery user page', () => {
  beforeEach(() => {
    vi.clearAllMocks(); sessionStorage.clear(); document.body.innerHTML = ''; user.balance = 100
    window.matchMedia = vi.fn().mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })
    play.mockResolvedValue(undefined); refreshUser.mockResolvedValue({}); api.getCurrent.mockResolvedValue(state()); api.getWinners.mockResolvedValue({ items: [] })
    api.draw.mockImplementation((count: 1 | 10) => { api.getCurrent.mockResolvedValue(state(12 - count)); return Promise.resolve(result(count)) })
    api.getRecords.mockResolvedValue({ items: result(1).results, total: 21, page: 1, page_size: 20, pages: 2 })
    api.getExchanges.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 }); api.exchange.mockResolvedValue({ id: 4, status: 'fulfilled' })
  })
  it('shows ten-draw strictly above ten chances', async () => {
    api.getCurrent.mockResolvedValue(state(10)); const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(wrapper.find('[data-test="lottery-ten"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="lottery-draw"]').attributes('disabled')).toBeUndefined()
  })
  it('keeps the balance exchange entry hidden for old configurations', async () => {
    const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(wrapper.find('[data-test="lottery-purchase"]').exists()).toBe(false)
  })
  it('shows invitation progress and earned chances directly from the current server state', async () => {
    const current = state(15)
    current.config.invitation = { enabled: true, required_invitees: 3, reward_chances: 5, min_recharge_cny: 10 }
    current.account.invitation = { qualified_invitees: 10, rewarded_invitees: 9, pending_invitees: 1, next_invitees: 2, earned_chances: 15 }
    api.getCurrent.mockResolvedValue(current)
    const wrapper = mount(LotteryView, { global }); await flushPromises()
    const panel = wrapper.findComponent(LotteryInvitationPanel)
    expect(panel.props('compact')).toBe(true)
    expect(panel.get('[data-test="invitation-earned"]').text()).toContain('"count":15')
    expect(panel.get('[data-test="invitation-next"]').text()).toContain('"count":2')
    const sidebar = wrapper.get('[data-test="lottery-sidebar"]')
    expect(sidebar.findAll('[data-test="lottery-invitation"]')).toHaveLength(1)
    expect(sidebar.element.children[0]).toBe(wrapper.get('[data-test="lottery-recharge"]').element)
    expect(sidebar.element.children[1]).toBe(panel.element)
    expect(wrapper.findComponent(LotteryPrizeCarousel).props('rows')).toBe(2)
    expect(wrapper.get('[data-test="lottery-draw"]').attributes('disabled')).toBeUndefined()
  })
  it.each(['missing', 'disabled'])('uses three prize rows when invitation rewards are %s', async kind => {
    const current = state()
    if (kind === 'disabled') {
      current.config.invitation = { enabled: false, required_invitees: 3, reward_chances: 5, min_recharge_cny: 10 }
      current.account.invitation = { qualified_invitees: 10, rewarded_invitees: 9, pending_invitees: 1, next_invitees: 2, earned_chances: 15 }
    }
    api.getCurrent.mockResolvedValue(current)
    const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(wrapper.findComponent(LotteryInvitationPanel).exists()).toBe(false)
    expect(wrapper.get('[data-test="lottery-sidebar"]').element.children).toHaveLength(2)
    expect(wrapper.findComponent(LotteryPrizeCarousel).props('rows')).toBe(3)
  })
  it('refreshes balance on entry and reopening an exchange without locking after refresh failure', async () => {
    const current = state(); current.config.balance_purchase = { enabled: true, unit_price: .2 }
    api.getCurrent.mockResolvedValue(current)
    const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(refreshUser).toHaveBeenCalledOnce()
    refreshUser.mockRejectedValueOnce(new Error('balance refresh failed'))
    await wrapper.get('[data-test="lottery-purchase"]').trigger('click'); await flushPromises()
    expect(refreshUser).toHaveBeenCalledTimes(2)
    expect(wrapper.findComponent(LotteryPurchaseDialog).props('show')).toBe(true)
    expect(wrapper.findComponent(LotteryPurchaseDialog).props('busy')).toBe(false)
    expect(api.purchaseChances).not.toHaveBeenCalled()
  })
  it.each(['disabled', 'notStarted', 'ended'])('disables balance exchange when the campaign is %s', async scenario => {
    const current = state(); current.config.balance_purchase = { enabled: true, unit_price: .2 }
    if (scenario === 'disabled') current.config.enabled = false
    if (scenario === 'notStarted') current.config.starts_at = '2026-11-28T00:00:00Z'
    if (scenario === 'ended') current.config.ends_at = '2026-11-26T00:00:00Z'
    api.getCurrent.mockResolvedValue(current)
    const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(wrapper.get('[data-test="lottery-purchase"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="lottery-purchase"]').trigger('click')
    expect(wrapper.findComponent(LotteryPurchaseDialog).props('show')).toBe(false)
  })
  it('opens a priced six-quantity exchange and updates chances after purchase', async () => {
    const current = state(0); current.config.balance_purchase = { enabled: true, unit_price: .2 }
    api.getCurrent.mockResolvedValue(current)
    api.purchaseChances.mockImplementation(async (count: number) => {
      const updated = state(count); updated.config.balance_purchase = current.config.balance_purchase
      api.getCurrent.mockResolvedValue(updated)
      return { id: 3, count, unit_price: .2, cost: count * .2, balance: 100 - count * .2, config_version: 1,
        created_at: current.server_time, replayed: false, account: updated.account }
    })
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-test="lottery-purchase"]').trigger('click'); await flushPromises()
    const modal = wrapper.findComponent(LotteryPurchaseDialog)
    expect(modal.props('balance')).toBe(100); expect(modal.props('options')[4]).toEqual({ id: 'legacy-50', count: 50, cost: 10 })
    ;(document.querySelector('[data-test="purchase-option-legacy-50"]') as HTMLButtonElement).click(); await nextTick()
    ;(document.querySelector('[data-test="purchase-confirm"]') as HTMLButtonElement).click(); await flushPromises()
    expect(api.purchaseChances).toHaveBeenCalledWith(50, 1, expect.any(String), 'legacy-50')
    expect(showSuccess).toHaveBeenCalledWith('lottery.user.purchaseSuccess {"count":50}')
    expect(wrapper.get('[data-test="lottery-draw"]').attributes('disabled')).toBeUndefined()
    expect(modal.props('show')).toBe(false)
  })
  it('reopens an unknown purchase with its original quote and keeps draws locked', async () => {
    const current = state(); current.config.balance_purchase = { enabled: true, unit_price: .2 }
    api.getCurrent.mockResolvedValue(current); api.purchaseChances.mockRejectedValueOnce(new Error('Lost purchase reply'))
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-test="lottery-purchase"]').trigger('click'); await flushPromises()
    ;(document.querySelector('[data-test="purchase-option-legacy-20"]') as HTMLButtonElement).click(); await nextTick()
    ;(document.querySelector('[data-test="purchase-confirm"]') as HTMLButtonElement).click(); await flushPromises()
    const modal = wrapper.findComponent(LotteryPurchaseDialog)
    expect(modal.props('uncertain')).toBe(true); expect(modal.props('initialOptionId')).toBe('legacy-20')
    expect(wrapper.get('[data-test="lottery-draw"]').attributes('disabled')).toBeDefined()
    modal.vm.$emit('close'); await nextTick()
    await wrapper.get('[data-test="lottery-purchase-retry"]').trigger('click'); await nextTick()
    expect(modal.props('show')).toBe(true); expect(modal.props('options')).toEqual([{ id: 'legacy-20', count: 20, cost: 4 }])
  })
  it('displays only configured options and submits custom quantity, total and identity', async () => {
    const current = state(); current.config.balance_purchase = { enabled: true, unit_price: 0,
      options: [{ id: 'bundle-150', count: 150, cost: 9.12345678 }] }
    api.getCurrent.mockResolvedValue(current); api.purchaseChances.mockRejectedValueOnce(new Error('lost reply'))
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-test="lottery-purchase"]').trigger('click'); await flushPromises()
    expect(document.querySelectorAll('[data-test^="purchase-option-"]')).toHaveLength(1)
    expect(document.body.textContent).toContain('9.12345678')
    ;(document.querySelector('[data-test="purchase-confirm"]') as HTMLButtonElement).click(); await flushPromises()
    expect(api.purchaseChances).toHaveBeenCalledWith(150, 1, expect.any(String), 'bundle-150')
    expect(wrapper.findComponent(LotteryPurchaseDialog).props('initialOptionId')).toBe('bundle-150')
  })
  it('opens all thirteen prizes with full descriptions and pauses animation while viewing the pool', async () => {
    const value = state()
    value.config.prizes = Array.from({ length: 13 }, (_, index) => ({ ...result(1).results[0].prize,
      id: `prize-${index}`, name: `第 ${index + 1} 个奖品`, description: '完整奖品说明'.repeat(20), stock: null }))
    api.getCurrent.mockResolvedValue(value)
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    expect(wrapper.findComponent(LotteryPrizeGrid).exists()).toBe(false)
    wrapper.findComponent(LotteryPrizeCarousel).vm.$emit('viewAll'); await nextTick()
    const prizes = wrapper.findComponent(LotteryPrizeGrid).get('[role="region"]')
    expect(prizes.attributes('aria-label')).toBe('lottery.user.prize')
    expect(prizes.attributes('tabindex')).toBe('0')
    expect(prizes.findAll('[data-prize-id]')).toHaveLength(13)
    expect(prizes.get('[data-prize-id="prize-12"]').text()).toContain('完整奖品说明'.repeat(20))
    expect(wrapper.findComponent(LotteryPrizeCarousel).props('suspended')).toBe(true)
    expect(wrapper.get('[data-test="ticker"]').attributes('data-paused')).toBe('true')
    ;(document.querySelector('[data-test="lottery-prize-pool-close"]') as HTMLButtonElement).click(); await nextTick()
    expect(wrapper.findComponent(LotteryPrizeGrid).exists()).toBe(false)
    expect(wrapper.findComponent(LotteryPrizeCarousel).props('suspended')).toBe(false)
    await wrapper.get('[data-test="lottery-draw"]').trigger('click'); await flushPromises()
    expect(api.draw).toHaveBeenCalledWith(1, expect.any(String))
  })
  it.each([
    ['notStarted', '2026-11-28T00:00:00Z', null],
    ['ended', null, '2026-11-26T00:00:00Z']
  ])('disables draw actions for a %s campaign using server time', async (status, startsAt, endsAt) => {
    const value = state(); value.config.starts_at = startsAt; value.config.ends_at = endsAt; api.getCurrent.mockResolvedValue(value)
    const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(wrapper.get('[data-test="lottery-draw"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="lottery-ten"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="lottery-campaign-status"]').text()).toContain(`lottery.user.${status}`)
    await wrapper.get('[data-test="lottery-draw"]').trigger('click'); expect(api.draw).not.toHaveBeenCalled()
  })
  it('presents the ten server results in a page-level modal and keeps pending custom status', async () => {
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-test="lottery-ten"]').trigger('click'); await flushPromises()
    expect(api.draw).toHaveBeenCalledWith(10, expect.any(String)); expect(play).toHaveBeenCalledOnce()
    expect(document.querySelectorAll('[data-record-id]')).toHaveLength(10)
    expect(document.body.textContent).toContain('lottery.status.pending'); expect(document.body.textContent).toContain('Contact support')
    expect(document.querySelector('[data-test="lottery-repeat"]')?.hasAttribute('disabled')).toBe(true)
    expect(wrapper.get('[data-test="ticker"]').attributes('data-paused')).toBe('true')
  })
  it('keeps the draw operation key across an unknown result and exposes retry', async () => {
    api.draw.mockRejectedValueOnce(new Error('Lost reply')); const wrapper = mount(LotteryView, { global }); await flushPromises()
    await wrapper.get('[data-test="lottery-ten"]').trigger('click'); await flushPromises()
    const [count, key] = api.draw.mock.calls[0]; expect(wrapper.text()).toContain('Lost reply')
    expect(wrapper.get('[data-test="lottery-draw"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="lottery-draw-retry"]').trigger('click'); await flushPromises()
    expect(api.draw.mock.calls[1]).toEqual([count, key]); expect(play).toHaveBeenCalledOnce()
  })
  it('opens history through its text entry and requests server pagination', async () => {
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    expect(api.getRecords).not.toHaveBeenCalled(); await wrapper.get('[data-test="lottery-history"]').trigger('click'); await flushPromises()
    expect(api.getRecords).toHaveBeenCalledWith({ page: 1, page_size: 20, wins_only: false })
    expect(document.body.textContent).toContain('Gift 0')
  })
  it('exchange preview is read-only and confirmation submits the snapshotted rule once', async () => {
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-test="lottery-exchange-open"]').trigger('click'); await flushPromises(); expect(api.exchange).not.toHaveBeenCalled()
    const button = document.querySelector('[data-test="lottery-exchange-confirm"]') as HTMLButtonElement
    button.click(); button.click(); await flushPromises()
    expect(api.exchange).toHaveBeenCalledOnce(); expect(api.exchange).toHaveBeenCalledWith(7, expect.any(String)); expect(refreshUser).toHaveBeenCalled()
  })
  it('shows independent typed wallets and never substitutes one source balance for another', async () => {
    api.getCurrent.mockResolvedValue(typedState()); const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(wrapper.get('[data-fragment-wallet="silver"]').text()).toContain('20')
    expect(wrapper.get('[data-fragment-wallet="gold"]').text()).toContain('1')
    expect(wrapper.get('[data-fragment-wallet="retired"]').text()).toContain('99')
    expect(wrapper.get('[data-fragment-wallet="retired"]').text()).toContain('fragmentTypeDisabled')
    expect(wrapper.get('[data-exchange-rule="silver-gold"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[data-exchange-rule="gold-cash"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-exchange-rule="gold-cash"]').trigger('click'); expect(api.exchange).not.toHaveBeenCalled()
  })
  it('converts A to B with the selected server rule and refreshes wallets without cash or chances', async () => {
    api.getCurrent.mockResolvedValue(typedState()); const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-exchange-rule="silver-gold"]').trigger('click'); await flushPromises()
    expect(api.exchange).not.toHaveBeenCalled(); const summary = document.querySelector('[data-test="lottery-exchange-summary"]')!.textContent!
    expect(summary).toContain('银片'); expect(summary).toContain('金片'); expect(summary).toContain('fragmentPreviewFragments')
    const updated = typedState(); updated.account.fragment_wallets![0].balance = 0; updated.account.fragment_wallets![1].balance = 3
    api.exchange.mockImplementation(() => {
      api.getCurrent.mockResolvedValue(updated)
      return Promise.resolve({ id: 15, rule_id: 'silver-gold', rule_version: 8, reward_type: 'fragment', balance: 0, target_fragment_count: 2, status: 'fulfilled' })
    })
    const confirm = document.querySelector('[data-test="lottery-exchange-confirm"]') as HTMLButtonElement
    confirm.click(); confirm.click(); await flushPromises()
    expect(api.exchange).toHaveBeenCalledOnce(); expect(api.exchange).toHaveBeenCalledWith(8, expect.any(String), 'silver-gold')
    expect(wrapper.get('[data-fragment-wallet="silver"]').text()).toContain('0')
    expect(wrapper.get('[data-fragment-wallet="gold"]').text()).toContain('3')
    expect(wrapper.get('[data-exchange-rule="silver-gold"]').attributes('disabled')).toBeDefined()
    expect(showSuccess).toHaveBeenCalledWith('lottery.user.successFragmentExchange'); expect(api.draw).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('"amount":0'); expect(wrapper.findAll('p.text-2xl')[1].text()).toBe('12')
  })
  it('retries the same typed rule after a refresh changes its name and version', async () => {
    api.getCurrent.mockResolvedValue(typedState()); api.exchange.mockRejectedValueOnce(new Error('Lost exchange reply'))
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-exchange-rule="silver-gold"]').trigger('click'); await flushPromises()
    ;(document.querySelector('[data-test="lottery-exchange-confirm"]') as HTMLButtonElement).click(); await flushPromises()
    const key = api.exchange.mock.calls[0][1]
    wrapper.findComponent(LotteryExchangeDialog).vm.$emit('close'); await flushPromises()
    const updated = typedState(); updated.config.fragment_rules![0].version = 20; updated.config.fragment_types![0].name = '新片种名'
    api.getCurrent.mockResolvedValue(updated); await wrapper.findAll('button').find(button => button.text() === 'lottery.user.refresh')!.trigger('click'); await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'lottery.user.retryExchange')!.trigger('click'); await flushPromises()
    expect(document.querySelector('[data-test="lottery-exchange-summary"]')!.textContent).toContain('银片')
    expect(document.querySelector('[data-test="lottery-exchange-summary"]')!.textContent).not.toContain('新片种名')
    ;(document.querySelector('[data-test="lottery-exchange-confirm"]') as HTMLButtonElement).click(); await flushPromises()
    expect(api.exchange.mock.calls[1]).toEqual([8, key, 'silver-gold'])
  })
  it('never re-enables legacy exchange when typed rules are explicitly empty', async () => {
    const value = typedState(); value.config.fragment_rules = []; api.getCurrent.mockResolvedValue(value)
    const wrapper = mount(LotteryView, { global }); await flushPromises()
    expect(wrapper.findAll('[data-test="lottery-exchange-open"]')).toHaveLength(0)
    expect(wrapper.text()).toContain('lottery.user.noExchangeRules'); expect(wrapper.get('[data-fragment-wallet="retired"]').text()).toContain('99')
  })
  it('ignores a late machine completion after component unmount', async () => {
    let done!: () => void; play.mockReturnValue(new Promise<void>(resolve => { done = resolve }))
    const wrapper = mount(LotteryView, { global, attachTo: document.body }); await flushPromises()
    await wrapper.get('[data-test="lottery-draw"]').trigger('click'); await flushPromises(); wrapper.unmount(); done(); await nextTick()
    expect(document.querySelector('[data-record-id]')).toBeNull()
  })
})

describe('typed reward history and result presentation', () => {
  it('shows source and target fragments in exchange history instead of a zero-dollar reward', async () => {
    api.getExchanges.mockResolvedValue({ items: [{ id: 8, created_at: '2026-11-27T00:00:00Z', fragments: 20, balance: 0,
      source_fragment_name: '银片', reward_type: 'fragment', target_fragment_name: '金片', target_fragment_count: 2, status: 'fulfilled' }],
    total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mount(LotteryExchangeHistory, { props: { show: false }, global, attachTo: document.body }); await wrapper.setProps({ show: true }); await flushPromises()
    const row = document.querySelector('[data-exchange-id="8"]')!; expect(row.textContent).toContain('银片'); expect(row.textContent).toContain('金片')
    expect(row.textContent).not.toContain('balancePrize'); expect(row.textContent).toContain('"count":2')
  })
  it('labels the fragment type and quantity in cards and snapshotted draw results', async () => {
    const prize = { id: 'gold-prize', name: '高级碎片奖', type: 'fragment' as const, amount: 0, days: 0, group_id: null,
      group_name: '', fragment_count: 3, fragment_id: 'gold', fragment_name: '金片', description: '', stock: 4 }
    const cards = mount(LotteryPrizeGrid, { props: { prizes: [prize] }, global }); expect(cards.text()).toContain('金片'); expect(cards.text()).toContain('"count":3')
    const batch = result(1); batch.results[0].prize = prize
    mount(LotteryResultDialog, { props: { show: true, batch, canRepeat: false }, global, attachTo: document.body }); await nextTick()
    expect(document.querySelector('[data-record-id]')!.textContent).toContain('金片')
  })
})

describe('lottery record server paging', () => {
  it('requests page changes and resets to page one for winner filtering', async () => {
    api.getRecords.mockResolvedValue({ items: [], total: 60, page: 1, page_size: 20, pages: 3 })
    const wrapper = mount(LotteryHistoryDialog, { props: { show: false, refreshToken: '' }, global }); await wrapper.setProps({ show: true }); await flushPromises()
    const pagination = wrapper.findComponent({ name: 'Pagination' }); pagination.vm.$emit('update:page', 2); await flushPromises()
    expect(api.getRecords).toHaveBeenLastCalledWith({ page: 2, page_size: 20, wins_only: false })
    const checkbox = document.querySelector('input[type="checkbox"]') as HTMLInputElement
    checkbox.checked = true; checkbox.dispatchEvent(new Event('change', { bubbles: true })); await flushPromises()
    expect(api.getRecords).toHaveBeenLastCalledWith({ page: 1, page_size: 20, wins_only: true })
  })
})
