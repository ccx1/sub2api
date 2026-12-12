import { describe, expect, it } from 'vitest'
import {
  CC_SWITCH_USAGE_SCRIPT,
  GROK_CC_SWITCH_MODEL,
  OPENAI_CC_SWITCH_CODEX_MODEL,
  buildCcSwitchImportDeeplink
} from '@/utils/ccswitchImport'
import type { GroupPlatform } from '@/types'

function paramsFromDeeplink(deeplink: string): URLSearchParams {
  const query = deeplink.split('?')[1] || ''
  return new URLSearchParams(query)
}

describe('ccswitchImport utils', () => {
  it('defaults OpenAI CC Switch imports to the current Codex model', () => {
    expect(OPENAI_CC_SWITCH_CODEX_MODEL).toBe('gpt-5.5')
  })

  it('defaults Grok Build imports to the current Grok model', () => {
    expect(GROK_CC_SWITCH_MODEL).toBe('grok-4.5')
  })

  const baseInput = {
    baseUrl: 'https://api.example.com',
    providerName: 'Sub2API',
    apiKey: 'sk-test',
    usageScript: 'return true'
  }

  it.each([
    ['https://api.example.com', 'https://api.example.com'],
    ['https://api.example.com/', 'https://api.example.com'],
    ['https://api.example.com/v1', 'https://api.example.com/v1'],
    ['https://api.example.com/v1/', 'https://api.example.com/v1']
  ])('keeps Codex imports on the configured endpoint for base URL %s', (baseUrl, endpoint) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        baseUrl,
        platform: 'openai',
        clientType: 'claude'
      })
    )

    expect(params.get('resource')).toBe('provider')
    expect(params.get('app')).toBe('codex')
    expect(params.get('endpoint')).toBe(endpoint)
    expect(params.get('model')).toBe(OPENAI_CC_SWITCH_CODEX_MODEL)
    const embedded = JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(params.get('config')!), ch => ch.charCodeAt(0))))
    expect(embedded.auth).toEqual({ OPENAI_API_KEY: baseInput.apiKey })
    expect(embedded.config).toContain(`base_url = "${endpoint}"`)
    expect(embedded.config).toContain('model_catalog_url = "https://api.example.com/v1/models"')
    expect(embedded.config).toMatch(/^requires_openai_auth = false$/m)
    expect(embedded.config).toContain('experimental_bearer_token = "sk-test"')
    expect(embedded.config).toContain('http_headers = { "x-openai-actor-authorization" = "local-image-extension" }')
    expect(embedded.config).not.toContain('service_tier')
    expect(embedded.config).not.toContain('disable_response_storage')
    expect(embedded.config).not.toContain('supports_websockets')
    expect(atob(params.get('usageScript') || '')).toBe(baseInput.usageScript)
  })

  it.each([
    { clientType: 'codex-http' as const, enabled: false },
    { clientType: 'codex-websocket' as const, enabled: true }
  ])('keeps local Codex authentication while selecting $clientType', ({ clientType, enabled }) => {
    const params = paramsFromDeeplink(buildCcSwitchImportDeeplink({
      ...baseInput, platform: 'openai', clientType
    }))
    const embedded = JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(params.get('config')!), ch => ch.charCodeAt(0))))
    expect(embedded.config).toContain(`supports_websockets = ${enabled}\n`)
    expect(embedded.config).toContain('model_catalog_url = "https://api.example.com/v1/models"')
    expect(embedded.config).toContain('requires_openai_auth = false')
    expect(embedded.config.match(/x-openai-actor-authorization/g)).toHaveLength(1)
    expect(embedded.auth).toEqual({ OPENAI_API_KEY: baseInput.apiKey })
  })

  it.each([
    'https://api.example.com',
    'https://api.example.com/',
    'https://api.example.com/v1',
    'https://api.example.com/v1/'
  ])('imports Grok Build with one /v1 suffix for base URL %s', (baseUrl) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        baseUrl,
        platform: 'grok',
        clientType: 'claude'
      })
    )

    expect(params.get('app')).toBe('grokbuild')
    expect(params.get('endpoint')).toBe('https://api.example.com/v1')
    expect(params.get('model')).toBe(GROK_CC_SWITCH_MODEL)
    expect(params.has('config')).toBe(false)
  })

  it.each([
    { platform: 'anthropic' as GroupPlatform, clientType: 'claude' as const, app: 'claude' },
    { platform: 'gemini' as GroupPlatform, clientType: 'gemini' as const, app: 'gemini' }
  ])('does not add a model parameter for $platform imports', ({ platform, clientType, app }) => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform,
        clientType
      })
    )

    expect(params.get('app')).toBe(app)
    expect(params.get('endpoint')).toBe(baseInput.baseUrl)
    expect(params.has('model')).toBe(false)
    expect(params.has('config')).toBe(false)
  })

  it('keeps Antigravity imports on the selected client endpoint without a model parameter', () => {
    const params = paramsFromDeeplink(
      buildCcSwitchImportDeeplink({
        ...baseInput,
        platform: 'antigravity',
        clientType: 'gemini'
      })
    )

    expect(params.get('app')).toBe('gemini')
    expect(params.get('endpoint')).toBe(`${baseInput.baseUrl}/antigravity`)
    expect(params.has('model')).toBe(false)
    expect(params.has('config')).toBe(false)
  })

  it('encodes Unicode provider names and escapes TOML credentials without inheriting login auth', () => {
    const input = { ...baseInput, providerName: '中文 "provider"\\line\n\u007f', apiKey: 'synthetic"\\token\t\u0000\u007f' }
    const params = paramsFromDeeplink(buildCcSwitchImportDeeplink({ ...input, platform: 'openai', clientType: 'claude' }))
    const embedded = JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(params.get('config')!), ch => ch.charCodeAt(0))))
    expect(embedded.auth.OPENAI_API_KEY).toBe(input.apiKey)
    const providerName = embedded.config.split('\n').find((line: string) => line.startsWith('name = '))!.slice(7)
    const bearer = embedded.config.split('\n').find((line: string) => line.startsWith('experimental_bearer_token = '))!.slice(28)
    expect(JSON.parse(providerName)).toBe(input.providerName)
    expect(JSON.parse(bearer)).toBe(input.apiKey)
    expect(embedded.config).toContain('\\u007f')
    expect(embedded.config).not.toMatch(/^requires_openai_auth = true$/m)
    expect(params.get('apiKey')).toBe(input.apiKey)
    expect(atob(params.get('usageScript')!)).toBe(input.usageScript)
  })
})

