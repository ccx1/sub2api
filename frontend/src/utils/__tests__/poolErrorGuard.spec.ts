import { describe, expect, it } from 'vitest'
import { adoptedOptionsValidationError, applyAdoptedOptions, readAdoptedOptions } from '../accountAdoptedOptions'
import { readPoolErrorGuard, validPoolErrorGuard } from '../poolErrorGuard'

describe('pool guard and video account settings', () => {
  it('keeps old settings and unrelated fields without an explicit change', () => {
    expect(readPoolErrorGuard()).toEqual({ enabled: false, threshold_percent: 90, window_minutes: 5, min_samples: 20 })
    const credentials = { pool_mode: true, pool_error_guard: { enabled: true, threshold_percent: 50, window_minutes: 1, min_samples: 2 }, api_key: 'fixture' }
    applyAdoptedOptions('openai', 'apikey', readAdoptedOptions(), {}, credentials)
    expect(credentials.pool_error_guard.enabled).toBe(true)
    expect(credentials.api_key).toBe('fixture')
  })
  it('applies explicit guard edits and clears the effective guard when pool mode is disabled', () => {
    const credentials: Record<string, unknown> = { pool_mode: true, untouched: 1 }
    const config = { ...readPoolErrorGuard(), enabled: true }
    applyAdoptedOptions('openai', 'apikey', { pool_error_guard: config, pool_error_guard_modified: true }, {}, credentials)
    expect(credentials).toEqual({ pool_mode: true, pool_error_guard: config, untouched: 1 })
    applyAdoptedOptions('openai', 'apikey', { pool_mode: false, pool_mode_modified: true }, {}, credentials)
    expect(credentials).toMatchObject({ pool_mode: false, pool_error_guard: { enabled: false }, untouched: 1 })
    applyAdoptedOptions('openai', 'apikey', { pool_mode: undefined, pool_mode_modified: true }, {}, credentials)
    expect(credentials).not.toHaveProperty('pool_mode')
  })
  it('retains a guard draft while disabling and re-enabling an import default', () => {
    const config = { ...readPoolErrorGuard(), enabled: true, threshold_percent: 80 }
    const credentials: Record<string, unknown> = { pool_mode: true, pool_error_guard: config }
    applyAdoptedOptions('openai', 'apikey', { pool_mode: false, pool_mode_modified: true, pool_error_guard: config }, {}, credentials)
    expect(credentials.pool_error_guard).toMatchObject({ enabled: false })
    const disabled = readAdoptedOptions({}, credentials)
    applyAdoptedOptions('openai', 'apikey', { ...disabled, pool_mode: true, pool_mode_modified: true }, {}, credentials)
    expect(credentials).toMatchObject({ pool_mode: true, pool_error_guard: { enabled: false, threshold_percent: 80 } })
  })
  it('does not apply runtime settings to OAuth or unsupported protocols', () => {
    for (const [platform, type] of [['openai', 'oauth'], ['anthropic', 'bedrock'], ['antigravity', 'apikey']]) {
      const credentials = {}
      applyAdoptedOptions(platform!, type!, { pool_mode: true, pool_mode_modified: true, pool_error_guard: { ...readPoolErrorGuard(), enabled: true }, pool_error_guard_modified: true, openai_video_create_path: '/v1/videos/generations', openai_video_create_path_modified: true }, {}, credentials)
      expect(credentials).toEqual({})
    }
  })
  it('validates every numeric field and explicit video path without changing legacy defaults', () => {
    const config = { ...readPoolErrorGuard(), enabled: true }
    for (const patch of [{ threshold_percent: 0 }, { threshold_percent: 0.001 }, { threshold_percent: NaN }, { threshold_percent: Infinity }, { threshold_percent: 101 }, { window_minutes: 1.1 }, { window_minutes: 61 }, { min_samples: 1 }, { min_samples: 10001 }]) {
      expect(validPoolErrorGuard({ ...config, ...patch })).toBe(false)
      expect(adoptedOptionsValidationError({ pool_error_guard_modified: true, pool_error_guard: { ...config, ...patch } }, true)).toBe('admin.accounts.poolErrorGuard.invalid')
    }
    expect(validPoolErrorGuard({ ...config, threshold_percent: 0.01, window_minutes: 1, min_samples: 2 })).toBe(true)
    expect(adoptedOptionsValidationError({ openai_video_create_path: 'https://bad.test', openai_video_create_path_modified: true })).toBe('ranxiManagement.videoCreatePathInvalid')
    const credentials = { openai_video_create_path: '/v1/videos/generations' }
    applyAdoptedOptions('openai', 'apikey', readAdoptedOptions(), {}, credentials)
    expect(credentials.openai_video_create_path).toBe('/v1/videos/generations')
    applyAdoptedOptions('openai', 'apikey', { openai_video_create_path: '/v1/videos', openai_video_create_path_modified: true }, {}, credentials)
    expect(credentials.openai_video_create_path).toBe('/v1/videos')
  })
})
