import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import LotteryPrizePoolDialog from '../LotteryPrizePoolDialog.vue'
import type { PublicPrize } from '@/features/lottery/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => { document.body.innerHTML = '' })

const prizes: PublicPrize[] = Array.from({ length: 100 }, (_, index) => ({
  id: `prize-${index}`, name: `奖品 ${index} ${'LongName'.repeat(20)}`, type: 'custom', amount: 0,
  group_id: null, group_name: '', days: 0, fragment_count: 0, stock: null,
  description: `第一行说明\n${'完整奖品说明'.repeat(60)}\n最后一行`, display_probability: index === 0 ? 0 : null
}))

describe('full prize pool dialog', () => {
  it('puts the complete pool in the dialog body while the title and close action stay outside it', async () => {
    const wrapper = mount(LotteryPrizePoolDialog, { props: { show: true, prizes }, attachTo: document.body })
    await nextTick()
    const dialog = document.querySelector('.lottery-prize-pool-dialog')!
    expect(dialog).not.toBeNull()
    const body = dialog.querySelector('.modal-body.lottery-prize-pool-body')!
    expect(dialog.querySelector('.modal-header')?.parentElement).toBe(dialog)
    expect(dialog.querySelector('.modal-footer')?.parentElement).toBe(dialog)
    expect(body.querySelector('.modal-header,.modal-footer')).toBeNull()
    expect(body.querySelectorAll('[data-prize-id]')).toHaveLength(100)
    expect([...body.querySelectorAll('[data-prize-id]')].map(item => item.getAttribute('data-prize-id'))).toEqual(prizes.map(prize => prize.id))
    const last = body.querySelector('[data-prize-id="prize-99"]')!
    expect(last.textContent).toContain(prizes[99].name)
    expect(last.querySelector('.prize-description')?.textContent).toBe(prizes[99].description)
    expect(body.querySelector('h2')).toBeNull()
    expect(body.querySelector('.card')).toBeNull()
    expect(body.querySelector('[role="region"]')?.getAttribute('tabindex')).toBe('0')
    expect(body.querySelector('[data-test="prize-display-probability"]')?.textContent).toBe('lottery.user.displayProbability')
    wrapper.unmount()
  })

  it('emits close from both controls and restores the trigger and page scroll lock after closing', async () => {
    const trigger = document.createElement('button')
    document.body.append(trigger)
    trigger.focus()
    const wrapper = mount(LotteryPrizePoolDialog, { props: { show: false, prizes }, attachTo: document.body })
    await wrapper.setProps({ show: true })
    await nextTick()
    expect(document.body.classList.contains('modal-open')).toBe(true)
    const close = document.querySelector<HTMLButtonElement>('[data-test="lottery-prize-pool-close"]')!
    close.click()
    expect(wrapper.emitted('close')).toHaveLength(1)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    expect(wrapper.emitted('close')).toHaveLength(2)
    await wrapper.setProps({ show: false })
    expect(document.body.classList.contains('modal-open')).toBe(false)
    expect(document.activeElement).toBe(trigger)
    wrapper.unmount()
    trigger.remove()
  })

  it('shows an empty state and only creates the grid while the dialog is open', async () => {
    const wrapper = mount(LotteryPrizePoolDialog, { props: { show: false, prizes: [] }, attachTo: document.body })
    expect(document.querySelector('.lottery-prize-pool-dialog')).toBeNull()
    await wrapper.setProps({ show: true })
    expect(document.querySelector('.lottery-prize-pool-body')?.textContent).toContain('lottery.user.prizePoolEmpty')
    expect(document.querySelector('[role="region"]')).toBeNull()
    await wrapper.setProps({ prizes: [prizes[0]] })
    expect(document.querySelectorAll('[data-prize-id]')).toHaveLength(1)
    wrapper.unmount()
  })
})
