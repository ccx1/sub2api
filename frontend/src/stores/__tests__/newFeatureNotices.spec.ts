import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
import { useNewFeatureNoticeStore } from '../newFeatureNotices'

const [noticeA, noticeB, noticeC] = Object.values(NEW_FEATURE_NOTICES)
const key = (id: number) => `sub2api:new-feature-notices:v1:${id}`
beforeEach(() => { localStorage.clear(); setActivePinia(createPinia()) })
afterEach(() => vi.restoreAllMocks())

describe('minimal new feature preferences', () => {
  it('registers the current feature notice IDs without changing persisted identities', () => {
    expect(Object.values(NEW_FEATURE_NOTICES)).toEqual([
      'load-balancer-control-panel-20261211',
      'gemini-multiple-upstream-protocols-20261211',
      'pool-error-rate-guard-20261210',
      'bepusdt-embedded-payment-20261210',
      'bepusdt-rate-binance-20261210',
      'bepusdt-rate-lock-20261210',
      'bepusdt-rate-adjustment-20261210',
      'binance-uid-payment-20261210',
      'okx-uid-payment-20261210',
      'channel-monitor-stream-probe-20261210',
      'ops-error-report-details-20261205', 'qq-connect-login-20261205', 'upstream-cost-guard-20261206',
      'media-generation-workspace-20261208', 'native-mimo-doubao-hunyuan-platforms-v1',
      'upstream-balance-recovery-20261210', 'agent-group-reseller-20261209',
      'moderation-excluded-accounts-20261202', 'codex-hidden-auto-modes-20261202', 'account-scheduling-thresholds-20261202'
    ])
  })

  it('keeps A/B/C feature and user dismissals independent across reloads', () => {
    const store = useNewFeatureNoticeStore()
    store.dismiss(41, noticeA)
    expect(store.isDismissed(41, noticeB)).toBe(false)
    store.dismiss(41, noticeB)
    expect(store.isDismissed(41, noticeC)).toBe(false)
    expect(store.isDismissed(42, noticeA)).toBe(false)
    store.dismiss(42, noticeC)
    setActivePinia(createPinia())
    const restored = useNewFeatureNoticeStore()
    expect(restored.isDismissed(41, noticeA)).toBe(true)
    expect(restored.isDismissed(41, noticeB)).toBe(true)
    expect(restored.isDismissed(41, noticeC)).toBe(false)
    expect(restored.isDismissed(42, noticeC)).toBe(true)
    expect(restored.isDismissed(43, noticeA)).toBe(false)
  })

  it.each(['{bad', '{}', 'null', 'false'])('ignores malformed or non-array preferences %s', raw => {
    localStorage.setItem(key(41), raw)
    const store = useNewFeatureNoticeStore()
    expect(store.isDismissed(41, noticeA)).toBe(false)
    store.dismiss(41, noticeA)
    expect(JSON.parse(localStorage.getItem(key(41))!)).toEqual([noticeA])
  })

  it('preserves other stored strings without registering their features or duplicating IDs', () => {
    localStorage.setItem(key(41), JSON.stringify(['older-notice', noticeA, noticeA, 3, null]))
    const store = useNewFeatureNoticeStore()
    store.dismiss(41, noticeB)
    store.dismiss(41, noticeB)
    expect(JSON.parse(localStorage.getItem(key(41))!)).toEqual(['older-notice', noticeA, noticeB])
  })

  it('shares session dismissal when persistence is unavailable', () => {
    vi.spyOn(localStorage, 'getItem').mockImplementation(() => { throw new Error('blocked read') })
    vi.spyOn(localStorage, 'setItem').mockImplementation(() => { throw new Error('blocked write') })
    const first = useNewFeatureNoticeStore()
    expect(first.isDismissed(41, noticeA)).toBe(false)
    first.dismiss(41, noticeA)
    expect(useNewFeatureNoticeStore().isDismissed(41, noticeA)).toBe(true)
    expect(first.isDismissed(42, noticeA)).toBe(false)
  })

  it.each([null, undefined, 0, -1, NaN, Infinity, 1.5])('does not read or persist anonymous/invalid identity %s', userId => {
    const read = vi.spyOn(localStorage, 'getItem'), write = vi.spyOn(localStorage, 'setItem')
    const store = useNewFeatureNoticeStore()
    store.loadUser(userId)
    store.dismiss(userId, noticeA)
    expect(store.isDismissed(userId, noticeA)).toBe(false)
    expect(read).not.toHaveBeenCalled()
    expect(write).not.toHaveBeenCalled()
  })
})
