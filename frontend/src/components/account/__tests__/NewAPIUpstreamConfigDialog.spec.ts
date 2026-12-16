import { mount, flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Account } from '@/types'
import Dialog from '../NewAPIUpstreamConfigDialog.vue'

const api = vi.hoisted(() => ({
  getNewAPIUpstreamConfig: vi.fn(),
  previewNewAPIUpstreamConfig: vi.fn(),
  saveNewAPIUpstreamConfig: vi.fn(),
  deleteNewAPIUpstreamConfig: vi.fn(),
}))
vi.mock('@/api/admin/accounts', () => api)
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

async function openDialog(ids: number[]) {
  api.getNewAPIUpstreamConfig.mockResolvedValue({
    account_id: 1, configured: false, encryption_key_configured: true, site_url: 'https://example.test',
    accounts: [
      { account_id: 1, name: 'Current' },
      ...ids.map((id, i) => ({ account_id: i + 2, name: 'Peer ' + i, configured_user_id: id })),
    ],
  })
  api.previewNewAPIUpstreamConfig.mockResolvedValue({ wallet: { amount: 0 }, accounts: [] })
  const wrapper = mount(Dialog, {
    props: { show: true, account: { id: 1 } as Account },
    global: { stubs: { BaseDialog: { template: '<section><slot/><slot name="footer"/></section>' } } },
  })
  await flushPromises()
  return wrapper
}

describe('New API saved site authorizations', () => {
  beforeEach(() => vi.clearAllMocks())

  it('preselects one distinct saved identity and includes its peers without supplying a token', async () => {
    const wrapper = await openDialog([7, 7])
    expect(wrapper.get<HTMLSelectElement>('select').element.value).toBe('7')
    expect(wrapper.findAll('select option')).toHaveLength(2)
    await wrapper.get('[data-testid="new-api-preview"]').trigger('click')
    expect(api.previewNewAPIUpstreamConfig).toHaveBeenCalledWith(1, { user_id: 7, account_ids: [1, 2, 3] })
  })

  it('requires an explicit choice when several identities exist and selects only matching peers', async () => {
    const wrapper = await openDialog([7, 9])
    expect(wrapper.get<HTMLSelectElement>('select').element.value).toBe('')
    await wrapper.get('[data-testid="new-api-preview"]').trigger('click')
    expect(api.previewNewAPIUpstreamConfig).not.toHaveBeenCalled()
    await wrapper.get('select').setValue('9')
    await wrapper.get('[data-testid="new-api-preview"]').trigger('click')
    expect(api.previewNewAPIUpstreamConfig).toHaveBeenCalledWith(1, { user_id: 9, account_ids: [1, 3] })
  })

  it('rejects an unsaved identity until a fresh token is entered', async () => {
    const wrapper = await openDialog([7])
    await wrapper.get('[data-testid="new-api-user-id"]').setValue('11')
    await wrapper.get('[data-testid="new-api-preview"]').trigger('click')
    expect(wrapper.get('[role="alert"]').text()).toContain('tokenRequired')
    expect(api.previewNewAPIUpstreamConfig).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="new-api-access-token"]').setValue('test-only')
    await wrapper.get('[data-testid="new-api-preview"]').trigger('click')
    expect(api.previewNewAPIUpstreamConfig).toHaveBeenCalledWith(1, { user_id: 11, account_ids: [1], access_token: 'test-only' })
  })
})
