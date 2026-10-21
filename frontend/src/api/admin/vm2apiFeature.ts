export interface VM2APIFeatureSettings { enabled: boolean }

export async function getVM2APIFeatureSettings(): Promise<VM2APIFeatureSettings> {
  const { apiClient } = await import('../client')
  return (await apiClient.get<VM2APIFeatureSettings>('/admin/settings/vm2api')).data
}

export async function saveVM2APIFeatureSettings(settings: VM2APIFeatureSettings): Promise<VM2APIFeatureSettings> {
  const { apiClient } = await import('../client')
  return (await apiClient.put<VM2APIFeatureSettings>('/admin/settings/vm2api', settings)).data
}
