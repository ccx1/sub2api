import { describe, expect, it } from 'vitest'
import { externalHostingProvider, supportsHostingConnection, supportsOpenAIUsage } from '../externalHosting'

describe('external hosting connection eligibility', () => {
  it('enables Setup Token usage only after the server confirms CPS ownership', () => {
    const base = { platform: 'openai', type: 'setup-token' }
    expect(supportsOpenAIUsage(base)).toBe(false)
    expect(supportsOpenAIUsage({ ...base, extra: { execution_mode: 'vm2api' } })).toBe(false)
    expect(supportsOpenAIUsage({ ...base, extra: { execution_mode: 'vm2api', vm2api_provider: 'vm2api' } })).toBe(false)
    expect(supportsOpenAIUsage({ ...base, extra: { execution_mode: 'vm2api', vm2api_provider: 'cps' } })).toBe(true)
    expect(supportsOpenAIUsage({ ...base, extra: { execution_mode: 'local', vm2api_provider: 'cps' } })).toBe(false)
  })
  it('defaults legacy connections to VM and rejects unknown providers', () => {
    expect(externalHostingProvider(undefined)).toBe('vm2api')
    expect(externalHostingProvider('cps')).toBe('cps')
    expect(externalHostingProvider('other')).toBeNull()
    expect(supportsHostingConnection({ id: 'unknown', name: '', provider: 'other' as 'cps' }, {})).toBe(false)
  })
  it.each(['oauth', 'setup-token'])('limits CPS to eligible OpenAI %s targets', type => {
    const cps = { id: 'cps', name: '', provider: 'cps' as const }
    expect(supportsHostingConnection(cps, { platforms: ['openai'], accountTypes: [type] })).toBe(true)
    expect(supportsHostingConnection(cps, { platforms: ['anthropic'], accountTypes: [type] })).toBe(false)
    expect(supportsHostingConnection(cps, { platforms: ['openai', 'anthropic'], accountTypes: [type] })).toBe(false)
    expect(supportsHostingConnection(cps, { platforms: ['openai'], accountTypes: ['apikey'] })).toBe(false)
    expect(supportsHostingConnection(cps, { platforms: [], accountTypes: [type] })).toBe(false)
    expect(supportsHostingConnection(cps, {})).toBe(true)
  })
  it.each([
    { client_id: 'app_fnr0pYvVwwFDocDumLG3H2Bp' }, { auth_mode: 'agentIdentity' },
    { auth_mode: 'personalAccessToken' }, { openai_auth_mode: 'personal_access_token' }
  ])('keeps unsupported OpenAI credentials out of both providers: %j', credentials => {
    for (const provider of ['vm2api', 'cps'] as const) {
      expect(supportsHostingConnection({ id: 'conn', name: '', provider }, { platforms: ['openai'], accountTypes: ['oauth'], credentials })).toBe(false)
    }
  })
  it('retains VM support for Claude and mixed supported target platforms', () => {
    expect(supportsHostingConnection({ id: 'legacy', name: '' }, { platforms: ['openai', 'anthropic'], accountTypes: ['oauth', 'setup-token'] })).toBe(true)
    expect(supportsHostingConnection({ id: 'legacy', name: '' }, { platforms: ['gemini'], accountTypes: ['oauth'] })).toBe(false)
  })
})
