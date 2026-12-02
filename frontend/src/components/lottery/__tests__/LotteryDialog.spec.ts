import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import LotteryDialog from '../LotteryDialog.vue'
enableAutoUnmount(afterEach)

describe('lottery modal focus behavior', () => {
  it('keeps the caller layout class and forwards the body class without breaking the focus trap', async () => {
    const wrapper = mount(LotteryDialog, {
      props: { show: true, title: 'Prize pool' },
      attrs: { contentClass: 'pool-layout', bodyClass: 'pool-scroll' },
      slots: { default: '<button id="pool-action">Prize</button>', footer: '<button id="pool-close">Close</button>' },
      attachTo: document.body
    })
    await Promise.resolve()
    const panel = document.getElementById('pool-action')!.closest('.modal-content')!
    expect(panel.classList.contains('pool-layout')).toBe(true)
    expect(panel.querySelector('.modal-body')!.classList.contains('pool-scroll')).toBe(true)
    document.getElementById('pool-close')!.focus()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }))
    expect(document.activeElement).toBe(panel.querySelector('button'))
    wrapper.unmount()
  })
  it('wraps Tab focus inside the topmost modal and restores the parent on close', async () => {
    const parent = mount(LotteryDialog, { props: { show: true, title: 'History' }, slots: { default: '<button id="history-action">History</button>' }, attachTo: document.body })
    const result = mount(LotteryDialog, { props: { show: true, title: 'Result' }, slots: { default: '<button id="result-action">Result</button>' }, attachTo: document.body })
    await Promise.resolve(); const action = document.getElementById('result-action')!; action.focus()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }))
    expect(document.activeElement).toBe(action.closest('.modal-content')!.querySelector('button'))
    await result.setProps({ show: false }); document.getElementById('history-action')!.focus()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }))
    expect(document.activeElement).not.toBe(action); parent.unmount(); result.unmount()
  })
})
