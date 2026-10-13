export type AccountExecutionMode = 'local' | 'vm2api'
export interface AccountExecutionSelection { mode: AccountExecutionMode | 'inherit'; connectionId: string }

export function readAccountExecution(extra?: Record<string, unknown> | null, inherit = false): AccountExecutionSelection {
  const mode = extra?.execution_mode
  return { mode: mode === 'vm2api' ? 'vm2api' : mode === 'local' ? 'local' : inherit ? 'inherit' : 'local', connectionId: typeof extra?.vm2api_connection_id === 'string' ? extra.vm2api_connection_id : '' }
}

export function supportsVMExecution(platform?: string, type?: string): boolean {
  return (platform === 'openai' || platform === 'anthropic') && (type === 'oauth' || type === 'setup-token')
}

export function executionSelectionError(selection: AccountExecutionSelection): string | null {
  return selection.mode === 'vm2api' && !selection.connectionId.trim() ? 'vm2api.connectionRequired' : null
}

const localExtraPrefixes = ['codex_ticket_', 'openai_codex_ticket_', 'openai_cps_', 'openai_excel_bps', 'openai_prism_', 'random_proxy_', 'proxy_region_', 'tls_fingerprint_']
const localExtraKeys = ['anti_degradation', 'anti_degrade', 'protection_scope', 'openai_oauth_ws_mode', 'openai_oauth_ws_sse_acceleration', 'openai_oauth_passthrough', 'openai_passthrough', 'openai_plugin_id', 'openai_plugin_enabled']

export function executionExtra(extra: Record<string, unknown> | undefined, selection: AccountExecutionSelection): Record<string, unknown> | undefined {
  if (selection.mode === 'inherit') return extra
  const result = { ...extra, execution_mode: selection.mode, vm2api_connection_id: selection.mode === 'vm2api' ? selection.connectionId.trim() : '' } as Record<string, unknown>
  if (selection.mode === 'local') return result
  for (const key of Object.keys(result)) {
    if (localExtraKeys.includes(key) || localExtraPrefixes.some(prefix => key.startsWith(prefix))) delete result[key]
  }
  Object.assign(result, { codex_ticket_enabled: false, openai_codex_ticket_enabled: false, openai_cps_enabled: false, openai_cps_ticket_enabled: false, openai_excel_bps: false, openai_prism_browser: false, anti_degradation: false, protection_scope: 'disabled', proxy_mode: 'direct', tls_fingerprint_enabled: false })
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
  if (account.extra?.execution_mode !== undefined) return account
  const source = account as T & Record<string, unknown>
  if (source.codex_ticket_enabled === true || ['codex_ticket_enabled', 'openai_cps_enabled', 'openai_cps_ticket_enabled', 'openai_excel_bps', 'openai_prism_browser', 'openai_codex_ticket_enabled'].some(key => account.extra?.[key] === true)) return account
  return applyExecutionSelection(account, selection)
}
