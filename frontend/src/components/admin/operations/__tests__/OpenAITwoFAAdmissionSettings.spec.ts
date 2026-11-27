import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import Settings from '../OpenAITwoFAAdmissionSettings.vue'
import { defaultOpenAITwoFAAdmissionConfig } from '@/utils/openaiTwoFAAdmission'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), groups: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get: api.get, put: api.put } }))
vi.mock('@/api/admin/groups', () => ({ getByPlatform: api.groups }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
let wrapper: VueWrapper | undefined
afterEach(() => { wrapper?.unmount(); vi.resetAllMocks() })

describe('2FA admission configuration', () => {
  it('loads on explicit open and keeps admission disabled until the operator saves', async () => {
    api.get.mockResolvedValue({ data: defaultOpenAITwoFAAdmissionConfig() })
    api.groups.mockResolvedValue([{ id: 1, name: 'open', platform: 'openai', status: 'active', is_exclusive: false }, { id: 2, name: 'private', platform: 'openai', status: 'active', is_exclusive: true }])
    wrapper = mount(Settings)
    expect(api.get).not.toHaveBeenCalled()
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(wrapper.find('option[value="1"]').exists()).toBe(true)
    expect(wrapper.find('option[value="2"]').exists()).toBe(false)
    expect(api.put).not.toHaveBeenCalled()
    api.put.mockResolvedValue({ data: defaultOpenAITwoFAAdmissionConfig() })
    await wrapper.get('.btn-primary').trigger('click'); await flushPromises()
    expect(api.put).toHaveBeenCalledWith('/admin/account-ops/token-guard-v2/admission', expect.objectContaining({ enabled: false }))
    expect(wrapper.text()).toContain('common.saved')
  })

  it('rejects enabling without an isolation group and prevents double saving', async () => {
    api.get.mockResolvedValue({ data: defaultOpenAITwoFAAdmissionConfig() }); api.groups.mockResolvedValue([])
    wrapper = mount(Settings)
    await wrapper.get('button').trigger('click'); await flushPromises()
    await wrapper.get('[data-testid="admission-enabled"]').setValue(true)
    await wrapper.get('.btn-primary').trigger('click')
    expect(api.put).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('twoFAAdmission.invalid')
  })

  it('keeps save unavailable on a failed load', async () => {
    api.get.mockRejectedValue(new Error('unavailable')); api.groups.mockResolvedValue([])
    wrapper = mount(Settings)
    await wrapper.get('button').trigger('click'); await flushPromises()
    expect(wrapper.find('.btn-primary').exists()).toBe(false)
    expect(wrapper.text()).toContain('twoFAAdmission.loadFailed')
  })
})
