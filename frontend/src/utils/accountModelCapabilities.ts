export interface AccountModelCapabilitiesPatch {
  image_input_models?: string[]
  openai_chat_reasoning_content?: boolean
  openai_chat_session_id?: boolean
}

export const supportsImageInputModels = (platform: string): boolean =>
  ['openai', 'deepseek', 'opencode_go', 'command_code'].includes(platform)

export function normalizeImageInputModels(value: unknown): string[] {
  const values = typeof value === 'string' ? value.split(/[\n,]/) : Array.isArray(value) ? value : []
  const seen = new Set<string>()
  return values.filter((item): item is string => typeof item === 'string')
    .map(item => item.trim()).filter(item => {
      const key = item.toLowerCase()
      if (!key || seen.has(key)) return false
      seen.add(key)
      return true
    })
}

export function readModelCapabilities(extra: Record<string, unknown> | null | undefined = {}): AccountModelCapabilitiesPatch {
  if (!extra) return {}
  return {
    ...(Array.isArray(extra.image_input_models) ? { image_input_models: normalizeImageInputModels(extra.image_input_models) } : {}),
    ...(typeof extra.openai_chat_reasoning_content === 'boolean' ? { openai_chat_reasoning_content: extra.openai_chat_reasoning_content } : {}),
    ...(typeof extra.openai_chat_session_id === 'boolean' ? { openai_chat_session_id: extra.openai_chat_session_id } : {})
  }
}

export function applyModelCapabilitiesPatch(
  platform: string, type: string, patch: AccountModelCapabilitiesPatch, extra: Record<string, unknown>
): void {
  if (supportsImageInputModels(platform) && patch.image_input_models !== undefined) {
    extra.image_input_models = normalizeImageInputModels(patch.image_input_models)
  }
  if (platform === 'openai' && type === 'apikey' && patch.openai_chat_reasoning_content !== undefined) {
    extra.openai_chat_reasoning_content = patch.openai_chat_reasoning_content === true
  }
  if (platform === 'openai' && type === 'apikey' && patch.openai_chat_session_id !== undefined) {
    extra.openai_chat_session_id = patch.openai_chat_session_id === true
  }
}
