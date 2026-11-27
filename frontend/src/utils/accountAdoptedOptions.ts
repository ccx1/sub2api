export function readAdoptedOptions(extra: Record<string, unknown> = {}, credentials: Record<string, unknown> = {}): Record<string, unknown> {
  const raw = credentials.openai_capabilities
  const videos = Array.isArray(raw) ? raw.includes('videos') : !!raw && typeof raw === 'object' && (raw as Record<string, unknown>).videos === true
  return { cache_ttl_billing_from_request: extra.cache_ttl_billing_from_request === true,
    probe_penalty: extra.probe_penalty ?? {enabled: false, minimum_charge: 0}, domestic_route_auto_schedule: extra.domestic_route_auto_schedule === true,
    videos, qwen_video_protocol: credentials.qwen_video_protocol || 'openai' }
}

export function applyAdoptedOptions(platform: string, type: string, options: Record<string, unknown>, extra: Record<string, unknown>, credentials: Record<string, unknown>) {
  if (platform === 'anthropic') {
    if (options.probe_penalty !== undefined) extra.probe_penalty = options.probe_penalty
    if (type === 'apikey' && options.cache_ttl_billing_from_request !== undefined) extra.cache_ttl_billing_from_request = options.cache_ttl_billing_from_request
  }
  if (type !== 'apikey') return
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
