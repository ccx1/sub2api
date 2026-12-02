import type { ExternalHostingProvider, VM2APIConnectionOption } from '@/api/admin/vm2api'
import { supportsVMExecution } from './accountExecution'

export function externalHostingProvider(value: unknown): ExternalHostingProvider | null {
  if (value === undefined || value === null || value === '' || value === 'vm2api') return 'vm2api'
  return value === 'cps' ? 'cps' : null
}

export function externalHostingProviderKey(value: unknown): string {
  const provider = externalHostingProvider(value)
  return provider ? `vm2api.providers.${provider}` : 'vm2api.unknownProvider'
}

export interface ExternalHostingTargets {
  platforms?: string[]
  accountTypes?: string[]
  credentials?: Record<string, unknown> | null
}

export function supportsOpenAIUsage(account: { platform?: string; type?: string; extra?: Record<string, unknown> | null }): boolean {
  return account.platform === 'openai' && (account.type === 'oauth' ||
    account.type === 'setup-token' && account.extra?.execution_mode === 'vm2api' && account.extra.vm2api_provider === 'cps')
}

export function supportsHostingConnection(connection: VM2APIConnectionOption, targets: ExternalHostingTargets): boolean {
  const provider = externalHostingProvider(connection.provider)
  if (!provider) return false
  if (!targets.platforms) return true
  const types = targets.accountTypes ?? ['oauth']
  return targets.platforms.length > 0 && types.length > 0 && targets.platforms.every(platform =>
    (provider !== 'cps' || platform === 'openai') &&
    types.every(type => supportsVMExecution(platform, type, targets.credentials))
  )
}
