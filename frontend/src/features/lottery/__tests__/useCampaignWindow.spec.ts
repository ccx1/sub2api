import { effectScope, ref } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useCampaignWindow } from '../useCampaignWindow'
import type { UserState } from '../types'

afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers() })
function fixture(starts: string | null, ends: string | null) {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  let elapsed = 0; vi.spyOn(performance, 'now').mockImplementation(() => elapsed)
  const scope = effectScope(), state = ref({ server_time: '2026-11-27T00:00:00Z', config: { enabled: true, starts_at: starts, ends_at: ends } } as UserState)
  const value = scope.run(() => useCampaignWindow(state))!
  return { ...value, state, stop: () => scope.stop(), advance(milliseconds: number) { elapsed += milliseconds; vi.advanceTimersByTime(milliseconds) } }
}
describe('server-based campaign window', () => {
  it('keeps a future campaign closed and opens it using monotonic elapsed time', () => {
    const campaign = fixture('2026-11-27T00:00:01Z', null); vi.spyOn(Date, 'now').mockReturnValue(0)
    expect(campaign.status.value).toBe('notStarted'); campaign.advance(1000); expect(campaign.open.value).toBe(true); campaign.stop()
  })
  it('disables an ended campaign at its exclusive end boundary', () => {
    const campaign = fixture(null, '2026-11-27T00:00:01Z'); expect(campaign.open.value).toBe(true)
    campaign.advance(1000); expect(campaign.status.value).toBe('ended'); campaign.stop()
  })
  it('honors disabled campaigns even inside their time window', () => {
    const campaign = fixture(null, null); campaign.state.value.config.enabled = false
    expect(campaign.status.value).toBe('disabled'); campaign.stop()
  })
  it('clears the periodic clock on scope disposal', () => {
    const campaign = fixture(null, null); expect(vi.getTimerCount()).toBe(1); campaign.stop(); expect(vi.getTimerCount()).toBe(0)
  })
})
