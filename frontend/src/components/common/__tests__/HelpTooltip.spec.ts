import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'

enableAutoUnmount(afterEach)

function rect(left: number, top: number, width: number, height: number): DOMRect {
  return { left, top, width, height, right: left + width, bottom: top + height, x: left, y: top, toJSON: () => ({}) }
}

function getTooltipElement(): HTMLDivElement {
  const tooltip = document.body.querySelector('[role="tooltip"]')
  if (!(tooltip instanceof HTMLDivElement)) {
    throw new Error('tooltip element not found')
  }
  return tooltip
}

describe('HelpTooltip', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('keeps the existing hover interaction by default', async () => {
    const wrapper = mount(HelpTooltip, {
      attachTo: document.body,
      props: {
        content: 'hover details',
      },
    })

    const trigger = wrapper.get('.group')
    const tooltip = getTooltipElement()

    expect(tooltip.style.display).toBe('none')

    await trigger.trigger('mouseenter')
    await nextTick()
    expect(tooltip.style.display).not.toBe('none')

    await trigger.trigger('mouseleave')
    await nextTick()
    expect(tooltip.style.display).toBe('none')
  })

  it('keeps a hover tooltip open while the pointer moves between the trigger and the tooltip', async () => {
    const wrapper = mount(HelpTooltip, {
      attachTo: document.body,
      props: {
        content: 'copyable details',
      },
    })

    const trigger = wrapper.get('.group')
    const tooltip = getTooltipElement()

    await trigger.trigger('mouseenter')
    await nextTick()
    expect(tooltip.style.display).not.toBe('none')

    await trigger.trigger('mouseleave', { relatedTarget: tooltip })
    await nextTick()
    expect(tooltip.style.display).not.toBe('none')

    tooltip.dispatchEvent(new MouseEvent('mouseleave', { relatedTarget: trigger.element }))
    await nextTick()
    expect(tooltip.style.display).not.toBe('none')

    tooltip.dispatchEvent(new MouseEvent('mouseleave', { relatedTarget: null }))
    await nextTick()
    expect(tooltip.style.display).toBe('none')
  })

  it('supports click-to-toggle details and closes on outside click', async () => {
    const wrapper = mount(HelpTooltip, {
      attachTo: document.body,
      props: {
        content: 'click details',
        trigger: 'click',
      },
    })

    const trigger = wrapper.get('.group')
    const tooltip = getTooltipElement()

    expect(tooltip.style.display).toBe('none')

    await trigger.trigger('click')
    await nextTick()
    expect(tooltip.style.display).not.toBe('none')
    expect(tooltip.textContent).toContain('click details')

    const closeButton = tooltip.querySelector('button[aria-label="Close"]')
    if (!(closeButton instanceof HTMLButtonElement)) {
      throw new Error('close button not found')
    }
    closeButton.click()
    await nextTick()
    expect(tooltip.style.display).toBe('none')

    await trigger.trigger('click')
    await nextTick()
    expect(tooltip.style.display).not.toBe('none')

    document.body.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await nextTick()
    expect(tooltip.style.display).toBe('none')
  })

  it.each([
    { scrollX: 120, scrollY: 0 },
    { scrollX: 0, scrollY: 240 },
    { scrollX: 120, scrollY: 240 },
  ])('uses viewport coordinates when opening with scroll ($scrollX, $scrollY)', async ({ scrollX, scrollY }) => {
    vi.stubGlobal('scrollX', scrollX)
    vi.stubGlobal('scrollY', scrollY)
    const wrapper = mount(HelpTooltip, {
      attachTo: document.body,
      props: { content: 'positioned details' },
    })
    const trigger = wrapper.get('.group')
    vi.spyOn(trigger.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(80, 160, 24, 24))

    await trigger.trigger('mouseenter')
    await nextTick()

    const tooltip = getTooltipElement()
    expect(tooltip.style.display).not.toBe('none')
    expect(tooltip.classList.contains('fixed')).toBe(true)
    expect(tooltip.style.left).toBe('92px')
    expect(tooltip.style.top).toBe('152px')
  })

  it('keeps the tooltip inside a narrow mobile viewport', async () => {
    vi.stubGlobal('innerWidth', 375)
    const wrapper = mount(HelpTooltip, {
      attachTo: document.body,
      props: { content: 'edge details' },
    })
    const trigger = wrapper.get('.group')
    const tooltip = getTooltipElement()
    // 图标贴在视口左侧、靠近顶部：居中会向左溢出，上方也放不下
    vi.spyOn(trigger.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(20, 40, 16, 16))
    vi.spyOn(tooltip, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 256, 80))

    await trigger.trigger('mouseenter')
    await nextTick()

    expect(tooltip.style.left).toBe('8px')
    expect(tooltip.style.top).toBe('64px')
  })

  it.each([
    { left: 2, top: 12, expectedLeft: 8, expectedTop: 40 },
    { left: 370, top: 200, expectedLeft: 82, expectedTop: 112 },
  ])('clamps a phone tooltip at the viewport edge: $left', async (position) => {
    vi.spyOn(window, 'innerWidth', 'get').mockReturnValue(390)
    vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(844)
    vi.spyOn(window, 'scrollY', 'get').mockReturnValue(700)
    const wrapper = mount(HelpTooltip, { attachTo: document.body, props: { content: 'details' } })
    const trigger = wrapper.get('[role="button"]')
    const tooltip = getTooltipElement()
    vi.spyOn(trigger.element, 'getBoundingClientRect').mockReturnValue(rect(position.left, position.top, 20, 20))
    vi.spyOn(tooltip, 'getBoundingClientRect').mockReturnValue(rect(0, 0, 300, 80))

    await trigger.trigger('mouseenter')
    await nextTick()

    expect(tooltip.parentElement).toBe(document.body)
    expect(tooltip.classList.contains('fixed')).toBe(true)
    expect(tooltip.style.left).toBe(`${position.expectedLeft}px`)
    expect(tooltip.style.top).toBe(`${position.expectedTop}px`)
    expect(tooltip.style.visibility).toBe('visible')
  })

  it('repositions fixed content when its scroll container or viewport changes', async () => {
    vi.spyOn(window, 'innerWidth', 'get').mockReturnValue(1280)
    vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(800)
    const wrapper = mount(HelpTooltip, { attachTo: document.body, props: { content: 'details' } })
    const trigger = wrapper.get('[role="button"]')
    const tooltip = getTooltipElement()
    const bounds = vi.spyOn(trigger.element, 'getBoundingClientRect').mockReturnValue(rect(400, 200, 20, 20))
    vi.spyOn(tooltip, 'getBoundingClientRect').mockReturnValue(rect(0, 0, 300, 80))
    await trigger.trigger('mouseenter')
    await nextTick()
    expect(tooltip.style.left).toBe('260px')

    bounds.mockReturnValue(rect(600, 300, 20, 20))
    document.dispatchEvent(new Event('scroll'))
    await nextTick()
    expect(tooltip.style.left).toBe('460px')
    expect(tooltip.style.top).toBe('212px')
    bounds.mockReturnValue(rect(700, 300, 20, 20))
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect(tooltip.style.left).toBe('560px')
  })

  it('toggles hover help on touch without synthetic mouse events dismissing it', async () => {
    const wrapper = mount(HelpTooltip, { attachTo: document.body, props: { content: 'touch details' } })
    const trigger = wrapper.get('[role="button"]')
    const tooltip = getTooltipElement()
    await trigger.trigger('pointerenter', { pointerType: 'touch' })
    await trigger.trigger('mouseenter')
    expect(tooltip.style.display).toBe('none')
    await trigger.trigger('pointerdown', { pointerType: 'touch' })
    await trigger.trigger('click')
    await trigger.trigger('mouseleave')
    expect(tooltip.style.display).not.toBe('none')

    tooltip.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await nextTick()
    expect(tooltip.style.display).not.toBe('none')
    await trigger.trigger('click')
    expect(tooltip.style.display).toBe('none')
    await trigger.trigger('click')
    document.body.click()
    await nextTick()
    expect(tooltip.style.display).toBe('none')
  })

  it('supports focus, keyboard activation, scrollable content and Escape with unique descriptions', async () => {
    const host = mount({
      components: { HelpTooltip },
      template: '<div><HelpTooltip><a href="#details">Details</a></HelpTooltip><HelpTooltip content="Second" trigger="click" /></div>',
    }, { attachTo: document.body })
    const first = host.findAllComponents(HelpTooltip)[0]!
    const second = host.findAllComponents(HelpTooltip)[1]!
    const trigger = first.get('[role="button"]')
    const secondTrigger = second.get('[role="button"]')
    const tooltip = getTooltipElement()
    expect(trigger.attributes('tabindex')).toBe('0')
    expect(trigger.attributes('aria-controls')).not.toBe(secondTrigger.attributes('aria-controls'))
    ;(trigger.element as HTMLElement).focus()
    await nextTick()
    expect(trigger.attributes('aria-describedby')).toBe(tooltip.id)
    expect(trigger.attributes('aria-expanded')).toBe('true')
    await trigger.trigger('keydown', { key: 'ArrowDown' })
    const scrollable = tooltip.querySelector('[tabindex="0"]') as HTMLElement
    expect(document.activeElement).toBe(scrollable)
    expect(scrollable.classList.contains('overflow-y-auto')).toBe(true)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await nextTick()
    expect(document.activeElement).toBe(trigger.element)
    expect(tooltip.style.display).toBe('none')
    expect(trigger.attributes('aria-describedby')).toBeUndefined()

    await secondTrigger.trigger('keydown', { key: 'Enter' })
    expect(secondTrigger.attributes('aria-expanded')).toBe('true')
    await secondTrigger.trigger('keydown', { key: ' ' })
    expect(secondTrigger.attributes('aria-expanded')).toBe('false')
    await trigger.trigger('focusin')
    await trigger.trigger('focusout', { relatedTarget: document.body })
    expect(tooltip.style.display).toBe('none')
  })
})
