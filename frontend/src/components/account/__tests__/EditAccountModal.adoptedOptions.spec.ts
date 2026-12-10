import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import EditAccountModal from '../EditAccountModal.vue'
import AccountAdoptedOptions from '../AccountAdoptedOptions.vue'
import type { Account } from '@/types'
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn(), showInfo: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: true, isObserver: false }) }))
const { update } = vi.hoisted(() => ({ update: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: {
  accounts: { update, getManagementCapabilities: vi.fn().mockResolvedValue({}), checkMixedChannelRisk: vi.fn().mockResolvedValue({ has_risk: false }) },
  settings: { getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false, providers: [] }), getSettings: vi.fn().mockResolvedValue({}) },
  tlsFingerprintProfiles: { list: vi.fn().mockResolvedValue([]) }
} }))
vi.mock('@/api/admin/accounts', () => ({ getAntigravityDefaultModelMapping: vi.fn() }))
vi.mock('vue-i18n', async () => ({ ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'), useI18n: () => ({ t: (key: string) => key }) }))
const account = (id: number, extra: Record<string, unknown> = {}): Account => ({ id, name: `Account ${id}`, platform: 'anthropic', type: 'apikey',
  credentials: { api_key: 'fixture-key', base_url: 'https://example.test' }, extra, concurrency: 1, priority: 1, rate_multiplier: 1, status: 'active', group_ids: [] } as unknown as Account)
beforeEach(() => { update.mockReset().mockResolvedValue(account(2)) })
describe('account option draft ownership', () => {
  it('round-trips video paths and disables a saved pool guard when pool mode is switched off', async () => {
    const fixture = { ...account(1), platform: 'openai', credentials: { api_key: 'fixture', base_url: 'https://example.test', openai_capabilities: ['videos'], openai_video_create_path: '/v1/videos/generations', pool_mode: true, pool_error_guard: { enabled: true, threshold_percent: 90, window_minutes: 5, min_samples: 20 } } } as unknown as Account
    const wrapper = mount(EditAccountModal, { props: { show: true, account: fixture, proxies: [], groups: [] }, global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
      UpstreamCostGuardCard: true, AccountPlatformSwitch: true, ModelCapabilitiesFields: true, Select: true,
      Icon: true, PlatformIcon: true, GroupSelector: true, ProxySelector: true, ModelWhitelistSelector: true, NewFeatureBadge: true
    } } })
    await flushPromises()
    expect(wrapper.getComponent(AccountAdoptedOptions).props('modelValue')).toMatchObject({ openai_video_create_path: '/v1/videos/generations' })
    await wrapper.get('[data-testid="openai-video-create-path"]').setValue('/v1/videos')
    const pool = wrapper.findAll('button').find(button => button.element.parentElement?.querySelector('label')?.textContent?.trim() === 'admin.accounts.poolMode')!
    await pool.trigger('click')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update.mock.lastCall?.[1].credentials).toMatchObject({ openai_video_create_path: '/v1/videos', pool_mode: false, pool_error_guard: { enabled: false } })
    wrapper.unmount()
  })
  it('resets touched raw and other adopted options when the open editor switches account', async () => {
    const wrapper = mount(EditAccountModal, { props: { show: true, account: account(1), proxies: [], groups: [] }, global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
      UpstreamCostGuardCard: true, AccountPlatformSwitch: true, ModelCapabilitiesFields: true, Select: true,
      Icon: true, PlatformIcon: true, GroupSelector: true, ProxySelector: true, ModelWhitelistSelector: true, NewFeatureBadge: true
    } } })
    await flushPromises()
    wrapper.getComponent(AccountAdoptedOptions).vm.$emit('update:modelValue', { anthropic_payload_passthrough: true, anthropic_payload_passthrough_modified: true })
    await flushPromises()
    expect(wrapper.getComponent(AccountAdoptedOptions).props('modelValue')).toHaveProperty('anthropic_payload_passthrough_modified', true)
    await wrapper.setProps({ account: account(2, { anthropic_passthrough: true }) }); await flushPromises()
    expect(wrapper.getComponent(AccountAdoptedOptions).props('modelValue')).toHaveProperty('anthropic_payload_passthrough', false)
    expect(wrapper.getComponent(AccountAdoptedOptions).props('modelValue')).not.toHaveProperty('anthropic_payload_passthrough_modified')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(update).toHaveBeenCalledWith(2, expect.objectContaining({ extra: expect.not.objectContaining({ anthropic_payload_passthrough: true }) }))
    wrapper.unmount()
  })
})
