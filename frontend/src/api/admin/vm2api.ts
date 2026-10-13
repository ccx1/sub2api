import { apiClient } from '../client'
export interface VM2APIConnection {
  id: string; name: string; base_url: string; management_key?: string; management_key_set: boolean
  tenant_user_id: string; runtime_type: string; proxy_id: string; enabled: boolean
}
export interface VM2APIConnectionOption { id: string; name: string }
export interface VM2APIStatus { vm_id?: string; state?: string; desired_state?: string; observed_state?: string; last_error?: string; key_id?: string; updated_at?: string }
export const vm2apiAPI = {
  connections: async () => (await apiClient.get<VM2APIConnection[]>('/admin/settings/vm2api/connections')).data,
  saveConnection: async (connection: VM2APIConnection) => (await apiClient.put<VM2APIConnection>('/admin/settings/vm2api/connections', connection)).data,
  testConnection: async (id: string) => (await apiClient.post(`/admin/settings/vm2api/connections/${encodeURIComponent(id)}/test`)).data,
  sharedConnections: async () => (await apiClient.get<VM2APIConnectionOption[]>('/shared-pool/vm2api/connections')).data,
  status: async (id: number) => (await apiClient.get<VM2APIStatus>(`/admin/accounts/${id}/vm2api`)).data,
  reconcile: async (id: number) => (await apiClient.post<VM2APIStatus>(`/admin/accounts/${id}/vm2api/reconcile`)).data
}
