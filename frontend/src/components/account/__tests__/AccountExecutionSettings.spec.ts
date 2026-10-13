import { describe, it, expect, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import AccountExecutionSettings from '../AccountExecutionSettings.vue'
const { connections, sharedConnections } = vi.hoisted(() => ({ connections: vi.fn(), sharedConnections: vi.fn() }))
vi.mock('@/api/admin/vm2api', () => ({ vm2apiAPI: { connections, sharedConnections } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
describe('execution selector', () => {
  it('emits a complete selection and loads only enabled admin connections', async () => {
    connections.mockResolvedValue([{ id: 'conn', name: 'Docker', enabled: true }, { id: 'disabled', name: 'Disabled', enabled: false }])
    const wrapper = mount(AccountExecutionSettings, { props: { modelValue: { mode: 'inherit', connectionId: '' }, allowInherit: true } })
    await wrapper.get('[data-testid="execution-mode"]').setValue('vm2api')
    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({ mode: 'vm2api', connectionId: '' })
    await wrapper.setProps({ modelValue: { mode: 'vm2api', connectionId: '' } }); await flushPromises()
    expect(wrapper.text()).toContain('Docker')
    expect(wrapper.text()).not.toContain('Disabled')
    await wrapper.get('[data-testid="execution-connection"]').setValue('conn')
    expect(wrapper.emitted('update:modelValue')?.at(-1)?.[0]).toEqual({ mode: 'vm2api', connectionId: 'conn' })
  })
  it('shared selector uses the public connection directory and surfaces failures', async () => {
    sharedConnections.mockRejectedValue(new Error('Directory unavailable'))
    const wrapper = mount(AccountExecutionSettings, { props: { modelValue: { mode: 'vm2api', connectionId: 'old' }, shared: true } })
    await flushPromises()
    expect(sharedConnections).toHaveBeenCalled()
    expect(wrapper.get('[role="alert"]').text()).toContain('Directory unavailable')
    expect(wrapper.get('[data-testid="execution-connection"]').text()).toContain('old')
  })
})
