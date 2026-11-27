export type WebSearchEmulationMode = 'default' | 'enabled' | 'disabled'

export interface AccountGatewayOptionsPatch {
  web_search_emulation?: WebSearchEmulationMode
  explicit_cache_upstream?: boolean
  explicit_cache_upstream_max_ttl_seconds?: number | null
}

export function gatewayOptionsFromMaps(
  extra: Record<string, unknown> = {}, credentials: Record<string, unknown> = {}
): AccountGatewayOptionsPatch {
  const options: AccountGatewayOptionsPatch = {}
  const mode = extra.web_search_emulation
  if (mode === 'default' || mode === 'enabled' || mode === 'disabled') options.web_search_emulation = mode
  if (typeof credentials.explicit_cache_upstream === 'boolean') {
    options.explicit_cache_upstream = credentials.explicit_cache_upstream
    const ttl = credentials.explicit_cache_upstream_max_ttl_seconds
    if (typeof ttl === 'number' && Number.isFinite(ttl) && ttl > 0) options.explicit_cache_upstream_max_ttl_seconds = ttl
  }
  return options
}

export function applyGatewayOptionsToMaps(
  options: AccountGatewayOptionsPatch, extra: Record<string, unknown>, credentials: Record<string, unknown>
): void {
  if (options.web_search_emulation !== undefined) extra.web_search_emulation = options.web_search_emulation
  if (options.explicit_cache_upstream !== undefined) {
    credentials.explicit_cache_upstream = options.explicit_cache_upstream
    credentials.explicit_cache_upstream_max_ttl_seconds = options.explicit_cache_upstream
      ? options.explicit_cache_upstream_max_ttl_seconds ?? null : null
  }
}
