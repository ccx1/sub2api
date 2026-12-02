import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import SharedAccountCard from '../SharedAccountCard.vue'
import Toggle from '@/components/common/Toggle.vue'
import SharedAccountUsage from '../SharedAccountUsage.vue'
import type { SharedAccount } from '@/api/sharedPool'

vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
vi.mock('vue-i18n', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({
  t: (key: string, params?: Record<string, unknown>) => params ? `${key}: ${Object.values(params).join(', ')}` : key,
  te: () => true
}) }))

const account: SharedAccount = {
  id: 7, name: '共享账号', platform: 'openai', type: 'oauth', concurrency: 2,
  enabled: true, dispatch_consent: true, settlement_multiplier: 0.5, protection_enabled: true, codex_ticket_enabled: true, admin_disabled: false, status: 'active', error_message: null,
  proxy_mode: 'random', has_custom_proxy: false, group_ids: [1], groups: [{ id: 1, name: '共享 A 组' }],
  today_earnings: 1.2345, total_earnings: 56.789, estimated_earnings: 8.5,
  platform_rate_bps: 500, proxy_rate_bps: 100, last_used_at: null, created_at: '2026-09-20T00:00:00Z'
}
function render(busy = false) {
  return mount(SharedAccountCard, { props: { account, busy }, global: { stubs: { SharedAccountUsage: true } } })
}

