import { apiClient } from '../client'
import { defaultExcelBPSOptions, type ExcelBPSOptions } from '@/utils/excelBPSOptions'
import type { TempUnschedulableRule } from '@/types'

export interface AccountImportSettings {
  json_import_auto_schedule?: Record<string, boolean>
  two_fa_login_auto_schedule?: Record<string, boolean>
	openai_rpm_limit?: number | null
	credentials?: Record<string, unknown>
	 error_rules?: { enabled: boolean; rules: TempUnschedulableRule[] } | null
  enabled: boolean
  upstream_billing_probe_enabled?: boolean
  upstream_billing_group_sync_enabled?: boolean
  protection_enabled: boolean
  codex_ticket_enabled: boolean
  excel_bps_enabled: boolean
  execution_mode?: 'local' | 'vm2api'
  vm2api_connection_id?: string
  excel_bps_options: ExcelBPSOptions
  proxy_mode: 'preserve' | 'direct' | 'fixed' | 'random'
  proxy_id: number | null
  extra: Record<string, unknown>
}

export function defaultAccountImportSettings(): AccountImportSettings {
  return { enabled: false, execution_mode: 'local', vm2api_connection_id: '', protection_enabled: true, codex_ticket_enabled: true, excel_bps_enabled: false, excel_bps_options: defaultExcelBPSOptions(), proxy_mode: 'preserve', proxy_id: null, extra: {} }
}

export async function getAccountImportSettings(): Promise<AccountImportSettings> {
  const { data } = await apiClient.get<AccountImportSettings>('/admin/settings/account-import')
  return data
}

export async function saveAccountImportSettings(settings: AccountImportSettings): Promise<AccountImportSettings> {
  const { data } = await apiClient.put<AccountImportSettings>('/admin/settings/account-import', settings)
  return data
}
