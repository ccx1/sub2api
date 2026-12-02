import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import LotteryInvitationPanel from '../LotteryInvitationPanel.vue'
import type { AccountSummary, PublicConfig } from '@/features/lottery/types'

const { getAffiliateDetail, writeText, success, showError } = vi.hoisted(() => ({
  getAffiliateDetail: vi.fn(), writeText: vi.fn(), success: vi.fn(), showError: vi.fn()
}))
vi.mock('@/api/user', () => ({ default: { getAffiliateDetail } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: success, showError }) }))
vi.mock('@/i18n', () => ({ i18n: { global: { t: (key: string) => key } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, params?: Record<string, unknown>) => params ? `${key} ${JSON.stringify(params)}` : key }) }))
enableAutoUnmount(afterEach)
const config = (): PublicConfig => ({ version: 1, enabled: true, title: 'Draw', starts_at: null, ends_at: null,
  recharge_basis: 'lifetime', threshold_cny: 50, rules: '', prizes: [], fragment_rule: { version: 1, enabled: false, required: 20, balance: 1 },
  invitation: { enabled: true, required_invitees: 3, reward_chances: 5, min_recharge_cny: 10 } })
const account = (): AccountSummary => ({ effective_recharge_cny: 0, earned_chances: 0, granted_chances: 10, used_chances: 0,
  available_chances: 10, recharge_progress_cny: 0, next_chance_cny: 50, fragments: 0, exchanged_balance: 0, pending_recharge_orders: 0,
  invitation: { qualified_invitees: 8, rewarded_invitees: 6, pending_invitees: 2, next_invitees: 1, earned_chances: 10 } })
const render = (props = {}) => mount(LotteryInvitationPanel, { props: { config: config(), account: account(), ...props } })

