export interface QwenCacheOptions {
  qwen_session_cache_enabled?: boolean
  qwen_strict_session_affinity?: boolean
}

export const qwenCacheKeys = ['qwen_session_cache_enabled', 'qwen_strict_session_affinity'] as const

export function readQwenCacheSettings(credentials: Record<string, unknown> = {}, preserve = false): QwenCacheOptions {
  const options: QwenCacheOptions = {}
  for (const key of qwenCacheKeys) {
    if (typeof credentials[key] === 'boolean') options[key] = credentials[key]
    else if (!preserve) options[key] = false
  }
  return options
}

export function applyQwenCacheSettings(credentials: Record<string, unknown>, options: QwenCacheOptions): void {
  for (const key of qwenCacheKeys) {
    if (options[key] !== undefined) credentials[key] = options[key]
  }
}
