import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import GroupUsagePolicySettings from '../GroupUsagePolicySettings.vue'
import { groupsAPI, type GroupUsagePolicy, type GroupUsagePolicyUser } from '@/api/admin/groups'

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get: mocks.get, put: mocks.put, post: mocks.post } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: mocks.showSuccess }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key }),
}))

const config: GroupUsagePolicy = { enabled: true, window_days: 30, threshold_m: 100, qualified_rate: 0.5, idle_days: 30, assessment_days: 30 }
const status: GroupUsagePolicyUser = {
  tokens: 100000000, qualified: true, hidden: true, last_used_at: null, restored_at: null,
  grace_started_at: '2026-12-09T00:00:00Z', rate_multiplier: 0.4,
  assessment_days: 30, assessment_override_days: null, assessment_deadline: '2027-01-08T00:00:00Z',
  assessment_passed: false, in_assessment: false, hidden_reason: 'assessment_failed',
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}
const wrappers: ReturnType<typeof mount>[] = []
function mountSettings() {
  const wrapper = mount(GroupUsagePolicySettings, { props: { groupId: 41, baseRate: 1 } })
  wrappers.push(wrapper)
  return wrapper
}
const selector = (field: string) => `[data-testid="usage-policy-${field}"]`

describe('GroupUsagePolicySettings through the real API adapter', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.get.mockImplementation(async (path: string) => ({ data: path.includes('/users/') ? { ...status } : { ...config } }))
    mocks.put.mockImplementation(async (path, body) => ({ data: path.includes('/users/')
      ? { ...status, assessment_days: body.assessment_days ?? 30, assessment_override_days: body.assessment_days }
      : { ...body, enabled_at: '2026-12-09T00:00:00Z' } }))
    mocks.post.mockResolvedValue({ data: { restored: true } })
  })
  afterEach(() => { wrappers.splice(0).forEach((wrapper) => wrapper.unmount()) })

  it('loads configuration, saves all fields independently and sends the expected HTTP contract', async () => {
    const pending = deferred<{ data: GroupUsagePolicy }>()
    mocks.get.mockReturnValueOnce(pending.promise)
    const submit = vi.fn()
    const host = defineComponent({
      components: { GroupUsagePolicySettings }, setup: () => ({ submit }),
      template: '<form @submit.prevent="submit"><GroupUsagePolicySettings :group-id="41" :base-rate="1" /></form>',
    })
    const wrapper = mount(host)
    wrappers.push(wrapper)
    expect(mocks.get).toHaveBeenCalledWith('/admin/groups/41/usage-policy')
    expect(wrapper.get<HTMLButtonElement>(selector('save')).element.disabled).toBe(true)
    expect(wrapper.get<HTMLButtonElement>(selector('enabled')).element.disabled).toBe(true)
    pending.resolve({ data: config })
    await flushPromises()
    await wrapper.get(selector('window')).setValue('7')
    await wrapper.get(selector('threshold')).setValue('1.25')
    await wrapper.get(selector('rate')).setValue('0')
    await wrapper.get(selector('idle')).setValue('0')
    await wrapper.get(selector('save')).trigger('click')
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledWith('/admin/groups/41/usage-policy', {
      enabled: true, window_days: 7, threshold_m: 1.25, qualified_rate: 0, idle_days: 0,
      assessment_days: 30,
    })
    expect(submit).not.toHaveBeenCalled()
    expect(mocks.showSuccess).toHaveBeenCalledWith('admin.groups.usagePolicy.saved')
  })

  it('requires a successful reload after failure and preserves edits when saving fails', async () => {
    mocks.get.mockRejectedValueOnce(new Error('unavailable'))
    const wrapper = mountSettings()
    await flushPromises()
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.loadFailed')
    expect(wrapper.get<HTMLButtonElement>(selector('save')).element.disabled).toBe(true)
    await wrapper.get(selector('retry')).trigger('click')
    await flushPromises()
    await wrapper.get(selector('threshold')).setValue('250')
    mocks.put.mockRejectedValueOnce(new Error('unavailable'))
    await wrapper.get(selector('save')).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.saveFailed')
    expect(wrapper.get<HTMLInputElement>(selector('threshold')).element.value).toBe('250')
  })

  it('validates every boundary, honors a reduced original multiplier and preserves explicit false', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    const save = wrapper.get<HTMLButtonElement>(selector('save'))
    const invalidValues: Record<string, string[]> = {
      window: ['', '0', '366', '1.5'], threshold: ['', '0', '-1', '1000001', 'Infinity'],
      rate: ['', '-1', '1.001', 'NaN'], idle: ['', '-1', '3651', '1.5'],
      assessment: ['-1', '3651', '1.5', ''],
    }
    const defaults: Record<string, string> = { window: '30', threshold: '100', rate: '0.5', idle: '30', assessment: '30' }
    for (const [field, values] of Object.entries(invalidValues)) {
      for (const value of values) {
        await wrapper.get(selector(field)).setValue(value)
        expect(save.element.disabled, `${field}=${value}`).toBe(true)
      }
      await wrapper.get(selector(field)).setValue(defaults[field])
    }
    for (const [field, value] of Object.entries({ window: '365', threshold: '1000000', rate: '1', idle: '3650' })) {
      await wrapper.get(selector(field)).setValue(value)
    }
    expect(save.element.disabled).toBe(false)
    await wrapper.setProps({ baseRate: 0.2 })
    expect(save.element.disabled).toBe(true)
    await wrapper.get(selector('rate')).setValue('0.1')
    await wrapper.get(selector('assessment')).setValue('0')
    await wrapper.get(selector('enabled')).trigger('click')
    await save.trigger('click')
    await flushPromises()
    expect(mocks.put).toHaveBeenLastCalledWith('/admin/groups/41/usage-policy', {
      enabled: false, window_days: 365, threshold_m: 1000000, qualified_rate: 0.1, idle_days: 3650,
      assessment_days: 0,
    })
  })

  it('suppresses duplicate saves and ignores an old save after the editor changes group', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    const pending = deferred<{ data: GroupUsagePolicy }>()
    mocks.put.mockReturnValueOnce(pending.promise)
    await wrapper.get(selector('save')).trigger('click')
    await wrapper.get(selector('save')).trigger('click')
    expect(mocks.put).toHaveBeenCalledTimes(1)
    await wrapper.setProps({ groupId: 42 })
    await flushPromises()
    pending.resolve({ data: { ...config, threshold_m: 777 } })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>(selector('threshold')).element.value).toBe('100')
    expect(mocks.showSuccess).not.toHaveBeenCalled()
  })

  it('ignores old loads and reloads after the editor is reopened', async () => {
    const pending = deferred<{ data: GroupUsagePolicy }>()
    mocks.get.mockReturnValueOnce(pending.promise)
    const wrapper = mountSettings()
    await wrapper.setProps({ groupId: 42 })
    await flushPromises()
    pending.resolve({ data: { ...config, threshold_m: 888 } })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>(selector('threshold')).element.value).toBe('100')
    mocks.get.mockClear()
    await wrapper.setProps({ active: false, groupId: 43 })
    expect(mocks.get).not.toHaveBeenCalled()
    await wrapper.setProps({ active: true })
    await flushPromises()
    expect(mocks.get).toHaveBeenCalledWith('/admin/groups/43/usage-policy')
  })

  it('queries effective state and restores only the inspected user with refreshed status', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    const query = wrapper.get<HTMLButtonElement>(selector('query'))
    for (const value of ['0', '-1', '1.5', '9007199254740992']) {
      await wrapper.get(selector('user')).setValue(value)
      expect(query.element.disabled).toBe(true)
    }
    await wrapper.get(selector('user')).setValue('7')
    await query.trigger('click')
    await flushPromises()
    expect(mocks.get).toHaveBeenCalledWith('/admin/groups/41/usage-policy/users/7')
    expect(wrapper.get(selector('user-status')).text()).toContain('100 M')
    expect(wrapper.get(selector('user-status')).text()).toContain('0.4×')
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.hidden')
    mocks.get.mockResolvedValueOnce({ data: { ...status, hidden: false, restored_at: '2026-12-09T01:00:00Z' } })
    const pending = deferred<{ data: { restored: true } }>()
    mocks.post.mockReturnValueOnce(pending.promise)
    await wrapper.get(selector('restore')).trigger('click')
    await wrapper.get(selector('restore')).trigger('click')
    expect(mocks.post).toHaveBeenCalledTimes(1)
    expect(mocks.post).toHaveBeenCalledWith('/admin/groups/41/usage-policy/restore', { user_id: 7 })
    pending.resolve({ data: { restored: true } })
    await flushPromises()
    expect(wrapper.find(selector('restore')).exists()).toBe(true)
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.visible')
    expect(wrapper.text()).toContain('2026-12-09T01:00:00Z')
  })

  it('keeps query and restore failures visible and retries without stale data', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    await wrapper.get(selector('user')).setValue('7')
    mocks.get.mockRejectedValueOnce(new Error('forbidden'))
    await wrapper.get(selector('query')).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.queryFailed')
    expect(wrapper.find(selector('user-status')).exists()).toBe(false)
    await wrapper.get(selector('query')).trigger('click')
    await flushPromises()
    mocks.post.mockRejectedValueOnce(new Error('unavailable'))
    await wrapper.get(selector('restore')).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.restoreFailed')
    expect(wrapper.find(selector('restore')).exists()).toBe(true)
  })

  it('ignores pending user queries after the target changes and stale restore refreshes', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    await wrapper.get(selector('user')).setValue('7')
    const query = deferred<{ data: GroupUsagePolicyUser }>()
    mocks.get.mockReturnValueOnce(query.promise)
    await wrapper.get(selector('query')).trigger('click')
    await wrapper.get(selector('user')).setValue('8')
    query.resolve({ data: status })
    await flushPromises()
    expect(wrapper.find(selector('user-status')).exists()).toBe(false)
    await wrapper.get(selector('query')).trigger('click')
    await flushPromises()
    const refresh = deferred<{ data: GroupUsagePolicyUser }>()
    mocks.get.mockReturnValueOnce(refresh.promise)
    await wrapper.get(selector('restore')).trigger('click')
    await flushPromises()
    await wrapper.get(selector('user')).setValue('9')
    await wrapper.get(selector('query')).trigger('click')
    await flushPromises()
    refresh.resolve({ data: { ...status, tokens: 999000000 } })
    await flushPromises()
    expect(wrapper.get(selector('user-status')).text()).toContain('100 M')
    expect(wrapper.get(selector('user-status')).text()).not.toContain('999 M')
  })
  it('saves inherited, disabled and explicit assessment durations without restarting grace', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    await wrapper.get(selector('user')).setValue('7')
    await wrapper.get(selector('query')).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.assessmentFailed')
    expect(wrapper.text()).toContain('2027-01-08T00:00:00Z')
    const input = wrapper.get(selector('assessment-override'))
    const save = wrapper.get<HTMLButtonElement>(selector('override-save'))
    for (const value of ['-1', '3651', '1.5', 'NaN']) {
      await input.setValue(value)
      expect(save.element.disabled).toBe(true)
    }
    for (const [value, expected] of [['', null], ['0', 0], ['3650', 3650]] as const) {
      await input.setValue(value)
      await save.trigger('click')
      await flushPromises()
      expect(mocks.put).toHaveBeenLastCalledWith('/admin/groups/41/usage-policy/users/7', { assessment_days: expected })
      expect(wrapper.text()).toContain(status.grace_started_at)
    }
    expect(mocks.post).not.toHaveBeenCalled()
  })
  it('preserves failed override edits and ignores delayed saves for a previous user', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    await wrapper.get(selector('user')).setValue('7')
    await wrapper.get(selector('query')).trigger('click')
    await flushPromises()
    await wrapper.get(selector('assessment-override')).setValue('15')
    mocks.put.mockRejectedValueOnce(new Error('unavailable'))
    await wrapper.get(selector('override-save')).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.groups.usagePolicy.overrideFailed')
    expect(wrapper.get<HTMLInputElement>(selector('assessment-override')).element.value).toBe('15')
    const pending = deferred<{ data: GroupUsagePolicyUser }>()
    mocks.put.mockReturnValueOnce(pending.promise)
    await wrapper.get(selector('override-save')).trigger('click')
    await wrapper.get(selector('override-save')).trigger('click')
    expect(mocks.put).toHaveBeenCalledTimes(2)
    await wrapper.get(selector('user')).setValue('8')
    await wrapper.get(selector('query')).trigger('click')
    await flushPromises()
    pending.resolve({ data: { ...status, assessment_override_days: 15 } })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>(selector('assessment-override')).element.value).toBe('')
    expect(mocks.showSuccess).not.toHaveBeenCalledWith('admin.groups.usagePolicy.overrideSaved')
  })
  it('shows assessment grace, pass and disabled states from the server', async () => {
    const wrapper = mountSettings()
    await flushPromises()
    await wrapper.get(selector('user')).setValue('7')
    for (const [update, key] of [
      [{ in_assessment: true, hidden: false, assessment_passed: null }, 'inAssessment'],
      [{ assessment_passed: true }, 'assessmentPassed'], [{ assessment_days: 0 }, 'assessmentDisabled'],
    ] as const) {
      mocks.get.mockResolvedValueOnce({ data: { ...status, ...update } })
      await wrapper.get(selector('query')).trigger('click')
      await flushPromises()
      expect(wrapper.get(selector('user-status')).text()).toContain(`admin.groups.usagePolicy.${key}`)
    }
  })
  it('propagates API failures instead of interpreting them as successful configurations', async () => {
    const failure = new Error('business request rejected')
    mocks.put.mockRejectedValueOnce(failure)
    await expect(groupsAPI.saveUsagePolicy(41, config)).rejects.toBe(failure)
    mocks.get.mockRejectedValueOnce(failure)
    await expect(groupsAPI.getUsagePolicyUser(41, 7)).rejects.toBe(failure)
  })
})
