import { apiClient } from '../client'

export interface OAuthAddressHistory {
  url: string
  used_at: string
}

export interface OAuthAddressEndpoint {
  key: string
  platform: string
  default_url: string
  current_url: string
  configured: boolean
  history: OAuthAddressHistory[]
}

export interface OAuthAddressPolicy {
  endpoints: OAuthAddressEndpoint[]
}

export async function getOAuthAddressPolicy(): Promise<OAuthAddressPolicy> {
  const { data } = await apiClient.get<OAuthAddressPolicy>('/admin/settings/oauth-address-policy')
  return data
}

export async function saveOAuthAddressPolicy(change: { key: string; url: string }): Promise<OAuthAddressEndpoint> {
  const { data } = await apiClient.put<OAuthAddressEndpoint>('/admin/settings/oauth-address-policy', {
    key: change.key,
    url: change.url,
  })
  return data
}