describe('lottery invitation rewards and affiliate link', () => {
  beforeEach(() => {
    vi.clearAllMocks(); getAffiliateDetail.mockResolvedValue({ aff_code: 'my-invite' }); writeText.mockResolvedValue(undefined)
    Object.defineProperty(window, 'isSecureContext', { configurable: true, value: true })
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
  })
  it('displays server-issued reward progress without a claim or affiliate request', () => {
    const wrapper = render()
    expect(wrapper.get('[data-test="invitation-rule"]').text()).toContain('{"count":3,"amount":10,"chances":5}')
    expect(wrapper.get('[data-test="invitation-qualified"]').text()).toBe('8')
    expect(wrapper.get('[data-test="invitation-rewarded"]').text()).toBe('6')
    expect(wrapper.get('[data-test="invitation-pending"]').text()).toBe('2')
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toBe('10')
    expect(wrapper.get('[data-test="invitation-next"]').text()).toContain('"count":1')
    expect(Number(wrapper.get('[role="progressbar"]').attributes('aria-valuenow'))).toBeCloseTo(66.6667)
    expect(getAffiliateDetail).not.toHaveBeenCalled()
  })
  it('keeps the compact earning row focused on rule, progress, reward total and invitation copy', async () => {
    const wrapper = render({ compact: true })
    expect(wrapper.get('[data-test="lottery-invitation"]').attributes('data-compact')).toBe('true')
    expect(wrapper.find('[data-test="invitation-qualified"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="invitation-rewarded"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toContain('"count":10')
    expect(wrapper.get('[data-test="invitation-next"]').text()).toContain('"count":1')
    expect(Number(wrapper.get('[role="progressbar"]').attributes('aria-valuenow'))).toBeCloseTo(66.6667)
    await wrapper.get('[data-test="invitation-copy"]').trigger('click'); await flushPromises()
    expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/register?aff=my-invite`)
  })
  it('hides old disabled configurations while preserving previously awarded reward totals', async () => {
    const oldConfig = config(), oldAccount = account(); delete oldConfig.invitation; delete oldAccount.invitation
    const wrapper = render({ config: oldConfig, account: oldAccount })
    expect(wrapper.find('[data-test="lottery-invitation"]').exists()).toBe(false)
    await wrapper.setProps({ config: { ...config(), invitation: { ...config().invitation!, enabled: false } }, account: account() })
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toBe('10')
    expect(wrapper.text()).toContain('lottery.user.invitationPaused')
    expect(wrapper.find('[role="progressbar"]').exists()).toBe(false)
  })
  it('uses zero progress for an older account response and updates automatically on refresh', async () => {
    const oldAccount = account(); delete oldAccount.invitation
    const wrapper = render({ account: oldAccount })
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toBe('0')
    expect(wrapper.get('[data-test="invitation-next"]').text()).toContain('"count":3')
    await wrapper.setProps({ account: account() })
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toBe('10')
    expect(getAffiliateDetail).not.toHaveBeenCalled()
  })
  it('fetches the current affiliate code on each click and copies the real encoded registration link', async () => {
    getAffiliateDetail.mockResolvedValueOnce({ aff_code: 'a+b/中文?&=' }).mockResolvedValueOnce({ aff_code: 'changed-code' })
    const wrapper = render()
    await wrapper.get('[data-test="invitation-copy"]').trigger('click'); await flushPromises()
    expect(writeText).toHaveBeenNthCalledWith(1, `${window.location.origin}/register?aff=${encodeURIComponent('a+b/中文?&=')}`)
    expect(success).toHaveBeenCalledWith('affiliate.linkCopied')
    await wrapper.get('[data-test="invitation-copy"]').trigger('click'); await flushPromises()
    expect(getAffiliateDetail).toHaveBeenCalledTimes(2)
    expect(writeText).toHaveBeenNthCalledWith(2, `${window.location.origin}/register?aff=changed-code`)
  })
  it('locks only its copy action while loading the current invitation code', async () => {
    let resolve!: (value: { aff_code: string }) => void
    getAffiliateDetail.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const wrapper = render()
    await wrapper.get('[data-test="invitation-copy"]').trigger('click')
    expect(wrapper.get('[data-test="invitation-copy"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="invitation-copy"]').text()).toBe('lottery.user.invitationCopying')
    await wrapper.get('[data-test="invitation-copy"]').trigger('click')
    expect(getAffiliateDetail).toHaveBeenCalledOnce()
    resolve({ aff_code: 'latest' }); await flushPromises()
    expect(wrapper.get('[data-test="invitation-copy"]').attributes('disabled')).toBeUndefined()
  })
  it.each(['', '  ', null, undefined])('shows a recoverable error for empty code %s', async affCode => {
    getAffiliateDetail.mockResolvedValueOnce({ aff_code: affCode })
    const wrapper = render(); await wrapper.get('[data-test="invitation-copy"]').trigger('click'); await flushPromises()
    expect(writeText).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="invitation-error"]').text()).toBe('lottery.user.invitationCodeUnavailable')
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toBe('10')
    expect(wrapper.get('[data-test="invitation-copy"]').attributes('disabled')).toBeUndefined()
  })
  it('keeps reward progress and allows retry after an affiliate request error', async () => {
    getAffiliateDetail.mockRejectedValueOnce({ message: 'Invitation service unavailable' })
    const wrapper = render(); await wrapper.get('[data-test="invitation-copy"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-test="invitation-error"]').text()).toBe('Invitation service unavailable')
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toBe('10')
    await wrapper.get('[data-test="invitation-copy"]').trigger('click'); await flushPromises()
    expect(writeText).toHaveBeenCalledOnce(); expect(wrapper.find('[data-test="invitation-error"]').exists()).toBe(false)
  })
  it('reports clipboard failure without losing progress or leaving the copy action locked', async () => {
    writeText.mockRejectedValueOnce(new Error('clipboard denied'))
    Object.defineProperty(document, 'execCommand', { configurable: true, value: vi.fn().mockReturnValue(false) })
    const wrapper = render(); await wrapper.get('[data-test="invitation-copy"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[data-test="invitation-error"]').text()).toBe('common.copyFailed')
    expect(showError).toHaveBeenCalledWith('common.copyFailed')
    expect(wrapper.get('[data-test="invitation-earned"]').text()).toBe('10')
    expect(wrapper.get('[data-test="invitation-copy"]').attributes('disabled')).toBeUndefined()
  })
})
