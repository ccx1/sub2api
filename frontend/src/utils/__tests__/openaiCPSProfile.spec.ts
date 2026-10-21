import { describe, expect, it } from 'vitest'
import { DEFAULT_OPENAI_CPS_PROFILE, changeOpenAICPSPreset, openAICPSProfilePatch, parseOpenAICPSProfile, readOpenAICPSProfile, validateOpenAICPSProfile } from '../openaiCPSProfile'

describe('CPS client profiles', () => {
  it('keeps default identity and explicit reset deterministic', () => {
    expect(readOpenAICPSProfile({})).toBeNull()
    expect(openAICPSProfilePatch(null)).toEqual({ openai_cps_profile: DEFAULT_OPENAI_CPS_PROFILE })
    expect(validateOpenAICPSProfile(DEFAULT_OPENAI_CPS_PROFILE)).toBeNull()
  })
  it('accepts independently paired fixed Desktop and CLI profiles', () => {
    expect(validateOpenAICPSProfile({ client: 'desktop', platform: 'windows', versionMode: 'fixed', codexVersion: '0.154.0-alpha.6.2', desktopVersion: '26.908.70816', desktopBuild: '9275' })).toBeNull()
    expect(validateOpenAICPSProfile({ client: 'cli', platform: 'linux', versionMode: 'fixed', codexVersion: '0.155.0', cliEntry: 'exec' })).toBeNull()
  })
  it.each([
    { ...DEFAULT_OPENAI_CPS_PROFILE, codexVersion: '0.155.0' },
    { ...DEFAULT_OPENAI_CPS_PROFILE, versionLag: 0 },
    { ...DEFAULT_OPENAI_CPS_PROFILE, versionLag: 11 },
    { ...DEFAULT_OPENAI_CPS_PROFILE, versionLag: 1.2 },
    { ...DEFAULT_OPENAI_CPS_PROFILE, cliEntry: 'exec' },
    { ...DEFAULT_OPENAI_CPS_PROFILE, arch: '' },
    { ...DEFAULT_OPENAI_CPS_PROFILE, unknown: true },
    { client: 'cli', platform: 'linux', versionMode: 'fixed', codexVersion: '0.155.0-01' },
    { client: 'desktop', platform: 'macos', versionMode: 'fixed', codexVersion: '0.153.4' }
  ])('rejects incompatible fields %j', value => { expect(validateOpenAICPSProfile(value)).toBeTruthy(); expect(() => parseOpenAICPSProfile(value)).toThrow() })
  it('preserves exact UA and companion header consistency', () => {
    expect(validateOpenAICPSProfile({ mode: 'custom', userAgent: 'codex-tui/0.155.0 (Linux 6.8.0; x86_64) unknown' })).toBeNull()
    expect(validateOpenAICPSProfile({ mode: 'custom', userAgent: 'custom/1.0', originator: 'custom', codexVersion: '0.155.0' })).toBeNull()
    expect(validateOpenAICPSProfile({ mode: 'custom', userAgent: 'codex-tui/0.155.0', codexVersion: '0.153.4' })).toContain('identityConflict')
    expect(validateOpenAICPSProfile({ mode: 'custom', userAgent: 'custom/1.0' })).toContain('companionRequired')
    expect(validateOpenAICPSProfile({ mode: 'custom', userAgent: 'test\r\nheader' })).toContain('invalidUserAgent')
  })
  it('clears fields that belong to the previous preset combination', () => {
    expect(changeOpenAICPSPreset({ client: 'cli', platform: 'linux', versionMode: 'latest', cliEntry: 'exec', arch: 'arm64', osType: 'Linux', osVersion: '1' }, { client: 'desktop', platform: 'windows' })).toEqual({ client: 'desktop', platform: 'windows', versionMode: 'latest' })
    expect(changeOpenAICPSPreset({ client: 'desktop', platform: 'macos', versionMode: 'fixed', codexVersion: '0.153.4', desktopVersion: '26.901.51231', desktopBuild: '8109' }, { versionMode: 'latest' })).toEqual(DEFAULT_OPENAI_CPS_PROFILE)
  })
})
