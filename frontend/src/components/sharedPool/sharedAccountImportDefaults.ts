import type { SharedAccountImportDefaults, SharedImportDefaults } from '@/api/sharedPool'
import { defaultExcelBPSOptions, sharedExcelBPSOptions } from '@/utils/excelBPSOptions'
import { normalizePrismBrowserOptions } from '@/utils/prismBrowserOptions'

export function resolveSharedAccountImportDefaults(
  globalDefaults?: SharedAccountImportDefaults,
  overrides: Partial<SharedImportDefaults> = {}
): Omit<SharedAccountImportDefaults, 'codex_ticket_enabled'> {
  // BPS 开关与子选项整组覆盖，避免当次设置混入全局模型范围或 403 策略。
  const hasBPSOverride = overrides.excel_bps_enabled !== undefined || overrides.excel_bps_options !== undefined
  const bps = hasBPSOverride ? overrides : globalDefaults
  const hasPrismOverride = overrides.prism_browser_enabled !== undefined || overrides.prism_browser_models !== undefined
  const prism = hasPrismOverride ? overrides : globalDefaults
  return {
    ...((overrides.image_input_models ?? globalDefaults?.image_input_models) !== undefined
      ? { image_input_models: overrides.image_input_models ?? globalDefaults?.image_input_models } : {}),
    openai_rpm_limit: overrides.openai_rpm_limit ?? globalDefaults?.openai_rpm_limit,
	web_search_emulation: overrides.web_search_emulation ?? globalDefaults?.web_search_emulation,
	openai_image_size_tiers: overrides.openai_image_size_tiers ?? globalDefaults?.openai_image_size_tiers,
    protection_enabled: overrides.protection_enabled ?? globalDefaults?.protection_enabled ?? true,
    excel_bps_enabled: bps?.excel_bps_enabled ?? false,
    excel_bps_options: sharedExcelBPSOptions(bps?.excel_bps_options ?? defaultExcelBPSOptions()),
    prism_browser_enabled: prism?.prism_browser_enabled ?? false,
    prism_browser_models: normalizePrismBrowserOptions({ models: prism?.prism_browser_models }).models
  }
}
