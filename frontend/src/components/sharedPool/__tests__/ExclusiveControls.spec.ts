import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ExclusiveRedeemDialog from '../ExclusiveRedeemDialog.vue'
import ExclusiveAccountStatus from '../ExclusiveAccountStatus.vue'
import ExclusiveCodeForm from '../ExclusiveCodeForm.vue'
import ExclusiveCodeAdjustDialog from '../ExclusiveCodeAdjustDialog.vue'
import ExclusiveSettingsPanel from '../ExclusiveSettingsPanel.vue'
import ExclusiveCodesPanel from '../ExclusiveCodesPanel.vue'
import ExclusiveGroupsPanel from '../ExclusiveGroupsPanel.vue'
import ExclusiveIdentityDialog from '../ExclusiveIdentityDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import type { SharedAccount } from '@/api/sharedPool'
import type { ExclusiveCode } from '@/api/admin/exclusive'

const mocks = vi.hoisted(() => ({ preview: vi.fn(), redeem: vi.fn(), generate: vi.fn(), adjust: vi.fn(), batch: vi.fn(), settings: vi.fn(), saveSettings: vi.fn(), codes: vi.fn(), privateGroups: vi.fn(), identity: vi.fn() }))
vi.mock('@/api/sharedPool', () => ({ sharedPoolAPI: { exclusivePreview: mocks.preview, exclusiveRedeem: mocks.redeem } }))
vi.mock('@/api/admin/exclusive', () => ({ exclusiveAdminAPI: mocks }))
vi.mock('vue-i18n', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key, te: () => true }) }))
const global = { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, Pagination: true } }
const account = { id: 7, name: 'fixture account', platform: 'openai', has_custom_proxy: true, exclusive: { selected: true, active: false, with_proxy: false, borrow_ready: false } } as SharedAccount
describe('exclusive owner and admin controls', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.preview.mockResolvedValue({ platform: 'openai', tiers: [], with_proxy: false, remaining_activations: 2, validity_days: 30, status: 'active', service_expires_at: '2030-02-01T00:00:00Z' })
    mocks.settings.mockResolvedValue({ enabled: false, quality_rule_ids: { openai: { '*': 2 } } })
    mocks.codes.mockResolvedValue({ items: [], total: 25 })
    mocks.privateGroups.mockResolvedValue({ items: [], total: 25 })
    mocks.saveSettings.mockResolvedValue({}); mocks.identity.mockResolvedValue({})
    mocks.generate.mockResolvedValue([]); mocks.adjust.mockResolvedValue({})
  })
  it.each(['openai', 'anthropic', 'gemini', 'antigravity'])('generates %s codes for every tier without a tier selector', async (platform) => {
    const wrapper = mount(ExclusiveCodeForm, { global })
    await wrapper.get('select').setValue(platform)
    expect(wrapper.text()).not.toContain('sharedPool.exclusive.tiers')
    expect(wrapper.findAll('input[type="checkbox"]')).toHaveLength(1)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.generate).toHaveBeenCalledWith(expect.objectContaining({ platform, tiers: [], with_proxy: true }))
    expect(wrapper.emitted('saved')).toEqual([[[]]])
    wrapper.unmount()
  })
  it('clears a legacy tier restriction only when editing unused code specifications', async () => {
    const code = { id: 3, platform: 'openai', tiers: ['pro'], max_activations: 2, validity_days: 30, with_proxy: true, status: 'unused' } as ExclusiveCode
    const wrapper = mount(ExclusiveCodeAdjustDialog, { props: { ids: [code.id], code }, global })
    await wrapper.get('textarea').setValue('update specification')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.adjust).toHaveBeenLastCalledWith(code.id, { reason: 'update specification', max_activations: 2 })
    await wrapper.get('select').setValue('editSpecs')
    expect(wrapper.text()).not.toContain('sharedPool.exclusive.tiers')
    expect(wrapper.findAll('input[type="checkbox"]')).toHaveLength(1)
    await wrapper.get('input[type="number"]').setValue(60)
    await wrapper.get('input[type="checkbox"]').setValue(false)
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.adjust).toHaveBeenLastCalledWith(code.id, { reason: 'update specification', tiers: [], validity_days: 60, with_proxy: false })
    expect(code.tiers).toEqual(['pro'])
    wrapper.unmount()
  })
  it('requires preview acceptance and reuses the operation key after a failed activation', async () => {
    mocks.redeem.mockRejectedValueOnce(new Error('network unavailable')).mockResolvedValueOnce({ warning: 'proxy warning' })
    const wrapper = mount(ExclusiveRedeemDialog, { props: { account }, global })
    expect(wrapper.get('[data-test="exclusive-redeem"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="exclusive-code"]').setValue('fixture')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(wrapper.text()).toContain('sharedPool.exclusive.sharedExpiry')
    expect(wrapper.get('[data-test="exclusive-redeem"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="exclusive-accept"]').setValue(true)
    await wrapper.get('[data-test="exclusive-redeem"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('network unavailable')
    await wrapper.get('[data-test="exclusive-redeem"]').trigger('click'); await flushPromises()
    expect(mocks.redeem.mock.calls[0][2]).toBe(mocks.redeem.mock.calls[1][2])
    expect(wrapper.emitted('activated')).toEqual([['proxy warning']])
  })
  it.each(['vm2api', 'local'] as const)('resolves %s proxy entitlement in the redeem preview without changing the code', async (executionMode) => {
    const wrapper = mount(ExclusiveRedeemDialog, { props: { account: { ...account, execution_mode: executionMode, has_custom_proxy: false } }, global })
    await wrapper.get('[data-test="exclusive-code"]').setValue('fixture')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    const vm = executionMode === 'vm2api'
    expect(wrapper.text()).toContain(vm ? 'sharedPool.exclusive.withProxy' : 'sharedPool.exclusive.withoutProxy')
    expect(wrapper.text().includes('sharedPool.exclusive.proxyRequired')).toBe(!vm)
    expect(wrapper.text().includes('sharedPool.exclusive.withoutProxy')).toBe(!vm)
    expect(await mocks.preview.mock.results[0]?.value).toMatchObject({ with_proxy: false })
    wrapper.unmount()
  })
  it.each(['vm2api', 'local'] as const)('resolves %s proxy entitlement in the exclusive account status', (executionMode) => {
    const wrapper = mount(ExclusiveAccountStatus, { props: { account: { ...account, execution_mode: executionMode, has_custom_proxy: false, exclusive: { ...account.exclusive!, active: true } } }, global })
    const vm = executionMode === 'vm2api'
    expect(wrapper.text()).toContain(vm ? 'sharedPool.exclusive.withProxy' : 'sharedPool.exclusive.withoutProxy')
    expect(wrapper.text().includes('sharedPool.exclusive.proxyRequired')).toBe(!vm)
    expect(wrapper.text().includes('sharedPool.exclusive.withoutProxy')).toBe(!vm)
    wrapper.unmount()
  })
  it('does not repeat successful delta adjustments when a batch partly fails', async () => {
    mocks.batch.mockResolvedValueOnce({ items: [{ id: 1 }, { id: 2, error: 'locked' }] }).mockResolvedValueOnce({ items: [{ id: 2 }] })
    const wrapper = mount(ExclusiveCodeAdjustDialog, { props: { ids: [1, 2] }, global })
    await wrapper.get('select').setValue('addTimes'); await wrapper.get('textarea').setValue('correction')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('sharedPool.exclusive.failedItems')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.batch.mock.calls[0][0]).toEqual([1, 2]); expect(mocks.batch.mock.calls[1][0]).toEqual([2])
  })
  it('rejects duplicate rule mappings and preserves the platform default when saved', async () => {
    const wrapper = mount(ExclusiveSettingsPanel, { global }); await flushPromises()
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.saveSettings).toHaveBeenCalledWith({ enabled: false, quality_rule_ids: { openai: { '*': 2 } } })
    mocks.saveSettings.mockClear()
    await wrapper.findAll('button').find(button => button.text() === 'sharedPool.exclusive.addRule')!.trigger('click')
    await wrapper.get('[data-test="quality-rule-1"]').setValue('3'); await wrapper.get('form').trigger('submit')
    expect(mocks.saveSettings).not.toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toBe('sharedPool.exclusive.invalidRules')
  })
  it('loads later code and private group pages explicitly', async () => {
    const codes = mount(ExclusiveCodesPanel, { global }); await flushPromises()
    codes.getComponent(Pagination).vm.$emit('update:page', 2); await flushPromises()
    expect(mocks.codes).toHaveBeenLastCalledWith(2, { search: '', status: '' })
    const groups = mount(ExclusiveGroupsPanel, { global }); await flushPromises()
    groups.getComponent(Pagination).vm.$emit('update:page', 2); await flushPromises()
    expect(mocks.privateGroups).toHaveBeenLastCalledWith(2, '')
    expect(groups.text()).toContain('sharedPool.exclusive.privateGroupHint')
  })
  it('combines code platform and remaining filters with search and status across pages', async () => {
    const wrapper = mount(ExclusiveCodesPanel, { global }); await flushPromises()
    await wrapper.get('form input:not([type="checkbox"])').setValue(' fixture ')
    await wrapper.get('[data-test="code-status-filter"]').setValue('active'); await flushPromises()
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2); await flushPromises()
    expect(mocks.codes).toHaveBeenLastCalledWith(2, { search: 'fixture', status: 'active' })
    await wrapper.get('[data-test="code-platform-filter"]').setValue('openai'); await flushPromises()
    expect(mocks.codes).toHaveBeenLastCalledWith(1, { search: 'fixture', status: 'active', platform: 'openai' })
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2); await flushPromises()
    await wrapper.get('[data-test="code-remaining-filter"]').setValue(true); await flushPromises()
    const filters = { search: 'fixture', status: 'active', platform: 'openai', remaining_only: true }
    expect(mocks.codes).toHaveBeenLastCalledWith(1, filters)
    wrapper.getComponent(Pagination).vm.$emit('update:page', 2); await flushPromises()
    expect(mocks.codes).toHaveBeenLastCalledWith(2, filters)
    await wrapper.get('[data-test="code-platform-filter"]').setValue(''); await flushPromises()
    expect(mocks.codes).toHaveBeenLastCalledWith(1, { search: 'fixture', status: 'active', remaining_only: true })
    await wrapper.get('[data-test="code-remaining-filter"]').setValue(false); await flushPromises()
    expect(mocks.codes).toHaveBeenLastCalledWith(1, { search: 'fixture', status: 'active' })
    wrapper.unmount()
  })
  it('requires identity and an audit reason, sending only stable identity fields', async () => {
    const wrapper = mount(ExclusiveIdentityDialog, { props: { account }, global })
    await wrapper.get('form').trigger('submit'); expect(mocks.identity).not.toHaveBeenCalled()
    await wrapper.get('[data-test="identity-chatgpt_account_id"]').setValue(' fixture-account ')
    await wrapper.get('textarea').setValue(' verified ')
    await wrapper.get('form').trigger('submit'); expect(mocks.identity).not.toHaveBeenCalled()
    await wrapper.get('[data-test="identity-chatgpt_user_id"]').setValue(' fixture-user ')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.identity).toHaveBeenCalledWith(7, { chatgpt_account_id: 'fixture-account', chatgpt_user_id: 'fixture-user' }, 'verified')
  })
  it.each([
    ['anthropic', ['account_uuid', 'org_uuid']], ['gemini', ['email', 'project_id']], ['antigravity', ['email', 'project_id']]
  ] as const)('requires the complete stable identity pair for %s', async (platform, fields) => {
    const wrapper = mount(ExclusiveIdentityDialog, { props: { account: { ...account, platform } }, global })
    await wrapper.get('textarea').setValue('verified')
    await wrapper.get(`[data-test="identity-${fields[0]}"]`).setValue('fixture@example.test')
    await wrapper.get('form').trigger('submit'); expect(mocks.identity).not.toHaveBeenCalled()
    await wrapper.get(`[data-test="identity-${fields[1]}"]`).setValue('fixture-id')
    await wrapper.get('form').trigger('submit'); await flushPromises()
    expect(mocks.identity).toHaveBeenCalledWith(7, { [fields[0]]: 'fixture@example.test', [fields[1]]: 'fixture-id' }, 'verified')
  })
})
