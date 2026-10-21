import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ExcelOAuthGrantPanel from '../ExcelOAuthGrantPanel.vue'

const { getState, saveGrant } = vi.hoisted(() => ({ getState: vi.fn(), saveGrant: vi.fn() }))
vi.mock('@/api/admin/excelOAuth', () => ({ getExcelOAuthState: getState, saveExcelOAuthGrant: saveGrant }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../ExcelBPSCredentialStatus.vue', () => ({ default: { props: ['state'], template: '<div>{{ state?.status }}</div>' } }))
vi.mock('../ExcelOAuthAutoAuthorization.vue', () => ({ default: { template: '<div />' } }))

describe('independent Excel OAuth grant', () => {
  beforeEach(() => {
    getState.mockReset().mockResolvedValue({ status: 'unknown', revision: 'rev-1' })
    saveGrant.mockReset().mockResolvedValue({ status: 'not_expired', revision: 'rev-2' })
  })
  it('sends credentials only to the grant API with the loaded revision and clears the secret on success', async () => {
    const wrapper = mount(ExcelOAuthGrantPanel, { props: { accountId: 7 } })
    await flushPromises()
    await wrapper.get('textarea').setValue('{"credentials":{"access_token":"test-token","client_id":"excel"}}')
    await wrapper.get('[data-testid="excel-grant-save"]').trigger('click')
    await flushPromises()
    expect(saveGrant).toHaveBeenCalledWith(7, 'rev-1', { access_token: 'test-token', client_id: 'excel' })
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('')
    expect(wrapper.text()).toContain('not_expired')
    wrapper.unmount()
  })
  it('does not save malformed JSON or retry an outdated revision after a conflict', async () => {
    const wrapper = mount(ExcelOAuthGrantPanel, { props: { accountId: 7 } })
    await flushPromises()
    await wrapper.get('textarea').setValue('[]')
    await wrapper.get('[data-testid="excel-grant-save"]').trigger('click')
    expect(saveGrant).not.toHaveBeenCalled()
    saveGrant.mockRejectedValue({ message: 'grant changed; refresh' })
    await wrapper.get('textarea').setValue('{"access_token":"test-token"}')
    await wrapper.get('[data-testid="excel-grant-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('grant changed; refresh')
    expect(wrapper.get('[data-testid="excel-grant-save"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
  it('ignores an old account response and clears secrets when the dialog closes', async () => {
    let resolveOld!: (value: unknown) => void
    getState.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
    const wrapper = mount(ExcelOAuthGrantPanel, { props: { accountId: 7 } })
    await wrapper.setProps({ accountId: 8 })
    await flushPromises()
    resolveOld({ status: 'revoked', revision: 'old' })
    await flushPromises()
    expect(wrapper.text()).not.toContain('revoked')
    await wrapper.get('textarea').setValue('{"access_token":"test-token"}')
    await wrapper.setProps({ active: false })
    expect((wrapper.get('textarea').element as HTMLTextAreaElement).value).toBe('')
    wrapper.unmount()
  })
})
