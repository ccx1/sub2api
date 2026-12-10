import { applyPoolErrorGuard, poolErrorGuardPlatforms, readPoolErrorGuard, validPoolErrorGuard, type PoolErrorGuardConfig } from './poolErrorGuard'

export function readAdoptedOptions(extra: Record<string, unknown> = {}, credentials: Record<string, unknown> = {}): Record<string, unknown> {
  const raw = credentials.openai_capabilities
  const videos = Array.isArray(raw) ? raw.includes('videos') : !!raw && typeof raw === 'object' && (raw as Record<string, unknown>).videos === true
  return { cache_ttl_billing_from_request: extra.cache_ttl_billing_from_request === true,
    anthropic_payload_passthrough: extra.anthropic_payload_passthrough === true,
	claude_tool_text_recovery: extra.claude_tool_text_recovery === true,
    upstream_cost_guard: extra.upstream_cost_guard,
    grok_skip_server_error_pause: extra.grok_skip_server_error_pause === true,
    probe_penalty: extra.probe_penalty ?? {enabled: false, minimum_charge: 0}, domestic_route_auto_schedule: extra.domestic_route_auto_schedule === true,
    videos, qwen_video_protocol: credentials.qwen_video_protocol || 'openai',
    openai_video_create_path: credentials.openai_video_create_path || '/v1/videos',
    pool_mode: credentials.pool_mode, pool_error_guard: readPoolErrorGuard(credentials) }
}

export function adoptedOptionsValidationError(options: Record<string, unknown>, poolEnabled?: boolean): string | null {
  if (options.pool_error_guard_modified === true && (poolEnabled ?? options.pool_mode) !== false
    && (!options.pool_error_guard || !validPoolErrorGuard(options.pool_error_guard as PoolErrorGuardConfig))) return 'admin.accounts.poolErrorGuard.invalid'
  if (options.openai_video_create_path_modified === true && !['/v1/videos', '/v1/videos/generations'].includes(String(options.openai_video_create_path))) return 'ranxiManagement.videoCreatePathInvalid'
  return null
}

export function applyAdoptedOptions(platform: string, type: string, options: Record<string, unknown>, extra: Record<string, unknown>, credentials: Record<string, unknown>) {
  if (options.upstream_cost_guard_modified === true) extra.upstream_cost_guard = options.upstream_cost_guard
  if (platform === 'grok' && options.grok_skip_server_error_pause_modified === true) extra.grok_skip_server_error_pause = options.grok_skip_server_error_pause === true
  if (platform === 'anthropic') {
	if (type === 'apikey' && options.claude_tool_text_recovery_modified === true) extra.claude_tool_text_recovery = options.claude_tool_text_recovery === true
    if (type === 'apikey' && options.anthropic_payload_passthrough_modified === true) extra.anthropic_payload_passthrough = options.anthropic_payload_passthrough === true
    if (options.probe_penalty !== undefined) extra.probe_penalty = options.probe_penalty
    if (type === 'apikey' && options.cache_ttl_billing_from_request !== undefined) extra.cache_ttl_billing_from_request = options.cache_ttl_billing_from_request
  }
  if (type !== 'apikey') return
  if (poolErrorGuardPlatforms.includes(platform)) {
    if (options.pool_mode_modified === true) {
      if (options.pool_mode === undefined) delete credentials.pool_mode
      else credentials.pool_mode = options.pool_mode === true
      if (credentials.pool_mode === false) credentials.pool_error_guard = { ...readPoolErrorGuard(credentials), enabled: false }
      if (credentials.pool_mode === true && options.pool_error_guard !== undefined) applyPoolErrorGuard(credentials, true, options.pool_error_guard as PoolErrorGuardConfig)
    }
    if (options.pool_error_guard_modified === true) applyPoolErrorGuard(credentials, credentials.pool_mode as boolean | undefined, options.pool_error_guard as PoolErrorGuardConfig)
  }
  if (platform === 'openai' && options.openai_video_create_path_modified === true) credentials.openai_video_create_path = options.openai_video_create_path
  if (['deepseek','qwen','kimi','zhipu','minimax'].includes(platform) && options.domestic_route_auto_schedule !== undefined) extra.domestic_route_auto_schedule = options.domestic_route_auto_schedule
  if (['openai','qwen'].includes(platform) && options.videos_modified === true) {
    const raw = credentials.openai_capabilities
    if (raw && !Array.isArray(raw) && typeof raw === 'object') {
      const inherited = Object.keys(raw).length === 0 ? {chat_completions:true,embeddings:true} : {}
      credentials.openai_capabilities = {...inherited, ...raw, videos: options.videos === true}
    }
    else {
      const capabilities = Array.isArray(raw) && raw.length > 0 ? [...raw] : ['chat_completions','embeddings']
      credentials.openai_capabilities = [...capabilities.filter(value => value !== 'videos'), ...(options.videos === true ? ['videos'] : [])]
    }
  }
  if (platform === 'qwen' && options.qwen_video_protocol_modified === true) credentials.qwen_video_protocol = options.qwen_video_protocol
}