describe('shared account card controls', () => {
  it('shows generic hosting status without execution details or raw errors', async () => {
    const wrapper = render()
    await wrapper.setProps({ account: { ...account, execution_mode: 'vm2api', vm2api: { observed_state: 'pending' } } })
    expect(wrapper.get('[data-testid="shared-vm-status"]').text()).toContain('sharedPool.exclusive.hostingPending')
    await wrapper.setProps({ account: { ...account, execution_mode: 'vm2api',
      vm2api: { observed_state: 'retrying', sync_status: 'retrying', last_error: '管理接口限流' } } })
    expect(wrapper.get('[data-testid="shared-vm-status"]').text()).toContain('sharedPool.exclusive.hostingSyncing')
    expect(wrapper.get('[data-testid="shared-vm-status"]').text()).not.toContain('vm2api.sync')
    expect(wrapper.text()).not.toContain('管理接口限流')
    await wrapper.setProps({ account: { ...account, execution_mode: 'vm2api',
      vm2api: { observed_state: 'ready', sync_status: 'ok', last_error: '管理接口限流' } } })
    expect(wrapper.find('[data-testid="shared-vm-error"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="shared-vm-status"]').text()).toContain('sharedPool.exclusive.hostingReady')
    wrapper.unmount()
  })
  it('shows VM state and retains owner usage while removing local protection and ticket controls', async () => {
    const wrapper = render()
    await wrapper.setProps({ account: { ...account, execution_mode: 'vm2api', vm2api_connection_id: 'conn', vm2api_vm_id: 'slot', vm2api_state: 'ready' } })
    expect(wrapper.get('[data-testid="shared-vm-status"]').text()).toContain('sharedPool.exclusive.hostingReady')
    expect(wrapper.get('[data-testid="shared-vm-status"]').text()).not.toContain('vm-7')
    expect(wrapper.getComponent(SharedAccountUsage).props('account')).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'conn' })
    expect(wrapper.findComponent(Toggle).exists()).toBe(false)
    expect(wrapper.find('[data-test="ticket-state"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it('shows CPS as external hosting without exposing remote identity or enabling local controls', async () => {
    const wrapper = render()
    await wrapper.setProps({ account: { ...account, execution_mode: 'vm2api', vm2api_connection_id: 'cps',
      vm2api: { provider: 'cps', remote_account_id: 'private-uuid', observed_state: 'ready', last_error: 'private remote error' } } })
    expect(wrapper.get('[data-testid="shared-hosting-provider"]').text()).toBe('vm2api.external · vm2api.providers.cps')
    expect(wrapper.text()).not.toContain('private-uuid')
    expect(wrapper.text()).not.toContain('private remote error')
    expect(wrapper.findComponent(Toggle).exists()).toBe(false)
    expect(wrapper.find('[data-test="ticket-state"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it.each([true, false])('keeps future entitlement locked when its private group is disabled and API active is %s', async active => {
    const wrapper = render()
    await wrapper.setProps({ exclusiveEnabled: true, account: { ...account, enabled: false, exclusive: { selected: true, active, expires_at: '2099-01-01T00:00:00Z', with_proxy: true, borrow_ready: false, usable: false, private_group_active: false } } })
    expect(wrapper.text()).toContain('sharedPool.exclusive.active')
    expect(wrapper.text()).not.toContain('sharedPool.exclusive.expired')
    expect(wrapper.get('[data-test="exclusive-group-unavailable"]').text()).toBe('sharedPool.exclusive.groupUnavailable')
    expect(wrapper.find('[data-test="activate-exclusive"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="switch-exclusive"]').exists()).toBe(false)
  })
  it('keeps owner access visible after failed quality and separates borrowing from sharing', async () => {
    const wrapper = render()
    await wrapper.setProps({ exclusiveEnabled: true, account: { ...account, enabled: false, dispatch_consent: false, exclusive: { selected: true, active: true, with_proxy: true, borrow_ready: false, quality_status: 'failed', group_id: 9 } } })
    expect(wrapper.text()).toContain('sharedPool.exclusive.active')
    expect(wrapper.text()).toContain('sharedPool.exclusive.ownerAccess')
    expect(wrapper.text()).not.toContain('sharedPool.exclusive.borrowNotReady')
    expect(wrapper.text()).not.toContain('sharedPool.exclusive.qualityStates')
    expect(wrapper.text()).not.toContain('sharedPool.exclusive.qualityHint')
    expect(wrapper.find('a[href="/keys"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="authorize-dispatch"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="switch-exclusive"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="account-settlement"]').exists()).toBe(false)
    await wrapper.setProps({ admin: true })
    expect(wrapper.text()).toContain('sharedPool.exclusive.borrowNotReady')
    wrapper.unmount()
  })
  it('hides assigned group names and assignment wording from the owner while preserving administrator access', async () => {
    const wrapper = render()
    expect(wrapper.find('[data-test="account-groups"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('共享 A 组')
    await wrapper.setProps({ account: { ...account, group_ids: [], groups: [] } })
    expect(wrapper.text()).not.toContain('sharedPool.noGroup')
    expect(wrapper.text()).not.toContain('sharedPool.waitingDispatch')
    expect(wrapper.text()).toContain('sharedPool.status.active')
    await wrapper.setProps({ account, admin: true })
    expect(wrapper.get('[data-test="account-groups"]').text()).toContain('共享 A 组')
  })

  it.each(['active', 'error', 'unavailable'])('shows the owner account status %s when group data is redacted', async status => {
    const wrapper = render()
    await wrapper.setProps({ account: { ...account, group_ids: [], groups: [], status } })
    expect(wrapper.text()).toContain(`sharedPool.status.${status}`)
    expect(wrapper.text()).not.toContain('sharedPool.waiting')
    expect(wrapper.find('[data-test="account-groups"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('retains administrative waiting status when no assignment exists', async () => {
    const wrapper = render()
    await wrapper.setProps({ admin: true, account: { ...account, group_ids: [], groups: [] } })
    expect(wrapper.text()).toContain('sharedPool.waiting')
    wrapper.unmount()
  })
  it('keeps long administrator group lists compact and exposes all names on hover', async () => {
    const groups = [1, 2, 3, 4, 5].map(id => ({ id, name: `共享 ${id} 组` }))
    const wrapper = render()
    await wrapper.setProps({ admin: true, account: { ...account, group_ids: groups.map(group => group.id), groups } })
    const list = wrapper.get('[data-test="account-groups"]')
    expect(list.text()).toContain('共享 1 组')
    expect(list.text()).toContain('共享 3 组')
    expect(list.text()).not.toContain('共享 4 组')
    const more = wrapper.get('[data-test="account-groups-more"]')
    expect(more.text()).toBe('+2')
    expect(more.attributes('title')).toContain('共享 5 组')
    expect(more.attributes('aria-label')).toContain('共享 4 组')
    wrapper.unmount()
  })
  it('removes scheduling switches while preserving explicit legacy dispatch authorization', async () => {
    const wrapper = render()
    expect(wrapper.get('[data-test="account-settlement"]').text()).toContain('0.5x')
    expect(wrapper.find('[data-test="authorize-dispatch"]').exists()).toBe(false)
    expect(wrapper.find('[role="switch"][aria-label="sharedPool.sharing"]').exists()).toBe(false)
    await wrapper.setProps({ account: { ...account, dispatch_consent: false, settlement_multiplier: null } })
    expect(wrapper.get('[data-test="account-settlement"]').text()).toContain('sharedPool.legacySettlement')
    expect(wrapper.find('[role="switch"][aria-label="sharedPool.legacySharing"]').exists()).toBe(false)
    expect(wrapper.emitted('enable')).toBeUndefined()
    expect(wrapper.emitted('authorize')).toBeUndefined()
    await wrapper.get('[data-test="authorize-dispatch"]').trigger('click')
    expect(wrapper.emitted('authorize')).toHaveLength(1)
  })
  it('shows usage windows only on the owner OAuth card', async () => {
    const wrapper = render()
    expect(wrapper.findComponent(SharedAccountUsage).exists()).toBe(true)
    await wrapper.setProps({ account: { ...account, type: 'apikey' } })
    expect(wrapper.findComponent(SharedAccountUsage).exists()).toBe(false)
    await wrapper.setProps({ account, admin: true })
    expect(wrapper.findComponent(SharedAccountUsage).exists()).toBe(false)
  })

  it.each([['prolite', 'Pro 100'], ['pro', 'Pro 200'], ['promax', 'Pro 500']])('shows subscription tier %s next to its effective multiplier', async (tier, label) => {
    const wrapper = render()
    await wrapper.setProps({ account: { ...account, subscription_tier: tier, settlement_multiplier: 1.5 } })
    expect(wrapper.text()).toContain(label)
    expect(wrapper.get('[data-test="account-settlement"]').text()).toContain('1.5x')
  })
  it('retains the protection switch while showing tickets as read-only state', async () => {
    const wrapper = render()
    const protection = wrapper.get('[role="switch"][aria-label="sharedPool.protection"]')
    expect(wrapper.find('[role="switch"][aria-label="sharedPool.codexTicket"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="ticket-state"]').text()).toBe('common.enabled')
    await protection.trigger('click')
    expect(wrapper.emitted('protection')).toEqual([[false]])
    expect(wrapper.emitted('codexTicket')).toBeUndefined()
    expect(protection.attributes('aria-checked')).toBe('true')
    await wrapper.setProps({ account: { ...account, enabled: false, protection_enabled: false, codex_ticket_enabled: false } })
    expect(protection.attributes('aria-checked')).toBe('false')
    expect(wrapper.get('[data-test="ticket-state"]').text()).toBe('common.disabled')
  })

  it('shows read-only ticket state only for supported owner accounts with returned state', async () => {
    const wrapper = render()
    for (const patch of [{ type: 'apikey' as const }, { platform: 'gemini' as const }, { codex_ticket_enabled: undefined }]) {
      await wrapper.setProps({ account: { ...account, ...patch } })
      expect(wrapper.find('[data-test="ticket-state"]').exists()).toBe(false)
    }
    await wrapper.setProps({ account, admin: true })
    expect(wrapper.find('[data-test="ticket-state"]').exists()).toBe(false)
  })

  it('does not expose a ticket toggle or force enabled state for legacy Pro responses', async () => {
    const wrapper = render()
    await wrapper.setProps({ account: { ...account, subscription_tier: 'pro', codex_ticket_required: true, codex_ticket_enabled: false } })
    expect(wrapper.find('[role="switch"][aria-label="sharedPool.codexTicket"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="ticket-state"]').text()).toBe('common.disabled')
    expect(wrapper.find('[data-test="ticket-required"]').exists()).toBe(false)
    expect(wrapper.findAllComponents(Toggle)).toHaveLength(1)
    expect(wrapper.emitted('codexTicket')).toBeUndefined()
  })

  it('locks switches and actions while an account operation is pending', async () => {
    const wrapper = render(true)
    for (const button of wrapper.findAll('button')) {
      expect(button.attributes('disabled')).toBeDefined()
      await button.trigger('click')
    }
    for (const toggle of wrapper.findAllComponents(Toggle)) toggle.vm.$emit('update:modelValue', false)
    expect(wrapper.emitted('enable')).toBeUndefined()
    expect(wrapper.emitted('protection')).toBeUndefined()
    expect(wrapper.emitted('codexTicket')).toBeUndefined()
    expect(wrapper.emitted('edit')).toBeUndefined()
    expect(wrapper.emitted('test')).toBeUndefined()
    expect(wrapper.emitted('remove')).toBeUndefined()
  })

  it('locks account controls during quota operations and forwards a completed reset refresh', async () => {
    const wrapper = render()
    const usage = wrapper.getComponent(SharedAccountUsage)
    usage.vm.$emit('busy-change', true)
    await wrapper.vm.$nextTick()
    expect(wrapper.findAll('button').every(button => button.attributes('disabled') !== undefined)).toBe(true)
    expect(usage.props('busy')).toBe(false)
    usage.vm.$emit('busy-change', false)
    usage.vm.$emit('usage-updated')
    await wrapper.vm.$nextTick()
    expect(wrapper.get('[role="switch"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.emitted('usageUpdated')).toHaveLength(1)
  })

  it('retains account actions, earnings, and the active proxy revenue split', async () => {
    const wrapper = render()
    expect(wrapper.text()).toContain('$1.2345')
    expect(wrapper.text()).toContain('$56.7890')
    expect(wrapper.text()).toContain('$8.5000')
    expect(wrapper.get('[data-test="revenue-split-inline"]').text()).toBe('sharedPool.revenueSplitInline: 5%, 1%, 94%')
    for (const [label, event] of [['common.edit', 'edit'], ['sharedPool.test', 'test'], ['sharedPool.remove', 'remove']]) {
      await wrapper.findAll('button').find(button => button.text() === label)!.trigger('click')
      expect(wrapper.emitted(event)).toHaveLength(1)
    }
    await wrapper.setProps({ account: { ...account, proxy_mode: 'custom' } })
    expect(wrapper.get('[data-test="revenue-split-inline"]').text()).toBe('sharedPool.revenueSplitInline: 5%, 0%, 95%')
  })

  it('shows a compact cooldown schedule without overriding a manually disabled state', async () => {
    const wrapper = render()
    await wrapper.setProps({ account: { ...account, enabled: false, daily_cooldown: { enabled: true, start: '23:00', end: '08:00', timezone: 'Asia/Shanghai' } } })
    const cooldown = wrapper.get('[data-test="daily-cooldown-summary"]')
    expect(cooldown.text()).toBe('sharedPool.dailyCooldownSummary: 23:00, 08:00, Asia/Shanghai')
    expect(cooldown.attributes('title')).toBe('sharedPool.dailyCooldownHint')
    expect(wrapper.text()).toContain('sharedPool.disabled')
    expect(wrapper.find('[role="switch"][aria-label="sharedPool.sharing"]').exists()).toBe(false)
    expect(wrapper.emitted('enable')).toBeUndefined()
    wrapper.unmount()
  })

  it('hides the schedule for legacy accounts and explicitly disabled cooldowns', async () => {
    const wrapper = render()
    expect(wrapper.find('[data-test="daily-cooldown-summary"]').exists()).toBe(false)
    await wrapper.setProps({ account: { ...account, daily_cooldown: { enabled: false } } })
    expect(wrapper.find('[data-test="daily-cooldown-summary"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
