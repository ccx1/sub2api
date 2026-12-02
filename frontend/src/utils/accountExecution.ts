export type AccountExecutionMode = 'local' | 'vm2api'
export interface AccountExecutionSelection { mode: AccountExecutionMode | 'inherit'; connectionId: string }

export function readAccountExecution(extra?: Record<string, unknown> | null, inherit = false): AccountExecutionSelection {
  const mode = extra?.execution_mode
  return { mode: mode === 'vm2api' ? 'vm2api' : mode === 'local' ? 'local' : inherit ? 'inherit' : 'local', connectionId: typeof extra?.vm2api_connection_id === 'string' ? extra.vm2api_connection_id : '' }
}

const excelOAuthClientId = 'app_fnr0pYvVwwFDocDumLG3H2Bp'
const personalAccessTokenModes = ['personalaccesstoken', 'personal_access_token']

// vm2api 的 Codex 槽只能用 Codex CLI 的 OAuth 客户端续期：Excel OAuth、Agent Identity、个人访问令牌不能交给 VM。
// 不传凭证时只按平台和类型判断（新建账号时还不知道凭证）。
export function supportsVMExecution(platform?: string, type?: string, credentials?: Record<string, unknown> | null): boolean {
  if (!((platform === 'openai' || platform === 'anthropic') && (type === 'oauth' || type === 'setup-token'))) return false
  if (platform !== 'openai' || !credentials) return true
  const text = (key: string) => { const value = credentials[key]; return typeof value === 'string' ? value.trim() : '' }
  if (text('client_id') === excelOAuthClientId) return false
  if (type !== 'oauth') return true
  const mode = text('auth_mode').toLowerCase()
  return mode !== 'agentidentity' && !personalAccessTokenModes.includes(mode) &&
    !personalAccessTokenModes.includes(text('openai_auth_mode').toLowerCase())
}

export function executionSelectionError(selection: AccountExecutionSelection): string | null {
  return selection.mode === 'vm2api' && !selection.connectionId.trim() ? 'vm2api.connectionRequired' : null
}

// 已切回本地但残留 VM 尚未确认停止：后端在 vm2api_state 变为 stopped/deleted 之前不会调度该账号。
export function vmCleanupPending(extra?: Record<string, unknown> | null): boolean {
  if (!extra || extra.execution_mode === 'vm2api') return false
  const state = typeof extra.vm2api_state === 'string' ? extra.vm2api_state.trim() : ''
  return state !== '' && state !== 'stopped' && state !== 'deleted'
}

const localExtraPrefixes = ['codex_ticket_', 'openai_codex_ticket_', 'openai_excel_bps', 'openai_prism_', 'random_proxy_', 'proxy_region_', 'tls_fingerprint_']
const localExtraKeys = ['openai_siwc', 'anti_degradation', 'anti_degrade', 'protection_scope', 'openai_oauth_ws_mode', 'openai_oauth_ws_sse_acceleration', 'openai_oauth_passthrough', 'openai_passthrough', 'openai_plugin_id', 'openai_plugin_enabled']

export function stripRetiredAccountExtra(extra?: Record<string, unknown> | null): Record<string, unknown> {
  return Object.fromEntries(Object.entries(extra ?? {}).filter(([key]) => !key.startsWith('openai_cps_') && key !== 'vm2api_provider'))
}

export function executionExtra(extra: Record<string, unknown> | undefined, selection: AccountExecutionSelection): Record<string, unknown> | undefined {
  if (selection.mode === 'inherit') return extra ? stripRetiredAccountExtra(extra) : extra
  const result = { ...stripRetiredAccountExtra(extra), execution_mode: selection.mode, vm2api_connection_id: selection.mode === 'vm2api' ? selection.connectionId.trim() : '' } as Record<string, unknown>
  if (selection.mode === 'local') return result
  for (const key of Object.keys(result)) {
    if (localExtraKeys.includes(key) || localExtraPrefixes.some(prefix => key.startsWith(prefix))) delete result[key]
  }
  if (typeof extra?.openai_siwc === 'boolean') result.openai_siwc = false
  Object.assign(result, { codex_ticket_enabled: false, openai_codex_ticket_enabled: false, openai_excel_bps: false, openai_prism_browser: false, anti_degradation: false, protection_scope: 'disabled', proxy_mode: 'direct', tls_fingerprint_enabled: false })
  return result
}

export function applyExecutionSelection<T extends object>(payload: T, selection: AccountExecutionSelection, shared = false): T {
  if (selection.mode === 'inherit') return payload
  const result = { ...payload } as T & Record<string, unknown>
  if (shared) {
    Object.assign(result, { execution_mode: selection.mode, vm2api_connection_id: selection.mode === 'vm2api' ? selection.connectionId.trim() : '' })
  } else Object.assign(result, { extra: executionExtra(result.extra as Record<string, unknown> | undefined, selection) })
  if (selection.mode === 'vm2api') {
    Object.assign(result, { protection_enabled: false, codex_ticket_enabled: false, excel_bps_enabled: false, prism_browser_enabled: false, ...(shared ? { proxy_url: '' } : { proxy_id: 0 }) })
  }
  return result
}

// 文件逐账号显式配置优先；这里只补没有显式模式的账号。
export function applyImportExecution<T extends { extra?: Record<string, unknown> | null }>(account: T, selection: AccountExecutionSelection): T {
  if (Object.keys(account.extra ?? {}).some(key => key.startsWith('openai_cps_') || key === 'vm2api_provider')) {
    account = { ...account, extra: stripRetiredAccountExtra(account.extra) }
  }
  if (account.extra?.execution_mode !== undefined) return account
  const source = account as T & Record<string, unknown>
  if (source.codex_ticket_enabled === true || ['codex_ticket_enabled', 'openai_excel_bps', 'openai_prism_browser', 'openai_codex_ticket_enabled'].some(key => account.extra?.[key] === true)) return account
  return applyExecutionSelection(account, selection)
}
