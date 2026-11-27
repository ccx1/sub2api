export const OPENAI_UPLOAD_TIMEOUT_KEY = 'openai_upload_timeout_seconds'

export function readOpenAIUploadTimeout(extra?: Record<string, unknown> | null): number | null {
  const value = extra?.[OPENAI_UPLOAD_TIMEOUT_KEY]
  return typeof value === 'number' ? value : null
}

export function openAIUploadTimeoutError(value: number | null): string | null {
  return value === null || Number.isInteger(value) && value >= 0 && value <= 1800 ? null : 'openaiHTTPBudget.invalid'
}
