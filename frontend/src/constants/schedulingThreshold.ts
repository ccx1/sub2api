export const SCHEDULING_THRESHOLD_PLATFORMS = [
  'openai', 'anthropic', 'grok', 'mistral', 'kimi', 'zhipu', 'minimax', 'opencode_go', 'command_code', 'ollama_cloud'
] as const

export type SchedulingThresholdPlatformType = typeof SCHEDULING_THRESHOLD_PLATFORMS[number]
