import { describe, expect, it } from 'vitest'
import { openAICPSPatch, supportsOpenAICPS } from '../openaiCPS'

describe('OpenAI CPS eligibility', () => {
  it.each(['oauth', 'setup-token'] as const)('accepts normal %s credentials and missing flags', type => {
    expect(supportsOpenAICPS({ platform: 'openai', type, credentials: {} })).toBe(true)
    expect(supportsOpenAICPS({ platform: 'openai', type, credentials_status: { has_access_token: true } })).toBe(true)
  })

  it.each([
    { platform: 'anthropic', type: 'oauth' }, { platform: 'openai', type: 'apikey' },
    { platform: 'openai', type: 'oauth', parent_account_id: 3 },
    { platform: 'openai', type: 'oauth', credentials: { auth_mode: ' agentIdentity ' } },
    { platform: 'openai', type: 'oauth', credentials: { auth_mode: 'PersonalAccessToken' } },
    { platform: 'openai', type: 'oauth', credentials: { openai_auth_mode: 'personal_access_token' } },
    { platform: 'openai', type: 'oauth', credentials_status: { has_auth_mode: true } },
    { platform: 'openai', type: 'oauth', credentials: {}, credentials_status: { has_openai_auth_mode: true } },
    { platform: 'openai', type: 'oauth' }
  ] as const)('excludes unsupported or unknown credential metadata %j', account => {
    expect(supportsOpenAICPS(account)).toBe(false)
  })

  it('keeps mode and borrowing independent in explicit patches', () => {
    expect(openAICPSPatch(false)).toEqual({ openai_cps_enabled: false })
    expect(openAICPSPatch(undefined, true)).toEqual({ openai_cps_ticket_enabled: true })
    expect(openAICPSPatch(true, false)).toEqual({ openai_cps_enabled: true, openai_cps_ticket_enabled: false })
  })
})
