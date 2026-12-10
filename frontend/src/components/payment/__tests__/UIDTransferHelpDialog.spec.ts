import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
import UIDTransferHelpDialog from '../UIDTransferHelpDialog.vue'
describe('UIDTransferHelpDialog', () => {
  it('shows the selected exchange steps and official untracked downloads', () => {
    const page = mount(UIDTransferHelpDialog, { props: { method: 'okx_pay' }, global: { stubs: { BaseDialog: { template: '<main><slot /><slot name="footer" /></main>' } } } })
    expect(page.text()).toContain('uidPayment.help.okx')
    expect(page.findAll('a').map(link => link.attributes('href'))).toEqual(['https://www.binance.com/download', 'https://www.okx.com/download'])
    expect(page.findAll('a').every(link => link.attributes('rel') === 'noopener noreferrer')).toBe(true)
    page.unmount()
  })
})
