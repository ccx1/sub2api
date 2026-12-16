import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import LifeStage from '../LifeStage.vue'
import { paintLife } from '../scene'

function fakeContext() {
  const gradient = { addColorStop: vi.fn() }
  const ctx = {
    canvas: { width: 1200, height: 675 },
    createLinearGradient: () => gradient,
    createRadialGradient: () => gradient,
    save: vi.fn(),
    restore: vi.fn(),
    setTransform: vi.fn(),
    clearRect: vi.fn(),
    clip: vi.fn(),
    scale: vi.fn(),
    arc: vi.fn(),
    moveTo: vi.fn(),
    lineTo: vi.fn(),
    translate: vi.fn(),
    quadraticCurveTo: vi.fn(),
    beginPath: vi.fn(),
    closePath: vi.fn(),
    fill: vi.fn(),
    stroke: vi.fn(),
    rotate: vi.fn(),
    fillRect: vi.fn()
  }
  return ctx as unknown as CanvasRenderingContext2D
}
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('life animation', () => {
  it.each([true, false])('selects one WebP for each theme, narrow screen %s', async (matches) => {
    vi.stubGlobal('matchMedia', () => ({ matches }))
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(fakeContext())
    const wrapper = mount(LifeStage, { props: { dark: true, paused: true, login: true } })
    const suffix = matches ? '-mobile.webp' : '.webp'
    expect(wrapper.findAll('img')).toHaveLength(1)
    expect(wrapper.get('img').attributes('src')).toContain('life-dark' + suffix)
    await wrapper.setProps({ dark: false })
    expect(wrapper.get('img').attributes('src')).toContain('life-light' + suffix)
    wrapper.unmount()
  })

  it('draws the iris only after activation, mirrors login and balances the canvas state', () => {
    const ctx = fakeContext()
    const scene = {
      mobile: false,
      login: true,
      dark: true,
      t: 1.5,
      active: -1,
      awake: -1,
      pointer: { x: 240, y: 240, a: 0.8 }
    }
    paintLife(ctx, scene)
    expect(ctx.clip).not.toHaveBeenCalled()
    paintLife(ctx, { ...scene, awake: 2.4 })
    expect(ctx.clip).toHaveBeenCalledOnce()
    expect(ctx.scale).toHaveBeenCalledWith(-1, 1)
    expect(vi.mocked(ctx.save).mock.calls.length).toEqual(vi.mocked(ctx.restore).mock.calls.length)
    for (const args of vi.mocked(ctx.arc).mock.calls)
      expect(args.slice(0, 3).every(Number.isFinite)).toBe(true)
  })
  it('does not keep the frame loop or a pending login active after pause and unmount', async () => {
    vi.useFakeTimers()
    const raf = vi.fn().mockReturnValue(8)
    const cancel = vi.fn()
    vi.stubGlobal('requestAnimationFrame', raf)
    vi.stubGlobal('cancelAnimationFrame', cancel)
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    vi.spyOn(HTMLCanvasElement.prototype, 'clientWidth', 'get').mockReturnValue(390)
    vi.spyOn(HTMLCanvasElement.prototype, 'clientHeight', 'get').mockReturnValue(218)
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(fakeContext())
    const wrapper = mount(LifeStage, { props: { dark: true, paused: true, login: true } })
    expect(raf).not.toHaveBeenCalled()
    expect(wrapper.vm.awaken()).toBeUndefined()
    await wrapper.setProps({ paused: false })
    const animation = wrapper.vm.awaken()
    expect(animation).toBeInstanceOf(Promise)
    await wrapper.setProps({ paused: true })
    await expect(animation).resolves.toBeUndefined()
    expect(cancel).toHaveBeenCalledWith(8)
    await wrapper.setProps({ paused: false })
    const exiting = wrapper.vm.awaken()
    wrapper.unmount()
    await expect(exiting).resolves.toBeUndefined()
    expect(cancel).toHaveBeenCalledTimes(2)
  })
})
