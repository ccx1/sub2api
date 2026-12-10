import { describe, expect, it } from 'vitest'
import { applyAdoptedOptions, readAdoptedOptions } from '../accountAdoptedOptions'
import { costGuardConfigValid, defaultCostGuardConfig } from '../upstreamCostGuard'
describe('approved account configuration boundaries', () => {
  it('keeps the raw Anthropic mode an independent opt-in without enabling legacy pass-through', () => {
    const extra: Record<string, unknown> = { anthropic_passthrough: true, unrelated: 1 }
    applyAdoptedOptions('anthropic', 'apikey', { anthropic_payload_passthrough: true, anthropic_payload_passthrough_modified: true }, extra, {})
    expect(extra).toEqual({ anthropic_passthrough: true, unrelated: 1, anthropic_payload_passthrough: true })
    const preserved = { ...extra }; applyAdoptedOptions('anthropic', 'apikey', readAdoptedOptions({}), preserved, {})
    expect(preserved).toMatchObject(extra)
    const newAccount = {}; applyAdoptedOptions('anthropic', 'apikey', { anthropic_payload_passthrough: false, anthropic_payload_passthrough_modified: true }, newAccount, {})
    expect(newAccount).toEqual({ anthropic_payload_passthrough: false })
    const unsupported = {}; applyAdoptedOptions('anthropic', 'oauth', { anthropic_payload_passthrough: true, anthropic_payload_passthrough_modified: true }, unsupported, {})
    expect(unsupported).not.toHaveProperty('anthropic_payload_passthrough')
  })
  it('keeps unmodified Grok configuration and applies explicit true and false without touching other platforms', () => {
    const original = { grok_skip_server_error_pause: true }
    const untouched = { ...original }; applyAdoptedOptions('grok', 'oauth', readAdoptedOptions({}), untouched, {})
    expect(untouched).toEqual(original)
    for (const enabled of [true, false]) {
      const extra: Record<string, unknown> = { unrelated: 'keep' }
      applyAdoptedOptions('grok', 'oauth', { grok_skip_server_error_pause: enabled, grok_skip_server_error_pause_modified: true }, extra, {})
      expect(extra).toEqual({ unrelated: 'keep', grok_skip_server_error_pause: enabled })
    }
    const other = {}; applyAdoptedOptions('openai', 'apikey', { grok_skip_server_error_pause: true, grok_skip_server_error_pause_modified: true }, other, {})
    expect(other).toEqual({})
  })
  it('writes only an explicitly touched cost guard configuration', () => {
    const config = { ...defaultCostGuardConfig(), enabled: true, max_rate_multiplier: 2 }
    const extra = { upstream_cost_guard: config, unrelated: 1 }
    applyAdoptedOptions('openai', 'apikey', readAdoptedOptions({}), extra, {})
    expect(extra.upstream_cost_guard).toEqual(config)
    const disabled = defaultCostGuardConfig()
    applyAdoptedOptions('openai', 'apikey', { upstream_cost_guard: disabled, upstream_cost_guard_modified: true }, extra, {})
    expect(extra).toEqual({ upstream_cost_guard: disabled, unrelated: 1 })
  })
  it('rejects out-of-range guard settings and accepts the boundary values', () => {
    const valid = { ...defaultCostGuardConfig(), enabled: true }
    expect(costGuardConfigValid({ ...valid, max_age_seconds: 60, hysteresis_percent: 50, max_rate_multiplier: 1000 })).toBe(true)
    for (const value of [0, -1, NaN, Infinity, 1001]) expect(costGuardConfigValid({ ...valid, max_rate_multiplier: value })).toBe(false)
    for (const value of [59, 3601, 60.5]) expect(costGuardConfigValid({ ...valid, max_age_seconds: value })).toBe(false)
  })
})
