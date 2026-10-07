import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import QualityAdmissionPanel from '../QualityAdmissionPanel.vue'
import QualityAdmissionRecords from '../QualityAdmissionRecords.vue'
import type { QualityAdmissionPolicy, QualityAdmissionSnapshot } from '@/api/admin/qualityAdmission'

const mocks = vi.hoisted(() => ({ list: vi.fn(), load: vi.fn(), save: vi.fn(), remove: vi.fn(), groups: vi.fn(), models: vi.fn() }))
vi.mock('vue-i18n', async original => ({ ...await original<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key, te: () => true }) }))
vi.mock('@/api/admin/qualityAdmission', async original => ({ ...await original<typeof import('@/api/admin/qualityAdmission')>(), listQualityAdmissionRules: mocks.list, getQualityAdmissionRule: mocks.load, saveQualityAdmissionRule: mocks.save, deleteQualityAdmissionRule: mocks.remove }))
vi.mock('@/api/admin/groups', () => ({ getAllIncludingInactive: mocks.groups, getModelAllowlistCandidates: mocks.models }))

function policy(): QualityAdmissionPolicy {
  return { id: 1, name: 'Rule one', source_group_id: 35, failure_mode: 'original', failure_group_id: 0, precheck_enabled: false, match_group_ids: [], revision: 1, generation: 1, enabled: false, target_group_id: 31, membership_mode: 'append', max_members: 10, required_passes: 15, max_attempts: 30, interval_seconds: 15, timeout_seconds: 60, standby_ttl_seconds: 3600, continuous_check_enabled: false, continuous_check_interval_seconds: 3600, continuous_max_attempts: 0, model_id: 'native-test', prompt: 'Question', expected_answer: '21', reasoning_effort: 'medium', judge: { group_id: 32, model_id: 'judge', prompt: 'Grade answer' } }
}
function initialSnapshot(): QualityAdmissionSnapshot {
  return { policy: policy(), summary: { members: 2, managed_members: 1, standby: 3, checking: 4, failed: 1 }, items: [], total: 0, page: 1, page_size: 20 }
}
let server: QualityAdmissionSnapshot
let wrapper: ReturnType<typeof mount<typeof QualityAdmissionPanel>> | undefined
function render() { wrapper = mount(QualityAdmissionPanel, { global: { stubs: { Teleport: true } } }); return wrapper }
beforeEach(() => {
  vi.resetAllMocks()
  server = initialSnapshot()
  mocks.list.mockImplementation(async () => ({ items: [structuredClone(server.policy)], defaults: { ...policy(), id: 0, revision: 0 } }))
  mocks.load.mockImplementation(async () => structuredClone(server))
  mocks.save.mockImplementation(async (body: QualityAdmissionPolicy) => {
    server.policy = { ...body, revision: body.revision + 1 }
    return structuredClone(server.policy)
  })
  mocks.groups.mockResolvedValue([
    { id: 31, name: 'Preferred', platform: 'openai', subscription_type: 'standard', status: 'active' },
    { id: 32, name: 'Grader', platform: 'anthropic', subscription_type: 'standard', status: 'active' },
    { id: 33, name: 'Subscription', platform: 'openai', subscription_type: 'subscription', status: 'active' },
    { id: 34, name: 'Inactive', platform: 'openai', subscription_type: 'standard', status: 'inactive' },
    { id: 35, name: 'Pending', platform: 'openai', subscription_type: 'standard', status: 'active' }
  ])
  mocks.models.mockResolvedValue(['candidate'])
})
afterEach(() => wrapper?.unmount())

