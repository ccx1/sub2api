import { describe, expect, it, vi } from 'vitest'
import { createMachineRenderer } from '../machineRenderer.js'

describe('local 3D rendering lifecycle', () => {
  it('falls back when the local module cannot load and remains safe to dispose', async () => {
    const status = vi.fn(), host = document.createElement('div')
    const view = createMachineRenderer(host, status, () => Promise.reject(new Error('chunk unavailable')))
    view.snapshot(2, 'light'); await Promise.resolve(); await Promise.resolve()
    expect(status.mock.calls.map(call => call[0])).toEqual(['loading', 'fallback'])
    expect(host.children).toHaveLength(0); view.dispose(); view.dispose()
  })
  it('prevents a late loader response from creating a renderer after disposal', async () => {
    let resolve!: (module: unknown) => void
    const status = vi.fn(), construct = vi.fn()
    const view = createMachineRenderer(document.createElement('div'), status, () => new Promise(done => { resolve = done }))
    view.dispose(); resolve({ WebGLRenderer: construct }); await Promise.resolve(); await Promise.resolve()
    expect(construct).not.toHaveBeenCalled(); expect(status).toHaveBeenCalledTimes(1)
  })
  it('cancels the loading timeout on disposal', async () => {
    vi.useFakeTimers()
    try {
      const status = vi.fn(), view = createMachineRenderer(document.createElement('div'), status, () => new Promise(() => {}))
      view.dispose(); vi.advanceTimersByTime(20000)
      expect(status.mock.calls.map(call => call[0])).toEqual(['loading'])
    } finally { vi.useRealTimers() }
  })
})
