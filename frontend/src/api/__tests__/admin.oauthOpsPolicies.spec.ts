import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, enableAutoUnmount } from '@vue/test-utils'
import { oauthOpsPoliciesAPI, parsePolicyIDs, validPolicyTimezone, type OAuthPoolPolicy, type OAuthStaticProxyPolicy } from '../admin/oauthOpsPolicies'
import OAuthPoolPolicyCard from '@/components/admin/operations/OAuthPoolPolicyCard.vue'
import OAuthStaticProxyPolicyCard from '@/components/admin/operations/OAuthStaticProxyPolicyCard.vue'
const { get, put } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get, put } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const pool = (): OAuthPoolPolicy => ({ enabled: false, observe_only: true, source_account_ids: [], source_group_ids: [], target_account_ids: [42], capacity_enabled: true, metric_enabled: false, combination: 'any', capacity_mode: 'available', available_threshold: 0, recovery_available: 1, minimum_samples: 10, metric_threshold: 95, window_seconds: 300, trigger_seconds: 60, recovery_seconds: 60, recovery_action: 'keep', pause_minutes: 10, cooldown_seconds: 60, timezone: 'Asia/Shanghai', revision: 'rev-1' })
const proxy = (): OAuthStaticProxyPolicy => ({ enabled: false, apply_to_new: false, platforms: ['openai'], group_ids: [], account_ids: [], proxy_ids: [7], daily_limit: 1, timezone: 'Asia/Shanghai', revision: 'proxy-rev' })
beforeEach(() => { vi.resetAllMocks(); put.mockResolvedValue({ data: { config: pool() } }) })
describe('OAuth operations real adapters and forms', () => {
  it('reads exact endpoints with cancellation and preserves pool observations', async () => {
    const result = { config: pool(), state: { observation: { available: 0, unknown: 3 } } }
    get.mockResolvedValueOnce({ data: result }); const controller = new AbortController()
    expect(await oauthOpsPoliciesAPI.pool(controller.signal)).toEqual(result)
    expect(get).toHaveBeenCalledWith('/admin/account-ops/oauth-pool-policy', { signal: controller.signal })
  })
  it('saves the selected pool scope through revision CAS and never sends runtime state', async () => {
    get.mockResolvedValue({ data: { config: pool(), state: { phase: 'unknown', observation: { at: 'fixture', total: 3, available: 0, exhausted: 0, unknown: 3, samples: 0 } } } })
    const wrapper = mount(OAuthPoolPolicyCard); await flushPromises()
    await wrapper.get('[data-testid="pool-source_account_ids"]').setValue('10, 11')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(put).toHaveBeenCalledWith('/admin/account-ops/oauth-pool-policy', { ...pool(), source_account_ids: [10, 11] })
    expect(wrapper.get('[data-testid="pool-observation"]').text()).toContain('3')
  })
  it('rejects duplicate and invalid IDs before posting', async () => {
    get.mockResolvedValue({ data: { config: pool() } }); const wrapper = mount(OAuthPoolPolicyCard); await flushPromises()
    await wrapper.get('[data-testid="pool-target_account_ids"]').setValue('42, 42')
    await wrapper.get('form').trigger('submit'); expect(put).not.toHaveBeenCalled()
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()
  })
  it('requires a fresh read after conflict or uncertain write and retains the draft', async () => {
    get.mockResolvedValue({ data: { config: pool() } }); put.mockRejectedValue(new Error('revision conflict'))
    const wrapper = mount(OAuthPoolPolicyCard); await flushPromises(); await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('revision conflict')
    await wrapper.get('form').trigger('submit'); expect(put).toHaveBeenCalledTimes(1)
    await wrapper.get('button[type="button"]').trigger('click'); await flushPromises()
    put.mockResolvedValue({ data: { config: pool() } }); await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(put).toHaveBeenCalledTimes(2)
  })
  it('maintains a credential-free proxy pool and explicit existing-account scope', async () => {
    get.mockResolvedValue({ data: { config: proxy(), pool: [{ id: 7, host: '203.0.113.1', used_today: 1, eligible: false }] } }); put.mockResolvedValue({ data: { config: proxy() } })
    const wrapper = mount(OAuthStaticProxyPolicyCard); await flushPromises()
    await wrapper.get('[data-testid="proxy-account_ids"]').setValue('12 13')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(put).toHaveBeenCalledWith('/admin/account-ops/oauth-static-proxy-policy', { ...proxy(), account_ids: [12, 13] })
    expect(wrapper.text()).toContain('203.0.113.1'); expect(wrapper.find('input[type="password"]').exists()).toBe(false)
  })
  it('validates ID bounds and explicit time zones', () => {
    expect(parsePolicyIDs('')).toEqual([]); expect(parsePolicyIDs('1，2 3')).toEqual([1, 2, 3])
    for (const ids of ['0', '-1', '1 1', 'NaN', '9007199254740992']) expect(parsePolicyIDs(ids)).toBeUndefined()
    expect(validPolicyTimezone('Asia/Shanghai')).toBe(true); expect(validPolicyTimezone('Local')).toBe(false)
  })
})
