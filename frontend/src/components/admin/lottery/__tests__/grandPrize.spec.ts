import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import type { Config, Prize } from '@/features/lottery/types'
import PrizeDialog from '../PrizeDialog.vue'
import PrizePanel from '../PrizePanel.vue'
import { newPrize, normalizePrize } from '../form'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
const BaseDialog = { props: ['show'], template: '<div v-if="show"><slot /></div>' }
enableAutoUnmount(afterEach)
const mark = '[data-testid="prize-grand"]'

function legacyPrize(): Prize {
  const prize = { ...newPrize(), name: 'Prize', probability: 25, display_probability: 6, stock: 8, hide_from_pool: true }
  delete prize.is_grand_prize
  return prize
}

describe('admin grand prize flag', () => {
  it('defaults new and legacy prizes to false and requires a real boolean', () => {
    expect(newPrize().is_grand_prize).toBe(false)
    expect(normalizePrize(legacyPrize()).is_grand_prize).toBe(false)
    expect(normalizePrize({ ...legacyPrize(), is_grand_prize: 'false' } as unknown as Prize).is_grand_prize).toBe(false)
  })

  it('saves both flag values without changing the draw, visibility, or stock', async () => {
    const prize = legacyPrize()
    const wrapper = mount(PrizeDialog, { props: { prize, groups: [], fragmentTypes: [] }, global: { stubs: { BaseDialog } } })
    expect(wrapper.get<HTMLInputElement>(mark).element.checked).toBe(false)
    for (const flag of [true, false]) {
      await wrapper.get(mark).setValue(flag)
      await wrapper.get('form').trigger('submit')
      const result = wrapper.emitted('save')!.at(-1)![0] as Prize
      expect(result).toMatchObject({ is_grand_prize: flag, probability: 25, display_probability: 6, stock: 8, hide_from_pool: true })
      await wrapper.setProps({ prize: result })
      expect(wrapper.get<HTMLInputElement>(mark).element.checked).toBe(flag)
    }
  })

  it('clears the flag when switching to a non-winning prize', async () => {
    const wrapper = mount(PrizeDialog, { props: { prize: { ...legacyPrize(), is_grand_prize: true }, groups: [], fragmentTypes: [] }, global: { stubs: { BaseDialog } } })
    await wrapper.get('[data-testid="prize-type"]').setValue('none')
    expect(wrapper.find(mark).exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('save')![0][0]).toMatchObject({ type: 'none', is_grand_prize: false })
    await wrapper.get('[data-testid="prize-type"]').setValue('balance')
    expect(wrapper.get<HTMLInputElement>(mark).element.checked).toBe(false)
  })

  it('marks only eligible grand prizes in the admin list', () => {
    const prizes = [legacyPrize(), { ...legacyPrize(), is_grand_prize: true }, { ...legacyPrize(), type: 'none' as const, is_grand_prize: true }]
    const wrapper = mount(PrizePanel, { props: { modelValue: { prizes } as Config, groups: [] }, global: { stubs: { PrizeDialog: true } } })
    const rows = wrapper.findAll('tbody tr')
    expect(rows.map(row => row.text().includes('lottery.user.grandPrize'))).toEqual([false, true, false])
  })
})
