import { describe, expect, it } from 'vitest'
import { applyExecutionSelection, applyImportExecution, executionSelectionError, readAccountExecution, supportsVMExecution, vmCleanupPending } from '../accountExecution'

describe('account execution payload boundaries', () => {
  const vm = { mode: 'vm2api' as const, connectionId: ' conn ' }
  it('flags local accounts whose leftover VM is not yet confirmed stopped', () => {
    expect(vmCleanupPending({ execution_mode: 'local', vm2api_state: 'pending' })).toBe(true)
    expect(vmCleanupPending({ vm2api_state: 'retrying' })).toBe(true)
    expect(vmCleanupPending({ execution_mode: 'local', vm2api_state: 'stopped' })).toBe(false)
    expect(vmCleanupPending({ execution_mode: 'local', vm2api_state: 'deleted' })).toBe(false)
    expect(vmCleanupPending({ execution_mode: 'vm2api', vm2api_state: 'pending' })).toBe(false)
    expect(vmCleanupPending({})).toBe(false)
    expect(vmCleanupPending(null)).toBe(false)
  })
  it('defaults existing accounts to local and imports to inherit', () => {
    expect(readAccountExecution().mode).toBe('local')
    expect(readAccountExecution(undefined, true).mode).toBe('inherit')
    expect(supportsVMExecution('gemini', 'oauth')).toBe(false)
    expect(supportsVMExecution('openai', 'apikey')).toBe(false)
    expect(supportsVMExecution('anthropic', 'setup-token')).toBe(true)
    expect(executionSelectionError({ mode: 'vm2api', connectionId: ' ' })).toBe('vm2api.connectionRequired')
  })
  it('rejects OpenAI credentials vm2api cannot refresh', () => {
    expect(supportsVMExecution('openai', 'oauth', { client_id: 'app_EMoamEEZ73f0CkXaXp7hrann' })).toBe(true)
    expect(supportsVMExecution('openai', 'oauth', { client_id: 'app_fnr0pYvVwwFDocDumLG3H2Bp' })).toBe(false)
    expect(supportsVMExecution('openai', 'setup-token', { client_id: 'app_fnr0pYvVwwFDocDumLG3H2Bp' })).toBe(false)
    expect(supportsVMExecution('openai', 'oauth', { auth_mode: 'agentIdentity' })).toBe(false)
    expect(supportsVMExecution('openai', 'oauth', { auth_mode: 'personalAccessToken' })).toBe(false)
    expect(supportsVMExecution('openai', 'oauth', { openai_auth_mode: 'personal_access_token' })).toBe(false)
    expect(supportsVMExecution('anthropic', 'oauth', { auth_mode: 'agentIdentity' })).toBe(true)
    expect(supportsVMExecution('openai', 'oauth', null)).toBe(true)
  })
  it('clears local execution strategies without losing identity, billing or groups', () => {
    const source = { credentials: { access_token: 'fixture' }, proxy_id: 7, group_ids: [9], rate_multiplier: 2, extra: { openai_cps_enabled: true, openai_cps_profile: {}, openai_excel_bps: true, openai_prism_browser: true, openai_codex_ticket_enabled: true, random_proxy_pool_ids: [8], proxy_region_country: 'JP', local_billing: true } }
    const result = applyExecutionSelection(source, vm)
    expect(result.extra).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'conn', openai_codex_ticket_enabled: false, openai_excel_bps: false, openai_prism_browser: false, local_billing: true })
    expect(result.extra).not.toHaveProperty('openai_cps_enabled')
    expect(result.extra).not.toHaveProperty('random_proxy_pool_ids')
    expect(result.extra).not.toHaveProperty('openai_cps_profile')
    expect(result.proxy_id).toBe(0)
    expect(result.credentials).toEqual(source.credentials)
    expect(result.group_ids).toEqual([9])
    expect(source.extra.openai_cps_enabled).toBe(true)
  })
  it('preserves local strategy values and inherit is a no-op', () => {
    const source = { extra: { openai_excel_bps: true }, proxy_id: 7 }
    expect(applyExecutionSelection(source, { mode: 'local', connectionId: 'old' })).toMatchObject({ proxy_id: 7, extra: { openai_excel_bps: true, execution_mode: 'local' } })
    expect(applyExecutionSelection(source, { mode: 'inherit', connectionId: '' })).toBe(source)
  })
  it('keeps per-account file strategies above the batch selection, including contradictory inputs for server validation', () => {
    const local = { extra: { execution_mode: 'local', openai_excel_bps: true } }
    expect(applyImportExecution(local, vm)).toBe(local)
    const contradictory = { extra: { execution_mode: 'vm2api', openai_excel_bps: true } }
    expect(applyImportExecution(contradictory, vm)).toBe(contradictory)
    expect(applyImportExecution({ extra: {} }, vm).extra).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'conn' })
  })
  it('drops retired mode fields without blocking VM defaults or changing unrelated fields', () => {
    const source = { extra: { openai_cps_enabled: true, openai_cps_ticket_enabled: true, openai_cps_profile: {}, custom: 'keep' } }
    const result = applyImportExecution(source, vm)
    expect(result.extra).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'conn', custom: 'keep' })
    expect(Object.keys(result.extra).some(key => key.startsWith('openai_cps_'))).toBe(false)
    expect(source.extra.openai_cps_enabled).toBe(true)
    expect(applyImportExecution({ extra: { ...source.extra, execution_mode: 'local' } }, vm).extra).toEqual({ execution_mode: 'local', custom: 'keep' })
  })
  it('does not submit the server-managed provider when editing an existing account', () => {
    const result = applyExecutionSelection({ extra: { vm2api_provider: 'cps', custom: 'keep' } }, vm)
    expect(result.extra).not.toHaveProperty('vm2api_provider')
    expect(result.extra).toMatchObject({ custom: 'keep', execution_mode: 'vm2api', vm2api_connection_id: 'conn' })
    expect(applyImportExecution({ extra: { execution_mode: 'local', vm2api_provider: 'cps', custom: 'keep' } }, vm).extra).toEqual({ execution_mode: 'local', custom: 'keep' })
  })
  it('shared and exclusive payloads use public fields while retaining their separate rights', () => {
    const result = applyExecutionSelection({ exclusive: true, dispatch_consent: false, proxy_url: 'old', excel_bps_enabled: true }, vm, true)
    expect(result).toMatchObject({ execution_mode: 'vm2api', vm2api_connection_id: 'conn', exclusive: true, dispatch_consent: false, proxy_url: '', excel_bps_enabled: false, protection_enabled: false })
    expect(result).not.toHaveProperty('extra')
  })
})
