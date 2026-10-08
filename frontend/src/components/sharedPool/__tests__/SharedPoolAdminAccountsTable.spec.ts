import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import SharedPoolAdminAccountsTable from '../SharedPoolAdminAccountsTable.vue'
import type { SharedAccount } from '@/api/sharedPool'
import zhExclusive from '@/i18n/locales/zh/exclusive'
import enExclusive from '@/i18n/locales/en/exclusive'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key, te: () => true }) }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
const base = {
  id: 7, name: 'Shared account', platform: 'openai', type: 'oauth', dispatch_consent: true,
  subscription_tier: '', subscription_tier_override: '', settlement_multiplier: 1, enabled: true,
  status: 'active', admin_disabled: false, groups: [], group_ids: [], concurrency: 2,
  platform_rate_bps: 500, proxy_rate_bps: 100, proxy_mode: 'random', owner_user_id: 4,
  total_earnings: 2, today_earnings: 1, estimated_earnings: null, protection_enabled: true
} as SharedAccount

describe('administrator shared account tiers', () => {
  it('retains revoke but not identity editing for unexpired entitlement in a disabled group', async () => {
    const account: SharedAccount = { ...base, exclusive: { selected: true, active: false, expires_at: '2099-01-01T00:00:00Z', event_id: 12, with_proxy: true, borrow_ready: false, usable: false, private_group_active: false } }
    const wrapper = mount(SharedPoolAdminAccountsTable, { props: { accounts: [account] } })
    const buttons = wrapper.findAll('button')
    expect(buttons.some(button => button.text() === 'sharedPool.exclusive.editIdentity')).toBe(false)
    const revoke = buttons.find(button => button.text() === 'sharedPool.exclusive.revoke')!
    await revoke.trigger('click')
    expect(wrapper.emitted('revoke')).toEqual([[account]])
    expect(wrapper.text()).not.toContain('sharedPool.exclusive.expired')
  })
  it('shows an unknown subscription tier separately from a 1x shared multiplier', async () => {
    const wrapper = mount(SharedPoolAdminAccountsTable, { props: { accounts: [base] } })
    const tier = wrapper.get('[data-test="admin-account-tier"]')
    expect(tier.text()).toContain('sharedPool.unknownTier')
    expect(tier.text()).toContain('sharedPool.subscriptionTierAutomatic')
    expect(tier.text()).not.toContain('1x')
    expect(wrapper.get('[data-test="admin-account-multiplier"]').text()).toBe('sharedPool.settlementMultiplier 1x')
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('allocate')).toEqual([[base]])
  })

  it.each([['prolite', 'Pro 100'], ['pro', 'Pro 200'], ['promax', 'Pro 500']])('shows recognized tier %s and administrator override source', (tier, label) => {
    const wrapper = mount(SharedPoolAdminAccountsTable, { props: { accounts: [{ ...base, subscription_tier: tier, subscription_tier_override: tier, settlement_multiplier: 0.5 }] } })
    expect(wrapper.get('[data-test="admin-account-tier"]').text()).toContain(label)
    expect(wrapper.get('[data-test="admin-account-tier"]').text()).toContain('sharedPool.subscriptionTierManual')
    expect(wrapper.get('[data-test="admin-account-multiplier"]').text()).toContain('0.5x')
  })

  it('keeps long group lists compact and exposes all names on hover', () => {
    const groups = [1, 2, 3, 4, 5].map(id => ({ id, name: `Shared ${id}` }))
    const wrapper = mount(SharedPoolAdminAccountsTable, { props: { accounts: [{ ...base, group_ids: groups.map(group => group.id), groups }] } })
    const more = wrapper.get('[data-test="admin-account-groups-more"]')
    expect(wrapper.text()).toContain('Shared 1')
    expect(wrapper.text()).toContain('Shared 3')
    expect(wrapper.text()).not.toContain('Shared 4')
    expect(more.text()).toBe('+2')
    expect(more.attributes('title')).toBe('Shared 1\nShared 2\nShared 3\nShared 4\nShared 5')
    expect(more.attributes('aria-label')).toContain('Shared 5')
  })

  it.each([
    ['automatic', false, 'sharedPool.exclusive.identityAutomatic'],
    ['admin', false, 'sharedPool.exclusive.identityAdmin'],
    ['', true, 'sharedPool.exclusive.identityMissing'],
  ] as const)('shows the %s identity source state', (source, required, label) => {
    const account: SharedAccount = { ...base, exclusive: { selected: true, active: true, expires_at: '2099-01-01T00:00:00Z', with_proxy: true, borrow_ready: false, identity_source: source, identity_required: required } }
    const wrapper = mount(SharedPoolAdminAccountsTable, { props: { accounts: [account] } })
    expect(wrapper.get('[data-test="admin-account-identity-source"]').text()).toBe(label)
  })

  it('treats a legacy exclusive response without identity_source as identified', () => {
    const account: SharedAccount = { ...base, exclusive: { selected: true, active: true, expires_at: '2099-01-01T00:00:00Z', with_proxy: true, borrow_ready: false, identity_required: false } }
    const wrapper = mount(SharedPoolAdminAccountsTable, { props: { accounts: [account] } })
    expect(wrapper.get('[data-test="admin-account-identity-source"]').text()).toBe('sharedPool.exclusive.identityAutomatic')
  })

  it('defines the conflict quality state in both locale trees', () => {
    expect(zhExclusive.qualityStates.conflict).toBe('分组冲突')
    expect(enExclusive.qualityStates.conflict).toBe('Group conflict')
  })
})
