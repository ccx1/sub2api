import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import QualityAdmissionPanel from '../QualityAdmissionPanel.vue'
import QualityAdmissionRecords from '../QualityAdmissionRecords.vue'
import type { QualityAdmissionPolicy, QualityAdmissionSnapshot } from '@/api/admin/qualityAdmission'

const mocks = vi.hoisted(() => ({ list: vi.fn(), load: vi.fn(), save: vi.fn(), remove: vi.fn(), groups: vi.fn(), models: vi.fn() }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key, te: () => true }) }))
vi.mock('@/api/admin/qualityAdmission', async original => ({ ...await original<typeof import('@/api/admin/qualityAdmission')>(), listQualityAdmissionRules: mocks.list, getQualityAdmissionRule: mocks.load, saveQualityAdmissionRule: mocks.save, deleteQualityAdmissionRule: mocks.remove }))
vi.mock('@/api/admin/groups', () => ({ getAllIncludingInactive: mocks.groups, getModelAllowlistCandidates: mocks.models }))

function policy(id = 1): QualityAdmissionPolicy {
  return { id, name: `Rule ${id}`, revision: 1, generation: 1, enabled: false, source_group_id: 11, target_group_id: 12, failure_mode: 'original', failure_group_id: 0, precheck_enabled: false, match_group_ids: [], membership_mode: 'append', max_members: 10, required_passes: 15, max_attempts: 45, interval_seconds: 30, timeout_seconds: 120, standby_ttl_seconds: 3600, continuous_check_enabled: false, continuous_check_interval_seconds: 3600, continuous_max_attempts: 0, model_id: 'test', prompt: 'Question', expected_answer: '21', reasoning_effort: 'medium', judge: { group_id: 14, model_id: 'judge', prompt: 'Grade the answer' } }
}
function snapshot(rule: QualityAdmissionPolicy, page = 1): QualityAdmissionSnapshot {
  return { policy: structuredClone(rule), summary: { members: 1, managed_members: 1, standby: 2, checking: 3, failed: 4 }, items: [], total: 25, page, page_size: 20 }
}
let rules: QualityAdmissionPolicy[]
let wrapper: ReturnType<typeof mount<typeof QualityAdmissionPanel>> | undefined
function render() { wrapper = mount(QualityAdmissionPanel, { global: { stubs: { Teleport: true } } }); return wrapper }
beforeEach(() => {
  vi.resetAllMocks()
  rules = [policy(), { ...policy(2), source_group_id: 13, max_members: 17 }]
  mocks.list.mockImplementation(async () => ({ items: structuredClone(rules), defaults: { ...policy(0), revision: 0, name: 'New rule', source_group_id: 0, target_group_id: 0, judge: null, model_id: '' } }))
  mocks.load.mockImplementation(async (id: number, page = 1) => snapshot(rules.find(rule => rule.id === id)!, page))
  mocks.save.mockImplementation(async (body: QualityAdmissionPolicy) => {
    const saved = { ...structuredClone(body), id: body.id || 3, revision: body.revision + 1 }
    const index = rules.findIndex(rule => rule.id === saved.id)
    if (index < 0) rules.push(saved)
    else rules[index] = saved
    return structuredClone(saved)
  })
  mocks.remove.mockImplementation(async (id: number) => { rules = rules.filter(rule => rule.id !== id) })
  mocks.groups.mockResolvedValue([11, 12, 13, 14].map(id => ({ id, name: `Group ${id}`, status: 'active', platform: id === 14 ? 'anthropic' : 'openai', subscription_type: 'standard' })))
  mocks.models.mockResolvedValue(['candidate'])
})
afterEach(() => wrapper?.unmount())

