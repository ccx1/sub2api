import { apiClient } from '../client'
export type ExternalHostingProvider = 'vm2api' | 'cps'
export interface VM2APIConnection {
  provider?: ExternalHostingProvider
  id: string; name: string; base_url: string; management_key?: string; management_key_set: boolean
  tenant_user_id: string; runtime_type: string; proxy_id: string; enabled: boolean
}
export interface VM2APIConnectionOption { id: string; name: string; provider?: ExternalHostingProvider }
export interface VM2APISyncError {
  code: string
  stage: string
  message: string
  http_status?: number
  occurred_at?: string
  next_retry_at?: string
  retryable: boolean
  recovered?: boolean
}
export interface VM2APIStatus {
  provider?: ExternalHostingProvider
  remote_account_id?: string
  vm_id?: string
  state?: string
  desired_state?: string
  observed_state?: string
  last_error?: string
  key_id?: string
  updated_at?: string
  sync_status?: 'ok' | 'pending' | 'retrying' | 'blocked'
  sync_error?: VM2APISyncError
  last_sync_at?: string | null
  attempts?: number
}
export const vm2apiAPI = {
  connections: async () => (await apiClient.get<VM2APIConnection[]>('/admin/settings/vm2api/connections')).data,
  saveConnection: async (connection: VM2APIConnection) => (await apiClient.put<VM2APIConnection>('/admin/settings/vm2api/connections', connection)).data,
  deleteConnection: async (id: string) => (await apiClient.delete<{ deleted: boolean }>(`/admin/settings/vm2api/connections/${encodeURIComponent(id)}`)).data,
  testConnection: async (id: string) => (await apiClient.post(`/admin/settings/vm2api/connections/${encodeURIComponent(id)}/test`)).data,
  sharedConnections: async () => (await apiClient.get<VM2APIConnectionOption[]>('/shared-pool/vm2api/connections')).data,
  status: async (id: number) => (await apiClient.get<VM2APIStatus | null>(`/admin/accounts/${id}/vm2api`)).data,
  reconcile: async (id: number) => (await apiClient.post<{ queued: boolean }>(`/admin/accounts/${id}/vm2api/reconcile`)).data
}
