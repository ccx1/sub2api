import { afterEach, describe, expect, it, vi } from 'vitest'
vi.mock('@/i18n', () => ({ getLocale: () => 'zh' }))
import { runModelTrace, type ModelTraceResult } from '../admin/modelTrace'
afterEach(() => vi.unstubAllGlobals())
const result: ModelTraceResult = { requested_model: 'public-model', reasoning_effort: '', status: 'insufficient', disagreement: false, created_at: 'fixture', samples: [], bank: { source_commit: 'fixture', sha256: 'fixture', built_at: '', algorithm: 'fixture', models: [] } }
const stream = (chunks: string[]) => new ReadableStream({ start(controller) { for (const chunk of chunks) controller.enqueue(new TextEncoder().encode(chunk)); controller.close() } })
describe('ModelTrace request and complete-event contract', () => {
  it('uses the real saved account endpoint and returns only an explicit completion', async () => {
    const events = vi.fn(), fetchMock = vi.fn().mockResolvedValue({ ok: true, body: stream([
      'data: {"type":"modeltrace_start","data":{"challenges":[],"bank":{}}}\n',
      `data: ${JSON.stringify({ type: 'modeltrace_complete', data: result })}\n`
    ]) })
    vi.stubGlobal('fetch', fetchMock); localStorage.setItem('auth_token', 'fixture-token')
    const signal = new AbortController().signal
    expect(await runModelTrace(42, 'public-model', 'high', signal, events)).toEqual(result)
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/admin/accounts/42/modeltrace-test', expect.objectContaining({ method: 'POST', signal, body: JSON.stringify({ model_id: 'public-model', reasoning_effort: 'high' }) }))
    expect(events).toHaveBeenCalledTimes(2)
  })
  it('rejects interrupted or errored streams instead of recording partial work as complete', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, body: stream(['data: {"type":"modeltrace_start","data":{"challenges":[],"bank":{}}}\n']) }))
    await expect(runModelTrace(42, 'm', '', new AbortController().signal, vi.fn())).rejects.toThrow('MODELTRACE_INCOMPLETE_STREAM')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, body: stream(['data: {"type":"error","error":"private upstream text"}\n']) }))
    await expect(runModelTrace(42, 'm', '', new AbortController().signal, vi.fn())).rejects.toThrow('MODELTRACE_STREAM_ERROR')
  })
  it('does not copy an upstream HTTP error body into result history', async () => {
    const body = vi.fn(); vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 503, json: body, text: body }))
    await expect(runModelTrace(42, 'm', '', new AbortController().signal, vi.fn())).rejects.toThrow('HTTP 503')
    expect(body).not.toHaveBeenCalled()
  })
})