describe('quality admission configuration', () => {
  it('loads a disabled rule and all groups without starting checks or writes', async () => {
    const page = render(); await flushPromises()
    expect(mocks.list).toHaveBeenCalledTimes(1)
    expect(mocks.load).toHaveBeenCalledWith(1, 1, 20)
    expect(mocks.groups).toHaveBeenCalledTimes(1)
    expect(mocks.save).not.toHaveBeenCalled()
    expect(page.get<HTMLInputElement>('[data-testid="admission-enabled"]').element.checked).toBe(false)
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('10')
    expect(page.get('[data-testid="admission-target"]').findAll('option').map(option => option.attributes('value'))).toEqual(['0', '31', '35'])
    expect(page.get('[data-testid="admission-source"]').findAll('option').map(option => option.attributes('value'))).toEqual(['0', '31', '35'])
    expect(page.get('[data-testid="admission-judge-group"]').findAll('option').map(option => option.attributes('value'))).toEqual(['0', '31', '32', '33', '35'])
  })

  it.each(['append', 'replace'] as const)('saves an editable capacity and %s membership mode with the loaded revision', async mode => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_members"]').setValue(23)
    await page.get('[data-testid="admission-required_passes"]').setValue(17)
    await page.get(`[data-testid="admission-${mode}"]`).setValue(true)
    await page.get('[data-testid="admission-enabled"]').setValue(true)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ revision: 1, max_members: 23, required_passes: 17, membership_mode: mode, enabled: true }))
    expect(page.get('[data-testid="admission-persisted-state"]').text()).toBe('qualityAdmission.enabledState')
  })

  it('configures continuous preferred-group checks without changing initial admission thresholds', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-continuous-check"]').setValue(true)
    await page.get('[data-testid="admission-continuous_check_interval_seconds"]').setValue(7200)
    await page.get('[data-testid="admission-continuous_max_attempts"]').setValue(5)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({
      continuous_check_enabled: true,
      continuous_check_interval_seconds: 7200,
      continuous_max_attempts: 5,
      required_passes: 15
    }))
  })

  it('labels preferred re-checking and downgraded-to-pending candidates distinctly', async () => {
    server.items = [
      { rule_id: 1, account_id: 1, account_name: 'Preferred account', shared: false, status: 'continuous_checking', consecutive_passes: 15, attempts: 1, reason: '', updated_at: '' },
      { rule_id: 1, account_id: 2, account_name: 'Downgraded account', shared: true, status: 'continuous_failed', consecutive_passes: 0, attempts: 2, reason: 'incorrect', updated_at: '' }
    ]
    const page = render(); await flushPromises()
    expect(page.text()).toContain('qualityAdmission.statuses.continuous_checking')
    expect(page.text()).toContain('qualityAdmission.statuses.continuous_failed')
  })

  it.each([0, 65, 2.5])('rejects an unsafe capacity %s', async capacity => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_members"]').setValue(capacity)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).not.toHaveBeenCalled()
    expect(page.text()).toContain('qualityAdmission.invalidRange')
  })

  it('rejects too few attempts and incomplete enabled settings', async () => {
    server.policy.judge = null
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_attempts"]').setValue(3)
    await page.get('form').trigger('submit')
    expect(page.text()).toContain('qualityAdmission.invalidAttempts')
    await page.get('[data-testid="admission-max_attempts"]').setValue(30)
    await page.get('[data-testid="admission-enabled"]').setValue(true)
    await page.get('form').trigger('submit')
    expect(page.text()).toContain('qualityAdmission.missingConfig')
    expect(mocks.save).not.toHaveBeenCalled()
  })

  it('preserves the draft and persisted state when saving fails', async () => {
    const page = render(); await flushPromises()
    mocks.save.mockRejectedValueOnce(new Error('Temporary failure'))
    await page.get('[data-testid="admission-max_members"]').setValue(27)
    await page.get('[data-testid="admission-enabled"]').setValue(true)
    await page.get('form').trigger('submit'); await flushPromises()
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('27')
    expect(page.get<HTMLInputElement>('[data-testid="admission-enabled"]').element.checked).toBe(true)
    expect(page.get('[data-testid="admission-persisted-state"]').text()).toBe('qualityAdmission.disabledState')
    expect(page.text()).toContain('Temporary failure')
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenLastCalledWith(expect.objectContaining({ max_members: 27, revision: 1 }))
  })

  it('builds the initially empty grader using the existing default grading prompt', async () => {
    server.policy.judge = null
    const page = render(); await flushPromises()
    expect(page.get<HTMLTextAreaElement>('[data-testid="admission-judge-prompt"]').element.value).toBe('qualityOps.defaultJudgePrompt')
    await page.get('[data-testid="admission-judge-group"]').setValue(32)
    await page.get('[data-testid="admission-enabled"]').setValue(true)
    await page.get('form').trigger('submit')
    expect(mocks.save).not.toHaveBeenCalled()
    await page.get('[data-testid="admission-judge-model"]').setValue('judge')
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({ judge: { group_id: 32, model_id: 'judge', prompt: 'qualityOps.defaultJudgePrompt' } }))
  })

  it('retains the draft on a revision conflict until explicitly reloading the server policy', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_members"]').setValue(27)
    mocks.save.mockRejectedValueOnce({ status: 409, reason: 'QUALITY_ADMISSION_REVISION', message: 'Revision conflict' })
    await page.get('form').trigger('submit'); await flushPromises()
    expect(page.text()).toContain('qualityAdmission.conflict')
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('27')
    expect(page.get<HTMLButtonElement>('[data-testid="admission-save"]').element.disabled).toBe(true)
    server.policy = { ...server.policy, max_members: 12, revision: 2 }
    await page.get('[data-testid="admission-reload-policy"]').trigger('click'); await flushPromises()
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('12')
    await page.get('form').trigger('submit'); await flushPromises()
    expect(mocks.save).toHaveBeenLastCalledWith(expect.objectContaining({ max_members: 12, revision: 2 }))
  })

  it('prevents duplicate submissions while a save is pending', async () => {
    const page = render(); await flushPromises()
    let finish!: (value: QualityAdmissionPolicy) => void
    mocks.save.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    await page.get('form').trigger('submit')
    await page.get('form').trigger('submit')
    expect(mocks.save).toHaveBeenCalledTimes(1)
    expect(page.get('fieldset').attributes('disabled')).toBeDefined()
    finish(policy()); await flushPromises()
    expect(page.get<HTMLButtonElement>('[data-testid="admission-save"]').element.disabled).toBe(false)
  })

  it('refreshes status without overwriting unsaved configuration or sending writes', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_members"]').setValue(19)
    await page.get('[data-testid="admission-refresh"]').trigger('click'); await flushPromises()
    expect(mocks.load).toHaveBeenCalledTimes(2)
    expect(mocks.save).not.toHaveBeenCalled()
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('19')
  })

  it('detects a newer server revision during a read-only refresh', async () => {
    const page = render(); await flushPromises()
    await page.get('[data-testid="admission-max_members"]').setValue(19)
    server.policy = { ...server.policy, revision: 2, max_members: 12 }
    await page.get('[data-testid="admission-refresh"]').trigger('click'); await flushPromises()
    expect(page.text()).toContain('qualityAdmission.conflict')
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('19')
    await page.get('form').trigger('submit')
    expect(mocks.save).not.toHaveBeenCalled()
  })

  it('allows retry after initial loading fails and shows an empty state', async () => {
    mocks.load.mockRejectedValueOnce(new Error('Unavailable'))
    const page = render(); await flushPromises()
    expect(page.find('form').exists()).toBe(false)
    expect(page.text()).toContain('Unavailable')
    await page.get('[data-testid="admission-refresh"]').trigger('click'); await flushPromises()
    expect(page.find('form').exists()).toBe(true)
    expect(page.text()).toContain('qualityAdmission.empty')
  })

  it('loads candidate pages from the server while retaining the current draft', async () => {
    server.total = 25
    server.items = [{ rule_id: 1, account_id: 1, account_name: 'Shared account', shared: true, status: 'checking', consecutive_passes: 7, attempts: 9, reason: 'native result', updated_at: '' }]
    const page = render(); await flushPromises()
    expect(page.text()).toContain('Shared account')
    expect(page.text()).toContain('qualityAdmission.shared')
    await page.get('[data-testid="admission-max_members"]').setValue(18)
    server.page = 2
    server.items = [{ ...server.items[0], account_id: 22, account_name: 'Page two', status: 'standby' }]
    page.getComponent(QualityAdmissionRecords).vm.$emit('page', 2)
    await flushPromises()
    expect(mocks.load).toHaveBeenLastCalledWith(1, 2, 20)
    expect(page.text()).toContain('Page two')
    expect(page.text()).not.toContain('Shared account')
    expect(page.get<HTMLInputElement>('[data-testid="admission-max_members"]').element.value).toBe('18')
  })
})
