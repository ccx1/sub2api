import { expect, it } from 'vitest'
import { apiClient } from '@/api/client'
import { deleteEvidence, exportEvidence, getEvidence, getEvidenceConfig, updateEvidenceConfig } from '@/api/admin/cyberEvidence'

it('reads, exports, deletes and configures through the risk-control API', async () => {
  const adapter = apiClient.defaults.adapter
  const requests: string[] = []
  let enabled = false
  let deleted = false
  const root = '/admin/risk-control'
  const detail = root + '/logs/9/evidence'
  const settings = root + '/evidence/config'
  const blob = new Blob(['{}'], { type: 'application/json' })
  apiClient.defaults.adapter = async config => {
    const route = config.method + ' ' + config.url
    requests.push(route)
    let data: unknown
    switch (route) {
      case 'get ' + detail:
        data = { log_id: 9, status: deleted ? 'deleted' : 'saved' }
        break
      case 'get ' + detail + '/export':
        expect(config.responseType).toBe('blob')
        return { config, data: blob, status: 200, statusText: 'OK', headers: {} }
      case 'delete ' + detail:
        deleted = true
        break
      case 'get ' + settings:
        data = { config: { enabled, retention_days: 7 }, runtime: {} }
        break
      case 'put ' + settings:
        data = JSON.parse(config.data)
        expect(data).toEqual({ enabled: true, retention_days: 7 })
        enabled = true
        break
      default: throw new Error('Unexpected request: ' + route)
    }
    return { config, data: { code: 0, data }, status: 200, statusText: 'OK', headers: {} }
  }
  try {
    expect((await getEvidence(9)).status).toBe('saved')
    expect(await exportEvidence(9)).toBe(blob)
    await deleteEvidence(9)
    expect((await getEvidence(9)).status).toBe('deleted')
    expect((await getEvidenceConfig()).config.enabled).toBe(false)
    await updateEvidenceConfig({ enabled: true, retention_days: 7 })
    expect((await getEvidenceConfig()).config.enabled).toBe(true)
    expect(requests).toHaveLength(7)
  } finally {
    apiClient.defaults.adapter = adapter
  }
})