describe('quality admission rule management', () => {
  it('selects rules independently, resets pages and sends edits only to the selected rule', async () => {
    const page = render(); await flushPromises()
    page.getComponent(QualityAdmissionRecords).vm.$emit('page', 2); await flushPromises()
    expect(mocks.load).toHaveBeenLastCalledWith(1, 2, 20)
    await page.get('[data-testid="admission-rule-2"]').trigger('click'); await flushPromises()
    expect(mocks.load).toHaveBeenLastCalledWith(2, 1, 20)
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('17')
    await page.get('[data-testid="admission-max_members"]').setValue(24)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ id: 2, revision: 1, max_members: 24 }))
    expect(rules[0].max_members).toBe(10)
    expect(page.getComponent(QualityAdmissionRecords).props('page')).toBe(1)
  })

  it('protects unsaved edits when switching and requires an explicit discard', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_members"]').setValue(24)
    await page.get('[data-testid="admission-rule-2"]').trigger('click'); await flushPromises()
    expect(mocks.load).toHaveBeenCalledTimes(1)
    expect(page.text()).toContain('qualityAdmission.unsavedHint')
    await page.get('[data-testid="admission-keep-editing"]').trigger('click')
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('24')
    await page.get('[data-testid="admission-rule-2"]').trigger('click'); await flushPromises()
    await page.get('[data-testid="admission-discard-switch"]').trigger('click'); await flushPromises()
    expect(mocks.load).toHaveBeenLastCalledWith(2, 1, 20)
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('17')
    expect(mocks.save).not.toHaveBeenCalled()
  })

  it('starts from server defaults with no rules and creates an incomplete disabled draft', async () => {
    rules = []
    const page = render(); await flushPromises()
    expect(page.find('form').exists()).toBe(false)
    expect(page.text()).toContain('qualityAdmission.noRules')
    expect(mocks.load).not.toHaveBeenCalled()
    await page.get('[data-testid="admission-new"]').trigger('click'); await flushPromises()
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('10')
    expect(page.get<HTMLInputElement>('[data-testid="admission-required_passes"]').element.value).toBe('15')
    expect(page.get<HTMLInputElement>('[data-testid="admission-enabled"]').element.checked).toBe(false)
    await page.get('[data-testid="admission-name"]').setValue('Shared Pro precheck')
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ id: 0, revision: 0, name: 'Shared Pro precheck', enabled: false, source_group_id: 0, target_group_id: 0, judge: null }))
    expect(page.find('[data-testid="admission-rule-3"]').exists()).toBe(true)
    expect(mocks.load).toHaveBeenLastCalledWith(3, 1, 20)
  })

  it('keeps a new draft and asks before replacing it with another rule or new draft', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-new"]').trigger('click'); await flushPromises()
    await page.get('[data-testid="admission-name"]').setValue('Unsaved rule')
    await page.get('[data-testid="admission-new"]').trigger('click'); await flushPromises()
    expect(page.text()).toContain('qualityAdmission.unsavedHint')
    await page.get('[data-testid="admission-keep-editing"]').trigger('click')
    expect(page.get<HTMLInputElement>('[data-testid="admission-name"]').element.value).toBe('Unsaved rule')
  })

  it('saves precheck matching and original failure routing without changing existing grouping APIs', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-precheck"]').setValue(true)
    await page.get('[data-testid="admission-match-13"]').setValue(true)
    await page.get('[data-testid="admission-enabled"]').setValue(true)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ precheck_enabled: true, match_group_ids: [13], source_group_id: 11, target_group_id: 12, failure_mode: 'original', failure_group_id: 0 }))
    expect(page.text()).toContain('qualityAdmission.precheckHint')
    expect(page.find('[data-testid="admission-failure-group"]').exists()).toBe(false)
  })

  it('saves an explicit failure destination and rejects overlapping routing groups', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-failure-mode"]').setValue('group')
    await page.get('[data-testid="admission-failure-group"]').setValue(11)
    await page.get('form').trigger('submit')
    expect(page.text()).toContain('qualityAdmission.distinctGroups')
    expect(mocks.save).not.toHaveBeenCalled()
    await page.get('[data-testid="admission-failure-group"]').setValue(13)
    await page.get('[data-testid="admission-replace"]').setValue(true)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ failure_mode: 'group', failure_group_id: 13, membership_mode: 'replace' }))
  })

  it('keeps migrated rules paused until routing is completed', async () => {
    rules[0].source_group_id = 0
    const page = render(); await flushPromises()
    expect(page.text()).toContain('qualityAdmission.legacyHint')
    expect(page.get('[data-testid="admission-persisted-state"]').text()).toBe('qualityAdmission.disabledState')
    await page.get('[data-testid="admission-enabled"]').setValue(true)
    await page.get('form').trigger('submit')
    expect(page.text()).toContain('qualityAdmission.missingRouting')
    expect(mocks.save).not.toHaveBeenCalled()
    await page.get('[data-testid="admission-source"]').setValue(11)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ enabled: true, source_group_id: 11 }))
  })

  it('pauses the current rule before deletion and deletes with the saved revision', async () => {
    rules[0].enabled = true
    const page = render(); await flushPromises()
    expect(page.get<HTMLButtonElement>('[data-testid="admission-delete"]').element.disabled).toBe(true)
    await page.get('[data-testid="admission-pause"]').trigger('click'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ id: 1, enabled: false, revision: 1 }))
    await page.get('[data-testid="admission-delete"]').trigger('click'); await flushPromises()
    expect(mocks.remove).not.toHaveBeenCalled()
    await page.get('[data-testid="admission-confirm-delete"]').trigger('click'); await flushPromises()
    expect(mocks.remove).toHaveBeenCalledWith(1, 2)
    expect(page.find('[data-testid="admission-rule-1"]').exists()).toBe(false)
    expect(mocks.load).toHaveBeenLastCalledWith(2, 1, 20)
  })

  it('retains a rule and its error when the backend rejects deletion of owned memberships', async () => {
    const page = render(); await flushPromises()
    mocks.remove.mockRejectedValueOnce({ status: 409, reason: 'QUALITY_ADMISSION_DELETE_PENDING', message: 'Membership changes still owned' })
    await page.get('[data-testid="admission-delete"]').trigger('click'); await flushPromises()
    await page.get('[data-testid="admission-confirm-delete"]').trigger('click'); await flushPromises()
    expect(page.text()).toContain('Membership changes still owned')
    expect(page.find('[data-testid="admission-rule-1"]').exists()).toBe(true)
    expect(page.get<HTMLInputElement>('[data-testid="admission-name"]').element.value).toBe('Rule 1')
  })

  it('reports source/capacity business conflicts without pretending they are revision conflicts', async () => {
    const page = render(); await flushPromises()
    mocks.save.mockRejectedValueOnce({ status: 409, reason: 'QUALITY_ADMISSION_CAPACITY_CONFLICT', message: 'Target capacities must match' })
    await page.get('[data-testid="admission-max_members"]').setValue(25)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(page.text()).toContain('Target capacities must match')
    expect(page.find('[data-testid="admission-reload-policy"]').exists()).toBe(false)
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('25')
    expect(page.get<HTMLButtonElement>('[data-testid="admission-save"]').element.disabled).toBe(false)
  })

  it('ignores a stale detail response after switching to another rule', async () => {
    let finish!: (value: QualityAdmissionSnapshot) => void
    mocks.load.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-rule-2"]').trigger('click'); await flushPromises()
    finish(snapshot(rules[0])); await flushPromises()
    expect(page.get<HTMLInputElement>('[data-testid="admission-name"]').element.value).toBe('Rule 2')
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('17')
  })

  it('preserves a draft but blocks writes if a refresh shows that the rule was deleted', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_members"]').setValue(25)
    rules = rules.filter(rule => rule.id !== 1)
    await page.get('[data-testid="admission-refresh"]').trigger('click'); await flushPromises()
    expect(page.text()).toContain('qualityAdmission.ruleRemoved')
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('25')
    await page.get('form').trigger('submit')
    expect(mocks.save).not.toHaveBeenCalled()
  })
})
