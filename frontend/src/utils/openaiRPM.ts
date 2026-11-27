export function validOpenAIRPM(value: number | null): boolean {
  return value === null || Number.isInteger(value) && value >= 0 && value <= 1000000
}

export function readOpenAIRPM(extra: Record<string, unknown> = {}): number | null {
  return typeof extra.base_rpm === 'number' ? extra.base_rpm : null
}

export function supportsOpenAIRPM(platform?: string, type?: string, extra: Record<string, unknown> = {}, shadow = false): boolean {
  return platform === 'openai' && type === 'oauth' && !shadow && extra.execution_mode !== 'vm2api' &&
    !['openai_cps_enabled', 'openai_siwc', 'openai_excel_bps', 'openai_copilot_sdk', 'openai_prism_browser'].some(key => extra[key] === true)
}