describe('CC Switch usage script', () => {
  // Mirrors CC Switch: substitute the template vars as text, evaluate, read request.url.
  function usageUrlFor(baseUrl: string): string {
    const script = CC_SWITCH_USAGE_SCRIPT.split('{{baseUrl}}').join(baseUrl).split('{{apiKey}}').join('sk-test')
    // eslint-disable-next-line no-new-func
    const config = new Function(`return ${script}`)() as { request: { url: string } }
    return config.request.url
  }

  it.each([
    'https://api.example.com',
    'https://api.example.com/',
    'https://api.example.com/v1',
    'https://api.example.com/v1/'
  ])('queries exactly one /v1/usage for base URL %s', (baseUrl) => {
    expect(usageUrlFor(baseUrl)).toBe('https://api.example.com/v1/usage')
  })

  it('works against the endpoint every platform import stores', () => {
    for (const platform of ['anthropic', 'openai', 'grok', 'gemini'] as GroupPlatform[]) {
      const endpoint = paramsFromDeeplink(
        buildCcSwitchImportDeeplink({
          baseUrl: 'https://api.example.com',
          platform,
          clientType: platform === 'gemini' ? 'gemini' : 'claude',
          providerName: 'Sub2API',
          apiKey: 'sk-test',
          usageScript: CC_SWITCH_USAGE_SCRIPT
        })
      ).get('endpoint') as string
      expect(usageUrlFor(endpoint)).toBe('https://api.example.com/v1/usage')
    }
  })
})
