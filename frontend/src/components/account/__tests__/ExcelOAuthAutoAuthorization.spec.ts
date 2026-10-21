import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import ExcelOAuthAutoAuthorization from '../ExcelOAuthAutoAuthorization.vue'
const { save, task, config } = vi.hoisted(() => ({ save: vi.fn(), task: vi.fn(), config: vi.fn() }))
vi.mock('@/api/admin/excelOAuth', () => ({ configureExcelOAuthLogin: save, getExcelOAuthTask: task, getExcelOAuthLoginState: config }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
describe('Excel automatic authorization', () => {
  beforeEach(() => { save.mockReset().mockResolvedValue({ saved: true }); task.mockReset().mockResolvedValue(null); config.mockReset().mockResolvedValue({ enabled: false, email: '', configured: false }) })
  it('requires explicit enablement and clears secrets after saving', async () => {
    const wrapper = mount(ExcelOAuthAutoAuthorization, { props: { accountId: 3, active: true } })
    await flushPromises()
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('input[type=email]').setValue('a@example.test')
    await wrapper.findAll('input[type=password]')[0]!.setValue('fixture-password')
    await wrapper.findAll('input[type=password]')[1]!.setValue('fixture-totp')
    await wrapper.findAll('button')[1]!.trigger('click'); await flushPromises()
    expect(save).toHaveBeenCalledWith(3, { enabled: true, email: 'a@example.test', password: 'fixture-password', totp_secret: 'fixture-totp' })
    expect((wrapper.findAll('input[type=password]')[0]!.element as HTMLInputElement).value).toBe('')
    wrapper.unmount()
  })
  it('loads safe state and drops a prior account response', async () => {
    let resolveOld!: (value: unknown) => void
    config.mockReturnValueOnce(new Promise(resolve => { resolveOld = resolve }))
    const wrapper = mount(ExcelOAuthAutoAuthorization, { props: { accountId: 3, active: true } })
    await wrapper.setProps({ accountId: 4 }); await flushPromises()
    resolveOld({ enabled: true, email: 'old@example.test', configured: true }); await flushPromises()
    expect(wrapper.find('input[type=email]').exists()).toBe(false)
    expect(save).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
