export const OPENAI_CPS_PROFILE_KEY = 'openai_cps_profile'
export type OpenAICPSTLSStrategy = 'inherit' | 'compat'
// CPS 开启后握手兼容策略默认启用，只有显式存为 inherit 才回退标准 TLS；
// 未设置/空/compat 一律视为 compat，使下拉框与后端运行时默认一致。
export const readOpenAICPSTLSStrategy = (value: unknown): OpenAICPSTLSStrategy => value === 'inherit' ? 'inherit' : 'compat'
export const DEFAULT_OPENAI_CPS_PROFILE: OpenAICPSPresetProfile = { client: 'desktop', platform: 'macos', versionMode: 'latest' }

export type OpenAICPSPresetProfile = {
  client: 'desktop' | 'cli'
  platform: 'macos' | 'linux' | 'windows'
  versionMode: 'latest' | 'fixed'
  versionLag?: number
  cliEntry?: 'tui' | 'exec'
  originator?: string
  osType?: string
  osVersion?: string
  arch?: string
  terminal?: string
  codexVersion?: string
  desktopVersion?: string
  desktopBuild?: string
}
export type OpenAICPSCustomProfile = { mode: 'custom'; userAgent: string; originator?: string; codexVersion?: string }
export type OpenAICPSProfile = OpenAICPSPresetProfile | OpenAICPSCustomProfile

const corePattern = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([\dA-Za-z-]+(?:\.[\dA-Za-z-]+)*))?(?:\+[\dA-Za-z-]+(?:\.[\dA-Za-z-]+)*)?$/
const presetKeys = new Set(['client', 'platform', 'versionMode', 'versionLag', 'cliEntry', 'originator', 'osType', 'osVersion', 'arch', 'terminal', 'codexVersion', 'desktopVersion', 'desktopBuild'])
const customKeys = new Set(['mode', 'userAgent', 'originator', 'codexVersion'])

const safeHeader = (value: unknown, maximum: number) => typeof value === 'string' && value.length > 0 && value.length <= maximum && value.trim() === value && /^[\x20-\x7e]+$/.test(value)
const coreVersion = (value: unknown) => {
  if (typeof value !== 'string' || value.length > 64) return false
  const match = value.match(corePattern)
  return Boolean(match) && !(match?.[4]?.split('.').some(part => /^0\d+$/.test(part)))
}

export function validateOpenAICPSProfile(value: unknown): string | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return 'admin.accounts.openai.cpsProfile.invalid'
  const raw = value as Record<string, unknown>
  const keys = raw.mode === 'custom' ? customKeys : presetKeys
  if (Object.keys(raw).some(key => !keys.has(key))) return 'admin.accounts.openai.cpsProfile.invalid'
  const p = Object.fromEntries(Object.entries(raw).filter(([, entry]) => entry !== null))
  for (const key of ['originator', 'osType', 'osVersion', 'arch', 'terminal', 'codexVersion', 'desktopVersion', 'desktopBuild', 'cliEntry']) {
    if (p[key] === '') return 'admin.accounts.openai.cpsProfile.invalid'
  }
  if (p.mode === 'custom') {
    if (!safeHeader(p.userAgent, 4096)) return 'admin.accounts.openai.cpsProfile.invalidUserAgent'
    const known = ['Codex Desktop', 'codex-tui', 'codex_exec', 'codex_cli_rs'].find(name => (p.userAgent as string).startsWith(`${name}/`))
    if (known) {
      const version = (p.userAgent as string).slice(known.length + 1).split(' ')[0]
      if (!coreVersion(version) || (p.originator !== undefined && p.originator !== known) || (p.codexVersion !== undefined && p.codexVersion !== version)) return 'admin.accounts.openai.cpsProfile.identityConflict'
    } else if (!safeHeader(p.originator, 128) || !coreVersion(p.codexVersion)) return 'admin.accounts.openai.cpsProfile.companionRequired'
    return null
  }
  if (!['desktop', 'cli'].includes(String(p.client)) || !['macos', 'linux', 'windows'].includes(String(p.platform)) || !['latest', 'fixed'].includes(String(p.versionMode))) return 'admin.accounts.openai.cpsProfile.invalid'
  for (const key of ['originator', 'osType', 'osVersion', 'arch', 'terminal']) {
    if (p[key] !== undefined && (!safeHeader(p[key], 128) || /[();\\]/.test(String(p[key])))) return 'admin.accounts.openai.cpsProfile.invalid'
  }
  if (p.cliEntry !== undefined && (p.client !== 'cli' || !['tui', 'exec'].includes(String(p.cliEntry)))) return 'admin.accounts.openai.cpsProfile.invalid'
  if (p.client === 'cli' && (p.desktopVersion !== undefined || p.desktopBuild !== undefined)) return 'admin.accounts.openai.cpsProfile.invalid'
  if (p.versionMode === 'latest') {
    if (p.codexVersion !== undefined || p.desktopVersion !== undefined || p.desktopBuild !== undefined || (p.versionLag !== undefined && (!Number.isInteger(p.versionLag) || Number(p.versionLag) < 1 || Number(p.versionLag) > 10))) return 'admin.accounts.openai.cpsProfile.invalid'
  } else {
    if (p.versionLag !== undefined || !coreVersion(p.codexVersion)) return 'admin.accounts.openai.cpsProfile.invalid'
    if (p.client === 'desktop' && (typeof p.desktopVersion !== 'string' || p.desktopVersion.length > 64 || !/^\d+(?:\.\d+)+$/.test(p.desktopVersion) || typeof p.desktopBuild !== 'string' || p.desktopBuild.length > 32 || !/^\d+$/.test(p.desktopBuild))) return 'admin.accounts.openai.cpsProfile.invalid'
  }
  return null
}

export function parseOpenAICPSProfile(value: unknown): OpenAICPSProfile {
  const error = validateOpenAICPSProfile(value)
  if (error) throw new Error(error)
  return { ...(value as OpenAICPSProfile) }
}

export function readOpenAICPSProfile(extra: Record<string, unknown> | null | undefined): OpenAICPSProfile | null {
  if (extra?.[OPENAI_CPS_PROFILE_KEY] === undefined) return null
  return parseOpenAICPSProfile(extra[OPENAI_CPS_PROFILE_KEY])
}

export function openAICPSProfilePatch(profile: OpenAICPSProfile | null): { openai_cps_profile: OpenAICPSProfile } {
  return { openai_cps_profile: profile ? parseOpenAICPSProfile(profile) : { ...DEFAULT_OPENAI_CPS_PROFILE } }
}

export function changeOpenAICPSPreset(profile: OpenAICPSPresetProfile, patch: Partial<OpenAICPSPresetProfile>): OpenAICPSPresetProfile {
  const next = { ...profile, ...patch }
  if (next.client === 'desktop') delete next.cliEntry
  else { delete next.desktopVersion; delete next.desktopBuild }
  if (next.versionMode === 'latest') { delete next.codexVersion; delete next.desktopVersion; delete next.desktopBuild }
  else delete next.versionLag
  if (patch.platform !== undefined && patch.platform !== profile.platform) { delete next.arch; delete next.osType; delete next.osVersion }
  return next
}
